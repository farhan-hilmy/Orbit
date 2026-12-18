// Package auth handles user accounts, browser sessions and the principal of
// an authenticated request.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"orbit/internal/audit"
	"orbit/internal/config"
	"orbit/internal/db"
	"orbit/internal/httpx"
)

const SessionCookie = "orbit_session"

// Principal is the signed-in user of a request.
type Principal struct {
	UserID        string `json:"id"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
}

type ctxKey struct{}

func From(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

type Service struct {
	pool    *pgxpool.Pool
	cfg     config.Config
	log     *slog.Logger
	limiter *httpx.RateLimiter
	dummy   []byte
}

func NewService(pool *pgxpool.Pool, cfg config.Config, log *slog.Logger) *Service {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("orbit-timing-equaliser"), 12)
	return &Service{
		pool: pool, cfg: cfg, log: log,
		// 10 attempts per minute per client IP for login/register.
		limiter: httpx.NewRateLimiter(10.0/60.0, 10),
		dummy:   dummy,
	}
}

// RequireUser rejects requests without a valid session.
func (s *Service) RequireUser(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, err := r.Cookie(SessionCookie)
		if err != nil || c.Value == "" || len(c.Value) > 128 {
			return httpx.Unauthorized("sign in required")
		}
		var p Principal
		err = s.pool.QueryRow(r.Context(), `
			SELECT u.id, u.email, u.name, w.id, w.name
			FROM sessions s JOIN users u ON u.id = s.user_id JOIN workspaces w ON w.id = u.workspace_id
			WHERE s.token_hash = $1 AND s.expires_at > now()`, HashToken(c.Value)).
			Scan(&p.UserID, &p.Email, &p.Name, &p.WorkspaceID, &p.WorkspaceName)
		if errors.Is(err, pgx.ErrNoRows) {
			clearCookie(w, s.cfg)
			return httpx.Unauthorized("session expired, sign in again")
		}
		if err != nil {
			return err
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, &p)))
	}
}

type registerReq struct {
	Name          string `json:"name"`
	Email         string `json:"email"`
	Password      string `json:"password"`
	WorkspaceName string `json:"workspace_name"`
}

func (s *Service) Register(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.AllowSignup {
		return httpx.Forbidden("sign-up is disabled on this Orbit instance")
	}
	if err := s.rateLimit(r); err != nil {
		return err
	}
	var req registerReq
	if err := httpx.DecodeJSON(w, r, &req, 16<<10); err != nil {
		return err
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.WorkspaceName = strings.TrimSpace(req.WorkspaceName)
	var errs []httpx.FieldError
	if req.Name == "" || len(req.Name) > 100 {
		errs = append(errs, httpx.FieldError{Field: "name", Message: "name is required (max 100 characters)"})
	}
	if _, err := mail.ParseAddress(req.Email); err != nil || len(req.Email) > 254 {
		errs = append(errs, httpx.FieldError{Field: "email", Message: "a valid email address is required"})
	}
	if len(req.Password) < 10 || len(req.Password) > 72 {
		errs = append(errs, httpx.FieldError{Field: "password", Message: "password must be 10 to 72 characters"})
	}
	if req.WorkspaceName == "" {
		req.WorkspaceName = req.Name + "'s workspace"
	}
	if len(req.WorkspaceName) > 100 {
		errs = append(errs, httpx.FieldError{Field: "workspace_name", Message: "workspace name is too long"})
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 12)
	if err != nil {
		return err
	}

	var userID, wsID string
	err = pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO workspaces (name) VALUES ($1) RETURNING id`, req.WorkspaceName).Scan(&wsID); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO users (workspace_id, email, name, password_hash) VALUES ($1, $2, $3, $4) RETURNING id`,
			wsID, req.Email, req.Name, string(hash)).Scan(&userID); err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{
			WorkspaceID: wsID, ActorUserID: userID, ActorEmail: req.Email,
			Action: "user.registered", TargetType: "user", TargetID: userID, TargetName: req.Email, IP: httpx.ClientIP(r),
		})
	})
	if db.IsUniqueViolation(err) {
		return httpx.Validation([]httpx.FieldError{{Field: "email", Message: "an account with this email already exists"}})
	}
	if err != nil {
		return err
	}
	if err := s.startSession(w, r, userID); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"user": Principal{
		UserID: userID, Email: req.Email, Name: req.Name, WorkspaceID: wsID, WorkspaceName: req.WorkspaceName}})
	return nil
}

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Service) Login(w http.ResponseWriter, r *http.Request) error {
	if err := s.rateLimit(r); err != nil {
		return err
	}
	var req loginReq
	if err := httpx.DecodeJSON(w, r, &req, 16<<10); err != nil {
		return err
	}
	var p Principal
	var hash string
	err := s.pool.QueryRow(r.Context(), `
		SELECT u.id, u.email, u.name, u.password_hash, w.id, w.name
		FROM users u JOIN workspaces w ON w.id = u.workspace_id WHERE lower(u.email) = lower($1)`,
		strings.TrimSpace(req.Email)).Scan(&p.UserID, &p.Email, &p.Name, &hash, &p.WorkspaceID, &p.WorkspaceName)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(s.dummy, []byte(req.Password)) // equalise timing
		return httpx.Unauthorized("invalid email or password")
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		return httpx.Unauthorized("invalid email or password")
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET last_login_at = now() WHERE id = $1`, p.UserID); err != nil {
		return err
	}
	if err := s.startSession(w, r, p.UserID); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": p})
	return nil
}

func (s *Service) Logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		if _, err := s.pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, HashToken(c.Value)); err != nil {
			return err
		}
	}
	clearCookie(w, s.cfg)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) Me(w http.ResponseWriter, r *http.Request) error {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": From(r.Context())})
	return nil
}

// Config exposes the public, non-secret settings the UI needs before login.
func (s *Service) PublicConfig(w http.ResponseWriter, r *http.Request) error {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"allow_signup": s.cfg.AllowSignup,
		"public_url":   s.cfg.PublicURL,
		"limits": map[string]any{
			"max_event_bytes": s.cfg.MaxEventBytes,
			"max_batch_bytes": s.cfg.MaxBatchBytes,
			"max_batch_size":  s.cfg.MaxBatchSize,
		},
	})
	return nil
}

func (s *Service) startSession(w http.ResponseWriter, r *http.Request, userID string) error {
	token := RandomToken(32)
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	expires := time.Now().Add(s.cfg.SessionTTL)
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO sessions (user_id, token_hash, expires_at, user_agent, ip) VALUES ($1, $2, $3, $4, $5)`,
		userID, HashToken(token), expires, ua, httpx.ClientIP(r)); err != nil {
		return err
	}
	// Opportunistic cleanup of expired sessions.
	_, _ = s.pool.Exec(r.Context(), `DELETE FROM sessions WHERE expires_at < now()`)
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func clearCookie(w http.ResponseWriter, cfg config.Config) {
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
}

func (s *Service) rateLimit(r *http.Request) error {
	if ok, _ := s.limiter.Allow("auth:" + httpx.ClientIP(r)); !ok {
		return httpx.NewError(http.StatusTooManyRequests, "rate_limited", "too many attempts, try again in a minute")
	}
	return nil
}
