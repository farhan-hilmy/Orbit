// Package apps is the application registry: register, edit, disconnect and
// delete applications, and manage their ingestion credentials.
package apps

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/audit"
	"orbit/internal/auth"
	"orbit/internal/db"
	"orbit/internal/httpx"
	"orbit/internal/integrations"
)

type Credential struct {
	ID         string     `json:"id"`
	KeyID      string     `json:"key_id"`
	Hint       string     `json:"hint"` // masked preview, e.g. orb_abc…_••••wxyz
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

type Application struct {
	ID              string      `json:"id"`
	Slug            string      `json:"slug"`
	Name            string      `json:"name"`
	Description     string      `json:"description"`
	IconURL         string      `json:"icon_url"`
	Color           string      `json:"color"`
	IntegrationType string      `json:"integration_type"`
	Status          string      `json:"status"`
	IsDemo          bool        `json:"is_demo"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
	ConnectedAt     *time.Time  `json:"connected_at"`
	DisconnectedAt  *time.Time  `json:"disconnected_at"`
	LastEventAt     *time.Time  `json:"last_event_at"`
	LastAcceptedAt  *time.Time  `json:"last_accepted_at"`
	TotalEvents     int64       `json:"total_events"`
	RejectedEvents  int64       `json:"rejected_events"`
	Credential      *Credential `json:"credential"` // the active credential, if any
}

// IssuedCredential is returned only once, when a key is generated.
type IssuedCredential struct {
	Credential
	Key string `json:"key"`
}

type Handler struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewHandler(pool *pgxpool.Pool, log *slog.Logger) *Handler { return &Handler{pool: pool, log: log} }

const selectApp = `
SELECT a.id, a.slug, a.name, a.description, a.icon_url, a.color, a.integration_type, a.status, a.is_demo,
       a.created_at, a.updated_at, a.connected_at, a.disconnected_at, a.last_event_at, a.last_accepted_at,
       a.total_events, a.rejected_events,
       c.id, c.key_id, c.secret_hint, c.created_at, c.last_used_at
FROM applications a
LEFT JOIN LATERAL (
    SELECT id, key_id, secret_hint, created_at, last_used_at FROM api_credentials
    WHERE application_id = a.id AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1
) c ON true`

func scanApp(row pgx.Row) (*Application, error) {
	var a Application
	var cID, cKey, cHint *string
	var cCreated, cUsed *time.Time
	err := row.Scan(&a.ID, &a.Slug, &a.Name, &a.Description, &a.IconURL, &a.Color, &a.IntegrationType, &a.Status, &a.IsDemo,
		&a.CreatedAt, &a.UpdatedAt, &a.ConnectedAt, &a.DisconnectedAt, &a.LastEventAt, &a.LastAcceptedAt,
		&a.TotalEvents, &a.RejectedEvents, &cID, &cKey, &cHint, &cCreated, &cUsed)
	if err != nil {
		return nil, err
	}
	if cID != nil {
		a.Credential = &Credential{ID: *cID, KeyID: *cKey, Hint: maskKey(*cKey, *cHint), CreatedAt: *cCreated, LastUsedAt: cUsed}
	}
	return &a, nil
}

func maskKey(keyID, hint string) string {
	return auth.APIKeyPrefix + keyID + "_••••••••" + hint
}

// Get loads one application of the workspace.
func Get(ctx context.Context, q db.DBTX, workspaceID, id string) (*Application, error) {
	if !db.ValidUUID(id) {
		return nil, httpx.NotFound("application")
	}
	a, err := scanApp(q.QueryRow(ctx, selectApp+` WHERE a.workspace_id = $1 AND a.id = $2`, workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("application")
	}
	return a, err
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	rows, err := h.pool.Query(r.Context(), selectApp+` WHERE a.workspace_id = $1 ORDER BY a.is_demo, lower(a.name)`, p.WorkspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Application{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			return err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
	return nil
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	a, err := Get(r.Context(), h.pool, auth.From(r.Context()).WorkspaceID, r.PathValue("id"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": a})
	return nil
}

// ---- create ----

type createReq struct {
	Name            string `json:"name"`
	Slug            string `json:"slug"`
	Description     string `json:"description"`
	IconURL         string `json:"icon_url"`
	Color           string `json:"color"`
	IntegrationType string `json:"integration_type"`
}

var (
	slugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

var integrationTypes = map[string]bool{"rest": true, "webhook": true, "sdk": true}

func validateFields(name, description, iconURL, color, itype *string) []httpx.FieldError {
	var errs []httpx.FieldError
	if name != nil {
		*name = strings.TrimSpace(*name)
		if *name == "" || len(*name) > 80 {
			errs = append(errs, httpx.FieldError{Field: "name", Message: "name is required (max 80 characters)"})
		}
	}
	if description != nil {
		*description = strings.TrimSpace(*description)
		if len(*description) > 500 {
			errs = append(errs, httpx.FieldError{Field: "description", Message: "description must be at most 500 characters"})
		}
	}
	if iconURL != nil {
		*iconURL = strings.TrimSpace(*iconURL)
		if *iconURL != "" && !IsHTTPURL(*iconURL) {
			errs = append(errs, httpx.FieldError{Field: "icon_url", Message: "icon URL must be an http(s) URL"})
		}
	}
	if color != nil && *color != "" && !colorRe.MatchString(*color) {
		errs = append(errs, httpx.FieldError{Field: "color", Message: "color must be a hex value like #4f46e5"})
	}
	if itype != nil && !integrationTypes[*itype] {
		errs = append(errs, httpx.FieldError{Field: "integration_type", Message: "integration type must be rest, webhook or sdk"})
	}
	return errs
}

// IsHTTPURL accepts only absolute http and https URLs (never javascript: etc).
func IsHTTPURL(s string) bool {
	if len(s) > 2000 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-")
	}
	return out
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var req createReq
	if err := httpx.DecodeJSON(w, r, &req, 32<<10); err != nil {
		return err
	}
	if req.IntegrationType == "" {
		req.IntegrationType = "rest"
	}
	errs := validateFields(&req.Name, &req.Description, &req.IconURL, &req.Color, &req.IntegrationType)
	req.Slug = strings.TrimSpace(req.Slug)
	if req.Slug == "" {
		req.Slug = Slugify(req.Name)
	}
	if !slugRe.MatchString(req.Slug) {
		errs = append(errs, httpx.FieldError{Field: "slug", Message: "identifier must be 2-63 lowercase letters, digits or dashes"})
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}

	var app *Application
	var issued *IssuedCredential
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(r.Context(), `INSERT INTO applications
			(workspace_id, slug, name, description, icon_url, color, integration_type, connected_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now()) RETURNING id`,
			p.WorkspaceID, req.Slug, req.Name, req.Description, req.IconURL, req.Color, req.IntegrationType).Scan(&id); err != nil {
			return err
		}
		var err error
		if issued, err = issueCredential(r.Context(), tx, id, p.UserID); err != nil {
			return err
		}
		if err := integrations.Record(r.Context(), tx, integrations.Event{
			WorkspaceID: p.WorkspaceID, ApplicationID: id, Type: integrations.TypeCredentialIssued, Severity: integrations.SeverityInfo,
			Message: "Application registered and ingestion credential issued", Details: map[string]any{"key_id": issued.KeyID, "by": p.Email},
		}); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email, IP: httpx.ClientIP(r),
			Action: "application.created", TargetType: "application", TargetID: id, TargetName: req.Name,
			Details: map[string]any{"slug": req.Slug, "integration_type": req.IntegrationType},
		}); err != nil {
			return err
		}
		app, err = Get(r.Context(), tx, p.WorkspaceID, id)
		return err
	})
	if db.IsUniqueViolation(err) {
		return httpx.Validation([]httpx.FieldError{{Field: "slug", Message: "an application with this identifier already exists"}})
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"data": app, "credential": issued})
	return nil
}

func issueCredential(ctx context.Context, tx pgx.Tx, appID, userID string) (*IssuedCredential, error) {
	k := auth.GenerateAPIKey()
	var c IssuedCredential
	err := tx.QueryRow(ctx, `INSERT INTO api_credentials (application_id, key_id, secret_hash, secret_hint, created_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING id, created_at`, appID, k.KeyID, k.Hash, k.Hint, userID).Scan(&c.ID, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.KeyID, c.Key, c.Hint = k.KeyID, k.Key, maskKey(k.KeyID, k.Hint)
	return &c, nil
}

// ---- update ----

type updateReq struct {
	Name            *string `json:"name"`
	Description     *string `json:"description"`
	IconURL         *string `json:"icon_url"`
	Color           *string `json:"color"`
	IntegrationType *string `json:"integration_type"`
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var req updateReq
	if err := httpx.DecodeJSON(w, r, &req, 32<<10); err != nil {
		return err
	}
	if errs := validateFields(req.Name, req.Description, req.IconURL, req.Color, req.IntegrationType); len(errs) > 0 {
		return httpx.Validation(errs)
	}
	var app *Application
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		before, err := Get(r.Context(), tx, p.WorkspaceID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE applications SET
			name = coalesce($3, name), description = coalesce($4, description), icon_url = coalesce($5, icon_url),
			color = coalesce($6, color), integration_type = coalesce($7, integration_type), updated_at = now()
			WHERE workspace_id = $1 AND id = $2`,
			p.WorkspaceID, before.ID, req.Name, req.Description, req.IconURL, req.Color, req.IntegrationType); err != nil {
			return err
		}
		changed := map[string]any{}
		for k, v := range map[string]*string{"name": req.Name, "description": req.Description, "icon_url": req.IconURL, "color": req.Color, "integration_type": req.IntegrationType} {
			if v != nil {
				changed[k] = *v
			}
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email, IP: httpx.ClientIP(r),
			Action: "application.updated", TargetType: "application", TargetID: before.ID, TargetName: before.Name, Details: changed,
		}); err != nil {
			return err
		}
		app, err = Get(r.Context(), tx, p.WorkspaceID, before.ID)
		return err
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": app})
	return nil
}

// ---- delete ----

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		app, err := Get(r.Context(), tx, p.WorkspaceID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM applications WHERE workspace_id = $1 AND id = $2`, p.WorkspaceID, app.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email, IP: httpx.ClientIP(r),
			Action: "application.deleted", TargetType: "application", TargetID: app.ID, TargetName: app.Name,
			Details: map[string]any{"slug": app.Slug, "events_deleted": app.TotalEvents},
		})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- credentials ----

// RegenerateCredential revokes every active key and issues a new one. On a
// disconnected application this also reconnects it.
func (h *Handler) RegenerateCredential(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var app *Application
	var issued *IssuedCredential
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		before, err := Get(r.Context(), tx, p.WorkspaceID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE api_credentials SET revoked_at = now() WHERE application_id = $1 AND revoked_at IS NULL`, before.ID); err != nil {
			return err
		}
		if issued, err = issueCredential(r.Context(), tx, before.ID, p.UserID); err != nil {
			return err
		}
		reconnected := before.Status == "disconnected"
		if _, err := tx.Exec(r.Context(), `UPDATE applications SET status = 'active', updated_at = now(),
			connected_at = CASE WHEN status = 'disconnected' OR connected_at IS NULL THEN now() ELSE connected_at END,
			disconnected_at = NULL WHERE id = $1`, before.ID); err != nil {
			return err
		}
		evType, msg := integrations.TypeCredentialRotate, "Ingestion credential regenerated; previous keys revoked"
		if reconnected {
			evType, msg = integrations.TypeConnected, "Integration reconnected with a new ingestion credential"
		}
		if err := integrations.Record(r.Context(), tx, integrations.Event{
			WorkspaceID: p.WorkspaceID, ApplicationID: before.ID, Type: evType, Severity: integrations.SeverityInfo, IsDemo: before.IsDemo,
			Message: msg, Details: map[string]any{"key_id": issued.KeyID, "by": p.Email},
		}); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email, IP: httpx.ClientIP(r),
			Action: "application.credential_regenerated", TargetType: "application", TargetID: before.ID, TargetName: before.Name,
			Details: map[string]any{"key_id": issued.KeyID, "reconnected": reconnected},
		}); err != nil {
			return err
		}
		app, err = Get(r.Context(), tx, p.WorkspaceID, before.ID)
		return err
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": app, "credential": issued})
	return nil
}

// Disconnect revokes every key; the application and its history are kept.
func (h *Handler) Disconnect(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var app *Application
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		before, err := Get(r.Context(), tx, p.WorkspaceID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if before.Status == "disconnected" {
			return httpx.Conflict("application is already disconnected")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE api_credentials SET revoked_at = now() WHERE application_id = $1 AND revoked_at IS NULL`, before.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE applications SET status = 'disconnected', disconnected_at = now(), updated_at = now() WHERE id = $1`, before.ID); err != nil {
			return err
		}
		if err := integrations.Record(r.Context(), tx, integrations.Event{
			WorkspaceID: p.WorkspaceID, ApplicationID: before.ID, Type: integrations.TypeDisconnected, Severity: integrations.SeverityWarning, IsDemo: before.IsDemo,
			Message: "Integration disconnected; all ingestion keys revoked", Details: map[string]any{"by": p.Email},
		}); err != nil {
			return err
		}
		if err := audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email, IP: httpx.ClientIP(r),
			Action: "application.disconnected", TargetType: "application", TargetID: before.ID, TargetName: before.Name,
		}); err != nil {
			return err
		}
		app, err = Get(r.Context(), tx, p.WorkspaceID, before.ID)
		return err
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": app})
	return nil
}

func (h *Handler) ListCredentials(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	app, err := Get(r.Context(), h.pool, p.WorkspaceID, r.PathValue("id"))
	if err != nil {
		return err
	}
	rows, err := h.pool.Query(r.Context(), `SELECT id, key_id, secret_hint, created_at, last_used_at, revoked_at
		FROM api_credentials WHERE application_id = $1 ORDER BY created_at DESC LIMIT 50`, app.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Credential{}
	for rows.Next() {
		var c Credential
		var hint string
		if err := rows.Scan(&c.ID, &c.KeyID, &hint, &c.CreatedAt, &c.LastUsedAt, &c.RevokedAt); err != nil {
			return err
		}
		c.Hint = maskKey(c.KeyID, hint)
		out = append(out, c)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
	return rows.Err()
}
