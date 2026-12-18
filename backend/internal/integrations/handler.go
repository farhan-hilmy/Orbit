package integrations

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/auth"
	"orbit/internal/db"
	"orbit/internal/httpx"
	"orbit/internal/timeseries"
)

// Health statuses of an integration.
const (
	StatusHealthy      = "healthy"      // events arriving, no delivery errors in 24h
	StatusDegraded     = "degraded"     // events arriving, but some deliveries failed in 24h
	StatusFailing      = "failing"      // only failed deliveries in the last hour
	StatusIdle         = "idle"         // no event accepted for 7 days
	StatusAwaiting     = "awaiting"     // connected, no event received yet
	StatusDisconnected = "disconnected" // keys revoked by a user
)

type Window struct {
	Accepted        int64 `json:"accepted"`
	Rejected        int64 `json:"rejected"` // all failed deliveries
	AuthFailures    int64 `json:"auth_failures"`
	InvalidPayloads int64 `json:"invalid_payloads"`
	Malformed       int64 `json:"malformed"`
	RateLimited     int64 `json:"rate_limited"`
	Duplicates      int64 `json:"duplicates"`
}

type LogEntry struct {
	ID            string         `json:"id"`
	ApplicationID *string        `json:"application_id"`
	AppName       *string        `json:"application_name"`
	AppSlug       *string        `json:"application_slug"`
	AppColor      *string        `json:"application_color"`
	Type          string         `json:"type"`
	Severity      string         `json:"severity"`
	Message       string         `json:"message"`
	Details       map[string]any `json:"details"`
	OccurredAt    time.Time      `json:"occurred_at"`
	IsDemo        bool           `json:"is_demo"`
}

type Health struct {
	ApplicationID   string     `json:"application_id"`
	Slug            string     `json:"slug"`
	Name            string     `json:"name"`
	Color           string     `json:"color"`
	IconURL         string     `json:"icon_url"`
	IntegrationType string     `json:"integration_type"`
	IsDemo          bool       `json:"is_demo"`
	ConnectionState string     `json:"connection_status"` // active | disconnected
	Status          string     `json:"status"`
	StatusReason    string     `json:"status_reason"`
	ConnectedAt     *time.Time `json:"connected_at"`
	LastAcceptedAt  *time.Time `json:"last_successful_event_at"`
	LastEventAt     *time.Time `json:"last_event_at"`
	TotalEvents     int64      `json:"total_events"`
	RejectedEvents  int64      `json:"rejected_events"`
	Last1h          Window     `json:"last_1h"`
	Last24h         Window     `json:"last_24h"`
	LastError       *LogEntry  `json:"last_error"`
}

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

const healthSQL = `
SELECT a.id, a.slug, a.name, a.color, a.icon_url, a.integration_type, a.is_demo, a.status, a.connected_at,
       a.last_accepted_at, a.last_event_at, a.total_events, a.rejected_events,
       ev.a1, ev.a24,
       ie.rej1, ie.rej24, ie.auth24, ie.inv24, ie.mal24, ie.rl24, ie.dup24,
       le.id, le.type, le.severity, le.message, le.details, le.occurred_at
FROM applications a
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE received_at > now() - interval '1 hour') AS a1,
           count(*) AS a24
    FROM events WHERE application_id = a.id AND received_at > now() - interval '24 hours'
) ev
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE occurred_at > now() - interval '1 hour' AND type = ANY($2)) AS rej1,
           count(*) FILTER (WHERE type = ANY($2)) AS rej24,
           count(*) FILTER (WHERE type = 'ingestion.auth_failed') AS auth24,
           count(*) FILTER (WHERE type = 'ingestion.rejected') AS inv24,
           count(*) FILTER (WHERE type = 'ingestion.malformed') AS mal24,
           count(*) FILTER (WHERE type = 'ingestion.rate_limited') AS rl24,
           coalesce(sum(CASE WHEN type = 'ingestion.duplicate' THEN coalesce((details->>'count')::bigint, 1) END), 0) AS dup24
    FROM integration_events WHERE application_id = a.id AND occurred_at > now() - interval '24 hours'
) ie
LEFT JOIN LATERAL (
    SELECT id, type, severity, message, details, occurred_at FROM integration_events
    WHERE application_id = a.id AND severity = 'error' ORDER BY occurred_at DESC LIMIT 1
) le ON true
WHERE a.workspace_id = $1`

var rejectionTypes = []string{TypeRejected, TypeAuthFailed, TypeRateLimited, TypeMalformed}

func loadHealth(ctx context.Context, q db.DBTX, workspaceID, appID string) ([]*Health, error) {
	sql := healthSQL
	args := []any{workspaceID, rejectionTypes}
	if appID != "" {
		sql += ` AND a.id = $3`
		args = append(args, appID)
	}
	rows, err := q.Query(ctx, sql+` ORDER BY a.is_demo, lower(a.name)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Health{}
	for rows.Next() {
		var h Health
		var leID, leType, leSev, leMsg *string
		var leDetails map[string]any
		var leAt *time.Time
		if err := rows.Scan(&h.ApplicationID, &h.Slug, &h.Name, &h.Color, &h.IconURL, &h.IntegrationType, &h.IsDemo, &h.ConnectionState,
			&h.ConnectedAt, &h.LastAcceptedAt, &h.LastEventAt, &h.TotalEvents, &h.RejectedEvents,
			&h.Last1h.Accepted, &h.Last24h.Accepted,
			&h.Last1h.Rejected, &h.Last24h.Rejected, &h.Last24h.AuthFailures, &h.Last24h.InvalidPayloads, &h.Last24h.Malformed,
			&h.Last24h.RateLimited, &h.Last24h.Duplicates,
			&leID, &leType, &leSev, &leMsg, &leDetails, &leAt); err != nil {
			return nil, err
		}
		if leID != nil {
			h.LastError = &LogEntry{ID: *leID, Type: *leType, Severity: *leSev, Message: *leMsg, Details: leDetails, OccurredAt: *leAt}
		}
		h.Status, h.StatusReason = classify(&h, time.Now())
		out = append(out, &h)
	}
	return out, rows.Err()
}

func classify(h *Health, now time.Time) (string, string) {
	switch {
	case h.ConnectionState == "disconnected":
		return StatusDisconnected, "Keys were revoked; the application cannot send events"
	case h.Last1h.Rejected > 0 && h.Last1h.Accepted == 0:
		return StatusFailing, fmt.Sprintf("%d failed deliveries and no accepted events in the last hour", h.Last1h.Rejected)
	case h.LastAcceptedAt == nil && h.Last24h.Rejected == 0:
		return StatusAwaiting, "Connected; waiting for the first event"
	case h.Last24h.Rejected > 0:
		return StatusDegraded, fmt.Sprintf("%d failed deliveries in the last 24 hours", h.Last24h.Rejected)
	case h.LastAcceptedAt != nil && now.Sub(*h.LastAcceptedAt) > 7*24*time.Hour:
		return StatusIdle, "No events accepted in the last 7 days"
	case h.LastAcceptedAt == nil:
		return StatusAwaiting, "Connected; waiting for the first event"
	default:
		return StatusHealthy, "Events are being delivered without errors"
	}
}

// List returns the health of every integration plus a status summary.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	list, err := loadHealth(r.Context(), h.pool, p.WorkspaceID, "")
	if err != nil {
		return err
	}
	summary := map[string]int{}
	for _, s := range []string{StatusHealthy, StatusDegraded, StatusFailing, StatusIdle, StatusAwaiting, StatusDisconnected} {
		summary[s] = 0
	}
	for _, x := range list {
		summary[x.Status]++
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": list, "summary": summary})
	return nil
}

// LoadAll is used by the overview analytics.
func LoadAll(ctx context.Context, q db.DBTX, workspaceID string) ([]*Health, error) {
	return loadHealth(ctx, q, workspaceID, "")
}

type trendPoint struct {
	T        time.Time `json:"t"`
	Accepted int64     `json:"accepted"`
	Rejected int64     `json:"rejected"`
}

// IngestionTrend returns accepted vs rejected deliveries per bucket. appID may
// be empty for the whole workspace.
func IngestionTrend(ctx context.Context, q db.DBTX, workspaceID, appID string, rg timeseries.Range) ([]trendPoint, error) {
	appCond := ""
	args := []any{workspaceID, rg.From, rg.To, rg.BucketSQL, rejectionTypes}
	if appID != "" {
		args = append(args, appID)
		appCond = " AND application_id = $6"
	}
	rows, err := q.Query(ctx, `
		WITH buckets AS (
		    SELECT generate_series($2::timestamptz, $3::timestamptz - $4::interval, $4::interval) AS t
		), acc AS (
		    SELECT date_bin($4::interval, received_at, $2::timestamptz) AS t, count(*) AS n
		    FROM events WHERE workspace_id = $1 AND received_at >= $2 AND received_at < $3`+appCond+` GROUP BY 1
		), rej AS (
		    SELECT date_bin($4::interval, occurred_at, $2::timestamptz) AS t,
		           sum(CASE WHEN details ? 'count' THEN (details->>'count')::bigint ELSE 1 END) AS n
		    FROM integration_events WHERE workspace_id = $1 AND occurred_at >= $2 AND occurred_at < $3
		      AND type = ANY($5)`+appCond+` GROUP BY 1
		)
		SELECT b.t, coalesce(acc.n, 0), coalesce(rej.n, 0)::bigint
		FROM buckets b LEFT JOIN acc ON acc.t = b.t LEFT JOIN rej ON rej.t = b.t ORDER BY b.t`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []trendPoint{}
	for rows.Next() {
		var p trendPoint
		if err := rows.Scan(&p.T, &p.Accepted, &p.Rejected); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	id := r.PathValue("id")
	if !db.ValidUUID(id) {
		return httpx.NotFound("integration")
	}
	list, err := loadHealth(r.Context(), h.pool, p.WorkspaceID, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return httpx.NotFound("integration")
	}
	rg := timeseries.Parse(r, "24h")
	trend, err := IngestionTrend(r.Context(), h.pool, p.WorkspaceID, id, rg)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": list[0], "trend": trend, "range": rg})
	return nil
}

// Activities lists integration activity for one application.
func (h *Handler) Activities(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !db.ValidUUID(id) {
		return httpx.NotFound("integration")
	}
	return h.listLog(w, r, id)
}

// AllActivities lists integration activity across the workspace.
func (h *Handler) AllActivities(w http.ResponseWriter, r *http.Request) error {
	return h.listLog(w, r, "")
}

func (h *Handler) listLog(w http.ResponseWriter, r *http.Request, appID string) error {
	p := auth.From(r.Context())
	args := []any{p.WorkspaceID}
	conds := []string{"ie.workspace_id = $1"}
	add := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if appID != "" {
		var exists bool
		if err := h.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM applications WHERE id = $1 AND workspace_id = $2)`, appID, p.WorkspaceID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return httpx.NotFound("integration")
		}
		conds = append(conds, "ie.application_id = "+add(appID))
	}
	q := r.URL.Query()
	if s := q.Get("severity"); s != "" {
		conds = append(conds, "ie.severity = ANY("+add(strings.Split(s, ","))+")")
	}
	if t := q.Get("type"); t != "" {
		conds = append(conds, "ie.type = ANY("+add(strings.Split(t, ","))+")")
	}
	if b := q.Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			return httpx.BadRequest("before must be an RFC 3339 timestamp")
		}
		conds = append(conds, "ie.occurred_at < "+add(t))
	}
	limit := httpx.QueryInt(r, "limit", 50, 1, 200)
	rows, err := h.pool.Query(r.Context(), `
		SELECT ie.id, ie.application_id, a.name, a.slug, a.color, ie.type, ie.severity, ie.message, ie.details, ie.occurred_at, ie.is_demo
		FROM integration_events ie LEFT JOIN applications a ON a.id = ie.application_id
		WHERE `+strings.Join(conds, " AND ")+` ORDER BY ie.occurred_at DESC LIMIT `+add(limit+1), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var e LogEntry
		if err := rows.Scan(&e.ID, &e.ApplicationID, &e.AppName, &e.AppSlug, &e.AppColor, &e.Type, &e.Severity, &e.Message, &e.Details, &e.OccurredAt, &e.IsDemo); err != nil {
			return err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var next *string
	if len(out) > limit {
		out = out[:limit]
		s := out[len(out)-1].OccurredAt.Format(time.RFC3339Nano)
		next = &s
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": out, "next_before": next})
	return nil
}
