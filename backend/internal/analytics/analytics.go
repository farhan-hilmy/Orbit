// Package analytics aggregates application and integration activity. It only
// uses attributes every event has (time, application, category, type) plus
// the outcome class when an application chose to send one.
package analytics

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/auth"
	"orbit/internal/db"
	"orbit/internal/httpx"
	"orbit/internal/integrations"
	"orbit/internal/timeseries"
)

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// scope holds the filters common to all analytics queries.
type scope struct {
	workspaceID string
	appID       string
	demo        string // include | exclude | only
	rg          timeseries.Range
}

func parseScope(r *http.Request, def string) (scope, error) {
	s := scope{workspaceID: auth.From(r.Context()).WorkspaceID, demo: r.URL.Query().Get("demo"), rg: timeseries.Parse(r, def)}
	if a := r.URL.Query().Get("application"); a != "" {
		if !db.ValidUUID(a) {
			return s, httpx.BadRequest("application must be an application id")
		}
		s.appID = a
	}
	return s, nil
}

// where returns conditions on events alias e, starting at placeholder $1.
func (s scope) where(args *[]any, withRange bool) string {
	add := func(v any) string { *args = append(*args, v); return fmt.Sprintf("$%d", len(*args)) }
	c := "e.workspace_id = " + add(s.workspaceID)
	if s.appID != "" {
		c += " AND e.application_id = " + add(s.appID)
	}
	switch s.demo {
	case "exclude":
		c += " AND NOT e.is_demo"
	case "only":
		c += " AND e.is_demo"
	}
	if withRange {
		c += " AND e.occurred_at >= " + add(s.rg.From) + " AND e.occurred_at < " + add(s.rg.To)
	}
	return c
}

type Point struct {
	T       time.Time `json:"t"`
	Total   int64     `json:"total"`
	Success int64     `json:"success"`
	Failure int64     `json:"failure"`
	Neutral int64     `json:"neutral"`
	None    int64     `json:"none"` // events without an outcome
}

func series(ctx context.Context, q db.DBTX, s scope) ([]Point, error) {
	args := []any{}
	where := s.where(&args, true)
	args = append(args, s.rg.From, s.rg.To, s.rg.BucketSQL)
	n := len(args)
	from, to, bucket := fmt.Sprintf("$%d::timestamptz", n-2), fmt.Sprintf("$%d::timestamptz", n-1), fmt.Sprintf("$%d::interval", n)
	rows, err := q.Query(ctx, `
		WITH b AS (SELECT generate_series(`+from+`, `+to+` - `+bucket+`, `+bucket+`) AS t),
		x AS (
		    SELECT date_bin(`+bucket+`, e.occurred_at, `+from+`) AS t, count(*) AS total,
		           count(*) FILTER (WHERE e.outcome_class = 'success') AS success,
		           count(*) FILTER (WHERE e.outcome_class = 'failure') AS failure,
		           count(*) FILTER (WHERE e.outcome_class = 'neutral') AS neutral,
		           count(*) FILTER (WHERE e.outcome_class IS NULL) AS none
		    FROM events e WHERE `+where+` GROUP BY 1
		)
		SELECT b.t, coalesce(x.total,0), coalesce(x.success,0), coalesce(x.failure,0), coalesce(x.neutral,0), coalesce(x.none,0)
		FROM b LEFT JOIN x ON x.t = b.t ORDER BY b.t`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.T, &p.Total, &p.Success, &p.Failure, &p.Neutral, &p.None); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type Bucket struct {
	Key     string `json:"key"`
	Label   string `json:"label,omitempty"`
	Color   string `json:"color,omitempty"`
	Count   int64  `json:"count"`
	Success int64  `json:"success"`
	Failure int64  `json:"failure"`
}

func distribution(ctx context.Context, q db.DBTX, s scope, col string, limit int) ([]Bucket, error) {
	args := []any{}
	where := s.where(&args, true)
	rows, err := q.Query(ctx, `SELECT coalesce(`+col+`, 'none'), count(*),
		count(*) FILTER (WHERE e.outcome_class = 'success'), count(*) FILTER (WHERE e.outcome_class = 'failure')
		FROM events e WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT `+fmt.Sprint(limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bucket{}
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.Key, &b.Count, &b.Success, &b.Failure); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type AppStat struct {
	ID             string     `json:"id"`
	Slug           string     `json:"slug"`
	Name           string     `json:"name"`
	Color          string     `json:"color"`
	IconURL        string     `json:"icon_url"`
	IsDemo         bool       `json:"is_demo"`
	Status         string     `json:"status"`
	Events         int64      `json:"events"`
	Success        int64      `json:"success"`
	Failure        int64      `json:"failure"`
	WithOutcome    int64      `json:"with_outcome"`
	Rejected       int64      `json:"rejected"`
	LastOccurredAt *time.Time `json:"last_event_at"`
}

func appStats(ctx context.Context, q db.DBTX, s scope) ([]AppStat, error) {
	args := []any{}
	where := s.where(&args, true)
	n := len(args)
	appCond := ""
	switch s.demo {
	case "exclude":
		appCond = " AND NOT a.is_demo"
	case "only":
		appCond = " AND a.is_demo"
	}
	if s.appID != "" {
		appCond += " AND a.id = $2"
	}
	rows, err := q.Query(ctx, `
		SELECT a.id, a.slug, a.name, a.color, a.icon_url, a.is_demo, a.status,
		       coalesce(x.events, 0), coalesce(x.success, 0), coalesce(x.failure, 0), coalesce(x.with_outcome, 0),
		       coalesce(rj.n, 0)::bigint, x.last_at
		FROM applications a
		LEFT JOIN (
		    SELECT e.application_id, count(*) AS events,
		           count(*) FILTER (WHERE e.outcome_class = 'success') AS success,
		           count(*) FILTER (WHERE e.outcome_class = 'failure') AS failure,
		           count(*) FILTER (WHERE e.outcome_class IS NOT NULL) AS with_outcome,
		           max(e.occurred_at) AS last_at
		    FROM events e WHERE `+where+` GROUP BY 1
		) x ON x.application_id = a.id
		LEFT JOIN (
		    SELECT application_id, count(*) AS n FROM integration_events
		    WHERE workspace_id = $1 AND type = ANY($`+fmt.Sprint(n+1)+`) AND occurred_at >= $`+fmt.Sprint(n+2)+` AND occurred_at < $`+fmt.Sprint(n+3)+`
		    GROUP BY 1
		) rj ON rj.application_id = a.id
		WHERE a.workspace_id = $1`+appCond+`
		ORDER BY coalesce(x.events, 0) DESC, lower(a.name)`,
		append(args, []string{integrations.TypeRejected, integrations.TypeAuthFailed, integrations.TypeRateLimited, integrations.TypeMalformed},
			s.rg.From, s.rg.To)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppStat{}
	for rows.Next() {
		var a AppStat
		if err := rows.Scan(&a.ID, &a.Slug, &a.Name, &a.Color, &a.IconURL, &a.IsDemo, &a.Status,
			&a.Events, &a.Success, &a.Failure, &a.WithOutcome, &a.Rejected, &a.LastOccurredAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

type totals struct {
	Events      int64 `json:"events"`
	Success     int64 `json:"success"`
	Failure     int64 `json:"failure"`
	WithOutcome int64 `json:"with_outcome"`
}

func countTotals(ctx context.Context, q db.DBTX, s scope, withRange bool) (totals, error) {
	args := []any{}
	where := s.where(&args, withRange)
	var t totals
	err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE e.outcome_class = 'success'),
		count(*) FILTER (WHERE e.outcome_class = 'failure'), count(*) FILTER (WHERE e.outcome_class IS NOT NULL)
		FROM events e WHERE `+where, args...).Scan(&t.Events, &t.Success, &t.Failure, &t.WithOutcome)
	return t, err
}

// Overview: GET /api/v1/analytics/overview
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) error {
	s, err := parseScope(r, "7d")
	if err != nil {
		return err
	}
	ctx := r.Context()
	all, err := countTotals(ctx, h.pool, s, false)
	if err != nil {
		return err
	}
	inRange, err := countTotals(ctx, h.pool, s, true)
	if err != nil {
		return err
	}
	prev := s
	prev.rg.To, prev.rg.From = s.rg.From, s.rg.From.Add(-s.rg.Span)
	previous, err := countTotals(ctx, h.pool, prev, true)
	if err != nil {
		return err
	}
	trend, err := series(ctx, h.pool, s)
	if err != nil {
		return err
	}
	apps, err := appStats(ctx, h.pool, s)
	if err != nil {
		return err
	}
	health, err := integrations.LoadAll(ctx, h.pool, s.workspaceID)
	if err != nil {
		return err
	}
	healthSummary := map[string]int{}
	registered, active := 0, 0
	for _, x := range health {
		if (s.demo == "exclude" && x.IsDemo) || (s.demo == "only" && !x.IsDemo) {
			continue
		}
		registered++
		if x.ConnectionState == "active" {
			active++
		}
		healthSummary[x.Status]++
	}
	var rejected24 int64
	for _, x := range health {
		if !(s.demo == "exclude" && x.IsDemo) {
			rejected24 += x.Last24h.Rejected
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"range": s.rg,
		"applications": map[string]any{
			"registered": registered, "active": active, "health": healthSummary,
		},
		"events":            map[string]any{"all_time": all, "in_range": inRange, "previous_range": previous},
		"rejected_last_24h": rejected24,
		"trend":             trend,
		"top_applications":  topN(apps, 6),
	})
	return nil
}

func topN(apps []AppStat, n int) []AppStat {
	out := []AppStat{}
	for _, a := range apps {
		if a.Events > 0 && len(out) < n {
			out = append(out, a)
		}
	}
	return out
}

// Activity: GET /api/v1/analytics/activity
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request) error {
	s, err := parseScope(r, "7d")
	if err != nil {
		return err
	}
	ctx := r.Context()
	trend, err := series(ctx, h.pool, s)
	if err != nil {
		return err
	}
	cats, err := distribution(ctx, h.pool, s, "e.category", 12)
	if err != nil {
		return err
	}
	types, err := distribution(ctx, h.pool, s, "e.event_type", 15)
	if err != nil {
		return err
	}
	outcomes, err := distribution(ctx, h.pool, s, "e.outcome_class", 5)
	if err != nil {
		return err
	}
	tot, err := countTotals(ctx, h.pool, s, true)
	if err != nil {
		return err
	}
	ingestion, err := integrations.IngestionTrend(ctx, h.pool, s.workspaceID, s.appID, s.rg)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"range": s.rg, "totals": tot, "trend": trend, "categories": cats, "event_types": types,
		"outcomes": outcomes, "ingestion": ingestion,
	})
	return nil
}

// Applications: GET /api/v1/analytics/applications
func (h *Handler) Applications(w http.ResponseWriter, r *http.Request) error {
	s, err := parseScope(r, "7d")
	if err != nil {
		return err
	}
	apps, err := appStats(r.Context(), h.pool, s)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"range": s.rg, "data": apps})
	return nil
}
