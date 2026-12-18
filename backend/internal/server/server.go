// Package server wires every module into one HTTP handler.
package server

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/activity"
	"orbit/internal/analytics"
	"orbit/internal/apps"
	"orbit/internal/audit"
	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/demo"
	"orbit/internal/httpx"
	"orbit/internal/ingest"
	"orbit/internal/integrations"
	"orbit/internal/reports"
)

func New(pool *pgxpool.Pool, cfg config.Config, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	h := func(fn httpx.HandlerFunc) http.Handler { return httpx.Handle(log, fn) }

	authSvc := auth.NewService(pool, cfg, log)
	user := func(fn httpx.HandlerFunc) http.Handler { return h(authSvc.RequireUser(fn)) }

	appsH := apps.NewHandler(pool, log)
	ingestH := ingest.NewHandler(pool, cfg, log)
	activityH := activity.NewHandler(pool)
	integrationsH := integrations.NewHandler(pool)
	analyticsH := analytics.NewHandler(pool)
	reportsH := reports.NewHandler(pool)
	demoH := demo.NewHandler(pool)

	// Health check for orchestration.
	mux.Handle("GET /healthz", h(func(w http.ResponseWriter, r *http.Request) error {
		if err := pool.Ping(r.Context()); err != nil {
			return httpx.NewError(http.StatusServiceUnavailable, "unavailable", "database unreachable")
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return nil
	}))

	// Accounts and sessions.
	mux.Handle("GET /api/v1/config", h(authSvc.PublicConfig))
	mux.Handle("POST /api/v1/auth/register", h(authSvc.Register))
	mux.Handle("POST /api/v1/auth/login", h(authSvc.Login))
	mux.Handle("POST /api/v1/auth/logout", h(authSvc.Logout))
	mux.Handle("GET /api/v1/auth/me", user(authSvc.Me))

	// Application registry (user session).
	mux.Handle("POST /api/v1/applications", user(appsH.Create))
	mux.Handle("GET /api/v1/applications", user(appsH.List))
	mux.Handle("GET /api/v1/applications/{id}", user(appsH.Get))
	mux.Handle("PATCH /api/v1/applications/{id}", user(appsH.Update))
	mux.Handle("DELETE /api/v1/applications/{id}", user(appsH.Delete))
	mux.Handle("GET /api/v1/applications/{id}/credentials", user(appsH.ListCredentials))
	mux.Handle("POST /api/v1/applications/{id}/credentials", user(appsH.RegenerateCredential))
	mux.Handle("POST /api/v1/applications/{id}/disconnect", user(appsH.Disconnect))

	// Event ingestion (application key).
	mux.Handle("POST /api/v1/events", h(ingestH.Single))
	mux.Handle("POST /api/v1/events/batch", h(ingestH.Batch))
	mux.Handle("POST /api/v1/webhooks", h(ingestH.Webhook))

	// Application activity.
	mux.Handle("GET /api/v1/activities", user(activityH.List))
	mux.Handle("GET /api/v1/activities/facets", user(activityH.Facets))
	mux.Handle("GET /api/v1/activities/{id}", user(activityH.Get))

	// Integration activity and health.
	mux.Handle("GET /api/v1/integrations", user(integrationsH.List))
	mux.Handle("GET /api/v1/integrations/activities", user(integrationsH.AllActivities))
	mux.Handle("GET /api/v1/integrations/{id}/health", user(integrationsH.Health))
	mux.Handle("GET /api/v1/integrations/{id}/activities", user(integrationsH.Activities))

	// Analytics.
	mux.Handle("GET /api/v1/analytics/overview", user(analyticsH.Overview))
	mux.Handle("GET /api/v1/analytics/activity", user(analyticsH.Activity))
	mux.Handle("GET /api/v1/analytics/applications", user(analyticsH.Applications))

	// Reports.
	mux.Handle("GET /api/v1/reports", user(reportsH.List))
	mux.Handle("GET /api/v1/reports/{id}", user(reportsH.Get))

	// Settings: audit log and demonstration data.
	mux.Handle("GET /api/v1/audit-logs", user(func(w http.ResponseWriter, r *http.Request) error {
		logs, err := audit.List(r.Context(), pool, auth.From(r.Context()).WorkspaceID, httpx.QueryInt(r, "limit", 100, 1, 500))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": logs})
		return nil
	}))
	mux.Handle("GET /api/v1/demo", user(demoH.Status))
	mux.Handle("POST /api/v1/demo", user(demoH.Seed))
	mux.Handle("DELETE /api/v1/demo", user(demoH.Remove))

	// Unknown API routes get a JSON 404, not the SPA.
	mux.Handle("/api/", h(func(w http.ResponseWriter, r *http.Request) error {
		return httpx.NewError(http.StatusNotFound, "not_found", "no such endpoint: "+r.Method+" "+r.URL.Path)
	}))

	if cfg.StaticDir != "" {
		mux.Handle("/", spa(cfg.StaticDir))
	}
	return httpx.Middleware(log, mux)
}

// spa serves the built web UI, falling back to index.html for client routes.
func spa(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean("/" + r.URL.Path)
		if st, err := os.Stat(filepath.Join(dir, clean)); err == nil && !st.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fs.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}
