// Package reports is the Report Center: references to reports that
// integrated applications published elsewhere. Orbit stores the reference
// (title, category, URL, related event), not the report file.
package reports

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/auth"
	"orbit/internal/db"
	"orbit/internal/httpx"
)

type Report struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	URL         string    `json:"url"`
	CreatedAt   time.Time `json:"created_at"`
	IsDemo      bool      `json:"is_demo"`
	Application struct {
		ID    string `json:"id"`
		Slug  string `json:"slug"`
		Name  string `json:"name"`
		Color string `json:"color"`
	} `json:"application"`
	Event *struct {
		ID        string  `json:"id"`
		EventType string  `json:"event_type"`
		Outcome   *string `json:"outcome_class"`
		Summary   *string `json:"summary"`
	} `json:"event"`
}

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

const selectReport = `SELECT r.id, r.title, r.category, r.description, r.url, r.created_at, r.is_demo,
	a.id, a.slug, a.name, a.color, e.id, e.event_type, e.outcome_class, e.summary
	FROM reports r JOIN applications a ON a.id = r.application_id LEFT JOIN events e ON e.id = r.event_ref`

func scan(row pgx.Row) (*Report, error) {
	var r Report
	var eID, eType *string
	var eOutcome, eSummary *string
	if err := row.Scan(&r.ID, &r.Title, &r.Category, &r.Description, &r.URL, &r.CreatedAt, &r.IsDemo,
		&r.Application.ID, &r.Application.Slug, &r.Application.Name, &r.Application.Color,
		&eID, &eType, &eOutcome, &eSummary); err != nil {
		return nil, err
	}
	if eID != nil {
		r.Event = &struct {
			ID        string  `json:"id"`
			EventType string  `json:"event_type"`
			Outcome   *string `json:"outcome_class"`
			Summary   *string `json:"summary"`
		}{*eID, *eType, eOutcome, eSummary}
	}
	return &r, nil
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	q := r.URL.Query()
	args := []any{p.WorkspaceID}
	add := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	conds := []string{"r.workspace_id = $1"}
	if a := q.Get("application"); a != "" {
		if !db.ValidUUID(a) {
			return httpx.BadRequest("application must be an application id")
		}
		conds = append(conds, "r.application_id = "+add(a))
	}
	if c := q.Get("category"); c != "" {
		conds = append(conds, "r.category = "+add(c))
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
		ph := add(like)
		conds = append(conds, "(r.title ILIKE "+ph+" OR r.description ILIKE "+ph+")")
	}
	switch q.Get("demo") {
	case "exclude":
		conds = append(conds, "NOT r.is_demo")
	case "only":
		conds = append(conds, "r.is_demo")
	}
	limit := httpx.QueryInt(r, "limit", 100, 1, 500)
	rows, err := h.pool.Query(r.Context(), selectReport+` WHERE `+strings.Join(conds, " AND ")+
		` ORDER BY r.created_at DESC LIMIT `+add(limit), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Report{}
	for rows.Next() {
		rep, err := scan(rows)
		if err != nil {
			return err
		}
		out = append(out, rep)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cats := []string{}
	crows, err := h.pool.Query(r.Context(), `SELECT DISTINCT category FROM reports WHERE workspace_id = $1 ORDER BY 1`, p.WorkspaceID)
	if err != nil {
		return err
	}
	defer crows.Close()
	for crows.Next() {
		var c string
		if err := crows.Scan(&c); err != nil {
			return err
		}
		cats = append(cats, c)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": out, "categories": cats})
	return crows.Err()
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	id := r.PathValue("id")
	if !db.ValidUUID(id) {
		return httpx.NotFound("report")
	}
	rep, err := scan(h.pool.QueryRow(r.Context(), selectReport+` WHERE r.workspace_id = $1 AND r.id = $2`, p.WorkspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("report")
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": rep})
	return nil
}
