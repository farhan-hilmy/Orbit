// Package activity serves the unified activity feed: application activity
// from every connected application, newest first.
package activity

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/auth"
	"orbit/internal/db"
	"orbit/internal/httpx"
)

type AppSummary struct {
	ID     string `json:"id"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Color  string `json:"color"`
	Icon   string `json:"icon_url"`
	IsDemo bool   `json:"is_demo"`
}

type Subject struct {
	Type *string `json:"type"`
	ID   *string `json:"id"`
	Name *string `json:"name"`
}

type Outcome struct {
	Status *string `json:"status"`
	Class  *string `json:"class"` // success | failure | neutral
}

type Activity struct {
	ID            string          `json:"id"`
	EventID       string          `json:"event_id"`
	Application   AppSummary      `json:"application"`
	Source        string          `json:"source"`
	EventType     string          `json:"event_type"`
	Category      string          `json:"category"`
	SchemaVersion string          `json:"schema_version"`
	OccurredAt    time.Time       `json:"occurred_at"`
	ReceivedAt    time.Time       `json:"received_at"`
	Subject       Subject         `json:"subject"`
	Outcome       Outcome         `json:"outcome"`
	Summary       *string         `json:"summary"`
	Links         json.RawMessage `json:"links"`
	IsDemo        bool            `json:"is_demo"`
	// Detail-only fields.
	Metadata json.RawMessage `json:"metadata,omitempty"`
	Payload  json.RawMessage `json:"payload,omitempty"`
	Envelope json.RawMessage `json:"envelope,omitempty"`
}

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

const listColumns = `e.id, e.event_id, a.id, a.slug, a.name, a.color, a.icon_url, a.is_demo,
	e.source, e.event_type, e.category, e.schema_version, e.occurred_at, e.received_at,
	e.subject_type, e.subject_id, e.subject_name, e.outcome_status, e.outcome_class, e.summary, e.links, e.is_demo`

func scan(row pgx.Row, extra ...any) (*Activity, error) {
	var a Activity
	var links []byte
	dest := []any{&a.ID, &a.EventID, &a.Application.ID, &a.Application.Slug, &a.Application.Name, &a.Application.Color,
		&a.Application.Icon, &a.Application.IsDemo, &a.Source, &a.EventType, &a.Category, &a.SchemaVersion, &a.OccurredAt,
		&a.ReceivedAt, &a.Subject.Type, &a.Subject.ID, &a.Subject.Name, &a.Outcome.Status, &a.Outcome.Class, &a.Summary, &links, &a.IsDemo}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	a.Links = links
	return &a, nil
}

// Filter is shared by the feed and analytics.
type Filter struct {
	Applications []string
	Categories   []string
	EventTypes   []string
	Outcomes     []string // success | failure | neutral | none
	From, To     *time.Time
	Query        string
	Demo         string // include (default) | exclude | only
	SubjectID    string
	Meta         []MetaMatch // meta.<key>=<value>; all must match
}

// MetaMatch matches events whose metadata[Key] equals Value, or is a list
// that contains Value.
type MetaMatch struct{ Key, Value string }

var metaKeyRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

const maxMetaFilters = 5

// ParseFilter reads filters from query parameters. List values may repeat or
// be comma separated.
func ParseFilter(r *http.Request) (Filter, error) {
	q := r.URL.Query()
	list := func(key string) []string {
		var out []string
		for _, v := range q[key] {
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" && len(out) < 50 {
					out = append(out, p)
				}
			}
		}
		return out
	}
	f := Filter{
		Applications: list("application"), Categories: list("category"), EventTypes: list("event_type"),
		Outcomes: list("outcome"), Query: strings.TrimSpace(q.Get("q")), Demo: q.Get("demo"),
		SubjectID: strings.TrimSpace(q.Get("subject_id")),
	}
	for _, id := range f.Applications {
		if !db.ValidUUID(id) {
			return f, httpx.BadRequest("application must be an application id")
		}
	}
	for _, o := range f.Outcomes {
		if o != "success" && o != "failure" && o != "neutral" && o != "none" {
			return f, httpx.BadRequest("outcome must be success, failure, neutral or none")
		}
	}
	for key, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if v := q.Get(key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return f, httpx.BadRequest(key + " must be an RFC 3339 timestamp")
			}
			*dst = &t
		}
	}
	if len(f.Query) > 200 {
		f.Query = f.Query[:200]
	}
	for param, values := range q {
		key, ok := strings.CutPrefix(param, "meta.")
		if !ok {
			continue
		}
		if !metaKeyRe.MatchString(key) {
			return f, httpx.BadRequest("meta filters look like meta.<key>=<value>, with a key of letters, digits and underscores")
		}
		for _, v := range values {
			if v = strings.TrimSpace(v); v == "" || len(v) > 200 {
				return f, httpx.BadRequest("meta." + key + " needs a value of at most 200 characters")
			}
			f.Meta = append(f.Meta, MetaMatch{Key: key, Value: v})
		}
	}
	if len(f.Meta) > maxMetaFilters {
		return f, httpx.BadRequest(fmt.Sprintf("at most %d meta filters", maxMetaFilters))
	}
	// Query parameters come from a map: sort so the SQL (and its plan) is stable.
	sort.Slice(f.Meta, func(i, j int) bool {
		if f.Meta[i].Key != f.Meta[j].Key {
			return f.Meta[i].Key < f.Meta[j].Key
		}
		return f.Meta[i].Value < f.Meta[j].Value
	})
	return f, nil
}

// Where builds the SQL conditions for a filter on table alias e. args is
// extended in place.
func (f Filter) Where(workspaceID string, args *[]any) string {
	add := func(v any) string {
		*args = append(*args, v)
		return fmt.Sprintf("$%d", len(*args))
	}
	conds := []string{"e.workspace_id = " + add(workspaceID)}
	if len(f.Applications) > 0 {
		conds = append(conds, "e.application_id = ANY("+add(f.Applications)+"::uuid[])")
	}
	if len(f.Categories) > 0 {
		conds = append(conds, "e.category = ANY("+add(f.Categories)+")")
	}
	if len(f.EventTypes) > 0 {
		conds = append(conds, "e.event_type = ANY("+add(f.EventTypes)+")")
	}
	if len(f.Outcomes) > 0 {
		var oc []string
		var classes []string
		for _, o := range f.Outcomes {
			if o == "none" {
				oc = append(oc, "e.outcome_class IS NULL")
			} else {
				classes = append(classes, o)
			}
		}
		if len(classes) > 0 {
			oc = append(oc, "e.outcome_class = ANY("+add(classes)+")")
		}
		conds = append(conds, "("+strings.Join(oc, " OR ")+")")
	}
	if f.From != nil {
		conds = append(conds, "e.occurred_at >= "+add(*f.From))
	}
	if f.To != nil {
		conds = append(conds, "e.occurred_at < "+add(*f.To))
	}
	switch f.Demo {
	case "exclude":
		conds = append(conds, "NOT e.is_demo")
	case "only":
		conds = append(conds, "e.is_demo")
	}
	if f.SubjectID != "" {
		conds = append(conds, "e.subject_id = "+add(f.SubjectID))
	}
	for _, m := range f.Meta {
		// A string equal to the value, a list containing it (jsonb @> treats a
		// scalar as contained in an array that holds it), or a number or
		// boolean whose text is the value.
		k, v := add(m.Key), add(m.Value)
		conds = append(conds, "((e.metadata -> "+k+"::text) @> to_jsonb("+v+"::text) OR e.metadata ->> "+k+"::text = "+v+")")
	}
	if f.Query != "" {
		p := add(f.Query)
		cond := "(e.event_id = " + p + " OR e.subject_id = " + p
		if tsq := prefixQuery(f.Query); tsq != "" {
			cond += " OR e.search @@ to_tsquery('simple', " + add(tsq) + ")"
		}
		conds = append(conds, cond+")")
	}
	return strings.Join(conds, " AND ")
}

var termRe = regexp.MustCompile(`[\p{L}\p{N}_]+`)

// prefixQuery turns free text into an AND of prefix terms: "exp fail" →
// "exp:* & fail:*". Only word characters survive, so the result is always a
// valid tsquery.
func prefixQuery(q string) string {
	terms := termRe.FindAllString(strings.ToLower(q), 8)
	for i, t := range terms {
		terms[i] = t + ":*"
	}
	return strings.Join(terms, " & ")
}

type cursor struct {
	T  time.Time `json:"t"`
	ID string    `json:"i"`
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	f, err := ParseFilter(r)
	if err != nil {
		return err
	}
	limit := httpx.QueryInt(r, "limit", 50, 1, 200)
	args := []any{}
	where := f.Where(p.WorkspaceID, &args)
	if c := r.URL.Query().Get("cursor"); c != "" {
		var cur cursor
		raw, err := base64.RawURLEncoding.DecodeString(c)
		if err != nil || json.Unmarshal(raw, &cur) != nil || !db.ValidUUID(cur.ID) {
			return httpx.BadRequest("invalid cursor")
		}
		args = append(args, cur.T, cur.ID)
		where += fmt.Sprintf(" AND (e.occurred_at, e.id) < ($%d, $%d)", len(args)-1, len(args))
	}
	args = append(args, limit+1)
	rows, err := h.pool.Query(r.Context(), `SELECT `+listColumns+`
		FROM events e JOIN applications a ON a.id = e.application_id
		WHERE `+where+` ORDER BY e.occurred_at DESC, e.id DESC LIMIT $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Activity{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var next *string
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		b, _ := json.Marshal(cursor{T: last.OccurredAt, ID: last.ID})
		s := base64.RawURLEncoding.EncodeToString(b)
		next = &s
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": out, "next_cursor": next})
	return nil
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	id := r.PathValue("id")
	if !db.ValidUUID(id) {
		return httpx.NotFound("activity")
	}
	var metadata, payload, envelope []byte
	a, err := scan(h.pool.QueryRow(r.Context(), `SELECT `+listColumns+`, e.metadata, e.payload, e.envelope
		FROM events e JOIN applications a ON a.id = e.application_id
		WHERE e.workspace_id = $1 AND e.id = $2`, p.WorkspaceID, id), &metadata, &payload, &envelope)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("activity")
	}
	if err != nil {
		return err
	}
	a.Metadata, a.Payload, a.Envelope = metadata, payload, envelope

	// Related: other events about the same subject, and reports from this event.
	related := []*Activity{}
	if a.Subject.ID != nil {
		rows, err := h.pool.Query(r.Context(), `SELECT `+listColumns+`
			FROM events e JOIN applications a ON a.id = e.application_id
			WHERE e.workspace_id = $1 AND e.subject_id = $2 AND e.id <> $3
			ORDER BY e.occurred_at DESC LIMIT 10`, p.WorkspaceID, *a.Subject.ID, a.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			ra, err := scan(rows)
			if err != nil {
				return err
			}
			related = append(related, ra)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	type reportRef struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	reports := []reportRef{}
	rrows, err := h.pool.Query(r.Context(), `SELECT id, title, url FROM reports WHERE workspace_id = $1 AND event_ref = $2`, p.WorkspaceID, a.ID)
	if err != nil {
		return err
	}
	defer rrows.Close()
	for rrows.Next() {
		var rr reportRef
		if err := rrows.Scan(&rr.ID, &rr.Title, &rr.URL); err != nil {
			return err
		}
		reports = append(reports, rr)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": a, "related": related, "reports": reports})
	return rrows.Err()
}

// Facets lists the values that exist for the filter controls.
func (h *Handler) Facets(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	type facet struct {
		Value string `json:"value"`
		Count int64  `json:"count"`
	}
	query := func(col string) ([]facet, error) {
		rows, err := h.pool.Query(r.Context(), `SELECT `+col+`, count(*) FROM events WHERE workspace_id = $1
			GROUP BY 1 ORDER BY 2 DESC LIMIT 200`, p.WorkspaceID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []facet{}
		for rows.Next() {
			var f facet
			var v *string
			if err := rows.Scan(&v, &f.Count); err != nil {
				return nil, err
			}
			if v == nil {
				f.Value = "none"
			} else {
				f.Value = *v
			}
			out = append(out, f)
		}
		return out, rows.Err()
	}
	cats, err := query("category")
	if err != nil {
		return err
	}
	types, err := query("event_type")
	if err != nil {
		return err
	}
	outcomes, err := query("outcome_class")
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"categories": cats, "event_types": types, "outcomes": outcomes})
	return nil
}
