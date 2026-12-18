package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/httpx"
	"orbit/internal/integrations"
)

type Handler struct {
	pool      *pgxpool.Pool
	cfg       config.Config
	log       *slog.Logger
	limiter   *httpx.RateLimiter
	logLimits *httpx.Throttle // keeps rate-limit / auth-failure entries from flooding the log
}

func NewHandler(pool *pgxpool.Pool, cfg config.Config, log *slog.Logger) *Handler {
	return &Handler{
		pool: pool, cfg: cfg, log: log,
		limiter:   httpx.NewRateLimiter(cfg.IngestRatePerSec, cfg.IngestBurst),
		logLimits: httpx.NewThrottle(10 * time.Second),
	}
}

type credentialRef struct {
	ID  string
	App AppRef
}

// authenticate resolves the ingestion key to an application. Failures that can
// be attributed to an application are recorded as integration activity.
func (h *Handler) authenticate(r *http.Request, allowQuery bool) (*credentialRef, error) {
	key := ""
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		key = strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	if key == "" {
		key = strings.TrimSpace(r.Header.Get("X-Orbit-Key"))
	}
	if key == "" && allowQuery {
		key = r.URL.Query().Get("key")
	}
	if key == "" {
		return nil, httpx.Unauthorized("missing ingestion key: send it as 'Authorization: Bearer orb_…' or 'X-Orbit-Key'")
	}
	keyID, ok := auth.ParseAPIKey(key)
	if !ok {
		return nil, httpx.Unauthorized("malformed ingestion key")
	}

	var c credentialRef
	var hash []byte
	var revoked *time.Time
	err := h.pool.QueryRow(r.Context(), `
		SELECT c.id, c.secret_hash, c.revoked_at, a.id, a.workspace_id, a.slug, a.name, a.status, a.is_demo, a.total_events
		FROM api_credentials c JOIN applications a ON a.id = c.application_id WHERE c.key_id = $1`, keyID).
		Scan(&c.ID, &hash, &revoked, &c.App.ID, &c.App.WorkspaceID, &c.App.Slug, &c.App.Name, &c.App.Status, &c.App.IsDemo, &c.App.TotalEvents)
	if errors.Is(err, pgx.ErrNoRows) {
		h.log.Warn("ingestion with unknown key", "key_id", keyID, "ip", httpx.ClientIP(r))
		return nil, httpx.Unauthorized("invalid ingestion key")
	}
	if err != nil {
		return nil, err
	}

	reason := ""
	switch {
	case !auth.EqualHash(hash, auth.HashToken(key)):
		reason = "key secret does not match"
	case revoked != nil && c.App.Status == "disconnected":
		reason = "application is disconnected"
	case revoked != nil:
		reason = "key was revoked"
	}
	if reason != "" {
		if h.logLimits.Ok("auth:" + c.App.ID) {
			h.recordAsync(integrations.Event{
				WorkspaceID: c.App.WorkspaceID, ApplicationID: c.App.ID, Type: integrations.TypeAuthFailed,
				Severity: integrations.SeverityError, Message: "Authentication failed: " + reason,
				Details: map[string]any{"key_id": keyID, "ip": httpx.ClientIP(r), "path": r.URL.Path},
			})
		}
		return nil, httpx.Unauthorized("invalid ingestion key: " + reason)
	}

	if ok, wait := h.limiter.Allow(c.ID); !ok {
		if h.logLimits.Ok("rl:" + c.App.ID) {
			h.recordAsync(integrations.Event{
				WorkspaceID: c.App.WorkspaceID, ApplicationID: c.App.ID, Type: integrations.TypeRateLimited,
				Severity: integrations.SeverityWarning, Message: "Requests rate-limited",
				Details: map[string]any{"limit_per_sec": h.cfg.IngestRatePerSec, "burst": h.cfg.IngestBurst},
			})
		}
		e := httpx.NewError(http.StatusTooManyRequests, "rate_limited", "too many requests for this key, retry later")
		e.Details = map[string]any{"retry_after_ms": wait.Milliseconds()}
		return nil, e
	}
	_, _ = h.pool.Exec(r.Context(), `UPDATE api_credentials SET last_used_at = now() WHERE id = $1`, c.ID)
	return &c, nil
}

// recordAsync stores an integration event without failing the request.
func (h *Handler) recordAsync(e integrations.Event) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := integrations.Record(ctx, h.pool, e); err != nil {
		h.log.Error("record integration event", "err", err, "type", e.Type)
	}
}

// readBody reads the request body and records oversize / unreadable bodies.
func (h *Handler) readBody(w http.ResponseWriter, r *http.Request, c *credentialRef, limit int64) ([]byte, error) {
	body, err := httpx.ReadBody(w, r, limit)
	if err != nil {
		msg := "Request body could not be read"
		var maxErr *http.MaxBytesError
		var apiErr *httpx.Error
		if errors.As(err, &maxErr) {
			msg = fmt.Sprintf("Payload rejected: body exceeds %d bytes", limit)
		} else if errors.As(err, &apiErr) {
			msg = "Payload rejected: " + apiErr.Message
		}
		h.recordAsync(integrations.Event{
			WorkspaceID: c.App.WorkspaceID, ApplicationID: c.App.ID, Type: integrations.TypeMalformed,
			Severity: integrations.SeverityError, Message: msg, Details: map[string]any{"path": r.URL.Path},
		})
		return nil, err
	}
	return body, nil
}

func (h *Handler) rejectInvalid(c *credentialRef, raw []byte, errs []httpx.FieldError, index *int) {
	details := map[string]any{"errors": errs, "payload_preview": preview(raw)}
	if index != nil {
		details["batch_index"] = *index
	}
	msg := "Invalid payload: " + errs[0].Message
	if errs[0].Field != "" {
		msg = "Invalid payload: " + errs[0].Field + ": " + errs[0].Message
	}
	h.recordAsync(integrations.Event{
		WorkspaceID: c.App.WorkspaceID, ApplicationID: c.App.ID, Type: integrations.TypeRejected,
		Severity: integrations.SeverityError, Message: msg, Details: details,
	})
}

func preview(raw []byte) string {
	const max = 2048
	if len(raw) > max {
		return string(raw[:max]) + "…"
	}
	return string(raw)
}

// ---- POST /api/v1/events ----

func (h *Handler) Single(w http.ResponseWriter, r *http.Request) error {
	c, err := h.authenticate(r, false)
	if err != nil {
		return err
	}
	body, err := h.readBody(w, r, c, h.cfg.MaxEventBytes)
	if err != nil {
		return err
	}
	return h.storeOne(w, r, c, body, r.Header.Get("Idempotency-Key"))
}

func (h *Handler) storeOne(w http.ResponseWriter, r *http.Request, c *credentialRef, body []byte, fallbackID string) error {
	now := time.Now().UTC()
	n, errs := Normalize(body, c.App.Slug, fallbackID, now)
	if errs != nil {
		h.rejectInvalid(c, body, errs, nil)
		return httpx.Validation(errs)
	}
	var results []Result
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		var err error
		results, err = StoreEvents(r.Context(), tx, c.App, []*Normalized{n}, now, false)
		return err
	})
	if err != nil {
		return err
	}
	res := results[0]
	status, code := "accepted", http.StatusAccepted
	if res.Duplicate {
		status, code = "duplicate", http.StatusOK
	}
	httpx.WriteJSON(w, code, map[string]any{
		"status": status, "id": res.ID, "event_id": res.EventID, "received_at": now,
	})
	return nil
}

// ---- POST /api/v1/events/batch ----

type batchItem struct {
	Index   int                `json:"index"`
	Status  string             `json:"status"` // accepted | duplicate | rejected
	ID      string             `json:"id,omitempty"`
	EventID string             `json:"event_id,omitempty"`
	Errors  []httpx.FieldError `json:"errors,omitempty"`
}

func (h *Handler) Batch(w http.ResponseWriter, r *http.Request) error {
	c, err := h.authenticate(r, false)
	if err != nil {
		return err
	}
	body, err := h.readBody(w, r, c, h.cfg.MaxBatchBytes)
	if err != nil {
		return err
	}

	// Accept {"events": [...]} or a bare array.
	var items []json.RawMessage
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		err = json.Unmarshal(trimmed, &items)
	} else {
		var wrapper struct {
			Events []json.RawMessage `json:"events"`
		}
		err = json.Unmarshal(trimmed, &wrapper)
		items = wrapper.Events
	}
	if err != nil || len(items) == 0 {
		fe := []httpx.FieldError{{Field: "events", Message: "body must be {\"events\": [ … ]} or a JSON array with at least one event"}}
		h.rejectInvalid(c, body, fe, nil)
		return httpx.Validation(fe)
	}
	if len(items) > h.cfg.MaxBatchSize {
		fe := []httpx.FieldError{{Field: "events", Message: "a batch can hold at most " + strconv.Itoa(h.cfg.MaxBatchSize) + " events"}}
		h.rejectInvalid(c, body[:min(len(body), 512)], fe, nil)
		return httpx.Validation(fe)
	}

	now := time.Now().UTC()
	out := make([]batchItem, len(items))
	var valid []*Normalized
	var validIdx []int
	rejected := 0
	for i, raw := range items {
		n, errs := Normalize(raw, c.App.Slug, "", now)
		if errs != nil {
			out[i] = batchItem{Index: i, Status: "rejected", Errors: errs}
			rejected++
			idx := i
			h.rejectInvalid(c, raw, errs, &idx)
			continue
		}
		valid = append(valid, n)
		validIdx = append(validIdx, i)
	}

	accepted, duplicates := 0, 0
	if len(valid) > 0 {
		var results []Result
		err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
			var err error
			results, err = StoreEvents(r.Context(), tx, c.App, valid, now, false)
			return err
		})
		if err != nil {
			return err
		}
		for j, res := range results {
			i := validIdx[j]
			st := "accepted"
			if res.Duplicate {
				st = "duplicate"
				duplicates++
			} else {
				accepted++
			}
			out[i] = batchItem{Index: i, Status: st, ID: res.ID, EventID: res.EventID}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"accepted": accepted, "duplicates": duplicates, "rejected": rejected, "received_at": now, "results": out,
	})
	return nil
}

// ---- POST /api/v1/webhooks ----

// Webhook accepts any JSON body. A body that already is an Orbit envelope is
// stored as such; anything else is wrapped: the body becomes the payload and
// the event type comes from X-Orbit-Event-Type (or ?event_type=), defaulting
// to "webhook.received". The key may also be passed as ?key= for senders
// that cannot set headers.
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) error {
	c, err := h.authenticate(r, true)
	if err != nil {
		return err
	}
	body, err := h.readBody(w, r, c, h.cfg.MaxEventBytes)
	if err != nil {
		return err
	}
	fallbackID := firstNonEmpty(r.Header.Get("X-Orbit-Event-Id"), r.Header.Get("Idempotency-Key"))

	var probe map[string]json.RawMessage
	if json.Unmarshal(body, &probe) == nil {
		if _, ok := probe["event_type"]; ok {
			return h.storeOne(w, r, c, body, fallbackID)
		}
	}
	if !json.Valid(body) {
		fe := []httpx.FieldError{{Message: "webhook body must be valid JSON"}}
		h.rejectInvalid(c, body, fe, nil)
		return httpx.Validation(fe)
	}
	eventType := firstNonEmpty(r.Header.Get("X-Orbit-Event-Type"), r.URL.Query().Get("event_type"), "webhook.received")
	wrapped := map[string]any{
		"event_type": eventType,
		"payload":    json.RawMessage(body),
		"metadata":   map[string]any{"delivery": "webhook", "content_type": r.Header.Get("Content-Type")},
	}
	if fallbackID != "" {
		wrapped["id"] = fallbackID
	}
	if s := r.Header.Get("X-Orbit-Summary"); s != "" {
		wrapped["summary"] = s
	}
	env, _ := json.Marshal(wrapped)
	return h.storeOne(w, r, c, env, "")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
