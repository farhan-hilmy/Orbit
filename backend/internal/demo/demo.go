// Package demo loads and removes demonstration data. Demo applications,
// events, integration events and reports are flagged is_demo so the UI can
// label them and they can be removed without touching real data.
//
// Demo events go through the same Normalize/StoreEvents pipeline as real
// ingestion, so they exercise the universal envelope rather than bypass it.
package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"orbit/internal/audit"
	"orbit/internal/auth"
	"orbit/internal/httpx"
	"orbit/internal/ingest"
	"orbit/internal/integrations"
)

type Handler struct{ pool *pgxpool.Pool }

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

type demoApp struct {
	slug, name, description, color, itype string
	perDay                                int
	gen                                   func(r *rand.Rand, t time.Time, seq int) map[string]any
}

func pick[T any](r *rand.Rand, xs ...T) T { return xs[r.IntN(len(xs))] }

var apps = []demoApp{
	{
		slug: "demo-entropy", name: "Entropy", color: "#7c3aed", itype: "sdk", perDay: 14,
		description: "Resilience testing: chaos experiments and integration test suites.",
		gen: func(r *rand.Rand, t time.Time, seq int) map[string]any {
			exp := fmt.Sprintf("exp-%03d", 100+r.IntN(40))
			svc := pick(r, "checkout-api", "inventory-svc", "payments-gw", "search-api")
			switch r.IntN(10) {
			case 0, 1:
				return map[string]any{"event_type": "experiment.started", "subject": map[string]any{"type": "experiment", "id": exp, "name": "Redis outage on " + svc},
					"summary": "Experiment started against " + svc, "payload": map[string]any{"fault": "redis.down", "duration_sec": 120, "target": svc}}
			case 2:
				return map[string]any{"event_type": "fault.injected", "subject": map[string]any{"type": "experiment", "id": exp},
					"summary": "Injected latency 800ms on mongodb for " + svc, "payload": map[string]any{"fault": "mongodb.latency", "latency_ms": 800}}
			case 3, 4:
				run := fmt.Sprintf("suite-%d", 4000+seq)
				status := pick(r, "passed", "passed", "passed", "failed")
				passed := 40 + r.IntN(20)
				failed := 0
				if status == "failed" {
					failed = 1 + r.IntN(4)
				}
				return map[string]any{"event_type": "test_suite.completed", "category": "testing", "subject": map[string]any{"type": "test_suite", "id": run, "name": svc + " integration suite"},
					"outcome": map[string]any{"status": status, "duration_ms": 30000 + r.IntN(90000)},
					"summary": fmt.Sprintf("%s integration suite %s: %d passed, %d failed", svc, status, passed, failed),
					"payload": map[string]any{"passed": passed, "failed": failed, "skipped": r.IntN(3)},
					"links":   []map[string]any{{"rel": "report", "href": "https://entropy.example.com/reports/" + run, "title": svc + " integration test report", "category": "test-report"}}}
			default:
				status := pick(r, "passed", "passed", "passed", "failed", "inconclusive")
				ev := map[string]any{"event_type": "experiment.completed", "subject": map[string]any{"type": "experiment", "id": exp, "name": "Redis outage on " + svc},
					"outcome":  map[string]any{"status": status, "duration_ms": 60000 + r.IntN(120000)},
					"summary":  fmt.Sprintf("Experiment %s on %s: %s", exp, svc, status),
					"metadata": map[string]any{"environment": pick(r, "staging", "staging", "production")},
					"payload":  map[string]any{"verdict": status, "steady_state_held": status == "passed"}}
				if status != "passed" {
					run := fmt.Sprintf("run-%d", 9000+seq)
					ev["links"] = []map[string]any{{"rel": "report", "href": "https://entropy.example.com/runs/" + run, "title": "Experiment " + exp + " failure analysis", "category": "experiment-report"}}
				}
				return ev
			}
		},
	},
	{
		slug: "demo-synapse", name: "Synapse", color: "#0891b2", itype: "sdk", perDay: 40,
		description: "Message processing and delivery between services.",
		gen: func(r *rand.Rand, t time.Time, seq int) map[string]any {
			msg := fmt.Sprintf("msg-%06d", 100000+seq)
			topic := pick(r, "orders.created", "payments.captured", "users.updated", "inventory.reserved")
			switch r.IntN(12) {
			case 0:
				return map[string]any{"event_type": "message.failed", "subject": map[string]any{"type": "message", "id": msg},
					"outcome": map[string]any{"status": "failed", "reason": "consumer timeout"}, "summary": "Processing failed for " + topic + ": consumer timeout",
					"payload": map[string]any{"topic": topic, "attempt": 1 + r.IntN(3), "consumer": "billing-worker"}}
			case 1:
				return map[string]any{"event_type": "consumer.joined", "subject": map[string]any{"type": "consumer", "id": pick(r, "billing-worker-2", "mailer-1", "indexer-3")},
					"summary": "Consumer joined group " + pick(r, "billing", "notifications", "search"), "payload": map[string]any{"partitions": []int{0, 1, 2}}}
			case 2, 3, 4, 5:
				return map[string]any{"event_type": "message.delivered", "subject": map[string]any{"type": "message", "id": msg},
					"outcome": "delivered", "summary": "Delivered " + topic, "payload": map[string]any{"topic": topic, "latency_ms": 5 + r.IntN(80)}}
			default:
				return map[string]any{"event_type": "message.processed", "subject": map[string]any{"type": "message", "id": msg},
					"outcome": map[string]any{"status": "success"}, "summary": "Processed " + topic,
					"payload": map[string]any{"topic": topic, "processing_ms": 10 + r.IntN(300)}}
			}
		},
	},
	{
		slug: "demo-clockwork", name: "Clockwork", color: "#d97706", itype: "rest", perDay: 22,
		description: "Scheduled jobs, executions and retries.",
		gen: func(r *rand.Rand, t time.Time, seq int) map[string]any {
			job := pick(r, "nightly-billing", "cleanup-sessions", "sync-crm", "rebuild-search-index", "send-digests")
			execID := fmt.Sprintf("exec-%d", 50000+seq)
			switch r.IntN(10) {
			case 0:
				return map[string]any{"event_type": "job.failed", "subject": map[string]any{"type": "job", "id": job},
					"outcome": map[string]any{"status": "failed"}, "summary": job + " failed: upstream returned 503",
					"payload": map[string]any{"execution_id": execID, "error": "HTTP 503 from crm.internal", "attempt": 3}}
			case 1:
				return map[string]any{"event_type": "job.retry_scheduled", "subject": map[string]any{"type": "job", "id": job},
					"outcome": "retrying", "summary": "Retry scheduled for " + job, "payload": map[string]any{"execution_id": execID, "attempt": 1 + r.IntN(2), "backoff_sec": 30}}
			case 2, 3:
				return map[string]any{"event_type": "job.started", "subject": map[string]any{"type": "job", "id": job},
					"summary": job + " started", "payload": map[string]any{"execution_id": execID, "schedule": "0 * * * *"}}
			default:
				return map[string]any{"event_type": "job.completed", "subject": map[string]any{"type": "job", "id": job},
					"outcome": map[string]any{"status": "succeeded", "duration_ms": 2000 + r.IntN(60000)}, "summary": job + " completed",
					"payload": map[string]any{"execution_id": execID, "records": r.IntN(5000)}}
			}
		},
	},
	{
		slug: "demo-github", name: "GitHub", color: "#57606a", itype: "webhook", perDay: 12,
		description: "Repository activity: pull requests, commits and releases.",
		gen: func(r *rand.Rand, t time.Time, seq int) map[string]any {
			repo := pick(r, "acme/checkout", "acme/platform", "acme/mobile-app")
			pr := 1200 + seq%300
			switch r.IntN(8) {
			case 0:
				tag := fmt.Sprintf("v2.%d.%d", 10+seq%5, r.IntN(9))
				return map[string]any{"event_type": "release.published", "subject": map[string]any{"type": "release", "id": repo + "@" + tag},
					"summary": "Released " + tag + " of " + repo, "payload": map[string]any{"repository": repo, "tag": tag},
					"links": []map[string]any{{"rel": "release", "href": "https://github.example.com/" + repo + "/releases/" + tag, "title": tag}}}
			case 1, 2:
				return map[string]any{"event_type": "pull_request.merged", "subject": map[string]any{"type": "pull_request", "id": fmt.Sprintf("%s#%d", repo, pr)},
					"outcome": "merged", "summary": fmt.Sprintf("Merged #%d into main", pr), "payload": map[string]any{"repository": repo, "number": pr, "author": pick(r, "dana", "liu", "sam", "ines")},
					"links": []map[string]any{{"rel": "pull_request", "href": fmt.Sprintf("https://github.example.com/%s/pull/%d", repo, pr), "title": fmt.Sprintf("#%d", pr)}}}
			case 3, 4:
				return map[string]any{"event_type": "pull_request.opened", "subject": map[string]any{"type": "pull_request", "id": fmt.Sprintf("%s#%d", repo, pr)},
					"summary": fmt.Sprintf("Opened #%d: %s", pr, pick(r, "Fix retry backoff", "Add audit export", "Bump pgx", "Refactor checkout flow")),
					"payload": map[string]any{"repository": repo, "number": pr}}
			default:
				sha := fmt.Sprintf("%07x", r.IntN(1<<28))
				return map[string]any{"event_type": "push", "category": "commit", "subject": map[string]any{"type": "commit", "id": sha},
					"summary": fmt.Sprintf("%d commits pushed to %s/main", 1+r.IntN(4), repo), "payload": map[string]any{"repository": repo, "ref": "refs/heads/main", "head": sha}}
			}
		},
	},
	{
		slug: "demo-pipelines", name: "CI/CD Pipelines", color: "#16a34a", itype: "webhook", perDay: 18,
		description: "Builds, pipelines and deployments.",
		gen: func(r *rand.Rand, t time.Time, seq int) map[string]any {
			pipe := fmt.Sprintf("pipeline-%d", 7000+seq)
			svc := pick(r, "checkout-api", "inventory-svc", "web-frontend")
			switch r.IntN(6) {
			case 0, 1, 2:
				status := pick(r, "passed", "passed", "passed", "passed", "failed")
				ev := map[string]any{"event_type": "build.completed", "subject": map[string]any{"type": "pipeline", "id": pipe, "name": svc},
					"outcome": map[string]any{"status": status, "duration_ms": 90000 + r.IntN(400000)}, "summary": "Build of " + svc + " " + status,
					"payload": map[string]any{"service": svc, "commit": fmt.Sprintf("%07x", r.IntN(1<<28))}}
				if status == "failed" {
					ev["links"] = []map[string]any{{"rel": "report", "href": "https://ci.example.com/" + pipe + "/tests", "title": svc + " build test results", "category": "build-report"}}
				}
				return ev
			case 3:
				return map[string]any{"event_type": "pipeline.failed", "subject": map[string]any{"type": "pipeline", "id": pipe, "name": svc},
					"outcome": "failed", "summary": "Pipeline for " + svc + " failed at stage " + pick(r, "lint", "test", "package"),
					"payload": map[string]any{"service": svc}}
			default:
				env := pick(r, "staging", "staging", "production")
				status := pick(r, "succeeded", "succeeded", "succeeded", "failed")
				return map[string]any{"event_type": "deployment.completed", "subject": map[string]any{"type": "deployment", "id": "dep-" + fmt.Sprint(3000+seq), "name": svc + " → " + env},
					"outcome": map[string]any{"status": status}, "summary": fmt.Sprintf("Deployment of %s to %s %s", svc, env, status),
					"metadata": map[string]any{"environment": env}, "payload": map[string]any{"service": svc, "environment": env},
					"links": []map[string]any{{"rel": "report", "href": "https://ci.example.com/deployments/dep-" + fmt.Sprint(3000+seq), "title": "Deployment report: " + svc + " → " + env, "category": "deployment-report"}}}
			}
		},
	},
}

// Status: GET /api/v1/demo
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var apps, events int64
	if err := h.pool.QueryRow(r.Context(), `SELECT (SELECT count(*) FROM applications WHERE workspace_id = $1 AND is_demo),
		(SELECT count(*) FROM events WHERE workspace_id = $1 AND is_demo)`, p.WorkspaceID).Scan(&apps, &events); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"present": apps > 0, "applications": apps, "events": events})
	return nil
}

// Seed: POST /api/v1/demo
func (h *Handler) Seed(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	var n int64
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM applications WHERE workspace_id = $1 AND is_demo)`, p.WorkspaceID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return httpx.Conflict("demonstration data is already loaded")
		}
		var err error
		n, err = seed(r.Context(), tx, p.WorkspaceID)
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email,
			IP: httpx.ClientIP(r), Action: "demo.loaded", TargetType: "workspace", TargetID: p.WorkspaceID, Details: map[string]any{"events": n}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"present": true, "events": n})
	return nil
}

// Remove: DELETE /api/v1/demo
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) error {
	p := auth.From(r.Context())
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM applications WHERE workspace_id = $1 AND is_demo`, p.WorkspaceID)
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), tx, audit.Entry{WorkspaceID: p.WorkspaceID, ActorUserID: p.UserID, ActorEmail: p.Email,
			IP: httpx.ClientIP(r), Action: "demo.removed", TargetType: "workspace", TargetID: p.WorkspaceID,
			Details: map[string]any{"applications": tag.RowsAffected()}})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type incident struct {
	ago      time.Duration
	typ, sev string
	msg      string
	details  map[string]any
}

func seed(ctx context.Context, tx pgx.Tx, workspaceID string) (int64, error) {
	rng := rand.New(rand.NewPCG(42, uint64(time.Now().UnixNano())))
	now := time.Now().UTC()
	const days = 21
	var total int64
	for ai, da := range apps {
		app := ingest.AppRef{WorkspaceID: workspaceID, Slug: da.slug, Name: da.name, IsDemo: true, Status: "active", TotalEvents: 1}
		connected := now.Add(-time.Duration(days+2) * 24 * time.Hour)
		if err := tx.QueryRow(ctx, `INSERT INTO applications (workspace_id, slug, name, description, color, integration_type, is_demo, connected_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, true, $7, $7)
			ON CONFLICT (workspace_id, slug) DO NOTHING RETURNING id`,
			workspaceID, da.slug, da.name, da.description, da.color, da.itype, connected).Scan(&app.ID); err != nil {
			return 0, fmt.Errorf("insert demo app %s: %w", da.slug, err)
		}
		if err := integrations.Record(ctx, tx, integrations.Event{WorkspaceID: workspaceID, ApplicationID: app.ID, IsDemo: true,
			Type: integrations.TypeCredentialIssued, Severity: integrations.SeverityInfo, OccurredAt: &connected,
			Message: "Application registered and ingestion credential issued (demo)"}); err != nil {
			return 0, err
		}

		seq := 0
		for d := days; d >= 0; d-- {
			// Fewer events on weekends, some daily variation.
			day := now.Add(-time.Duration(d) * 24 * time.Hour)
			count := da.perDay/2 + rng.IntN(da.perDay)
			if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
				count /= 3
			}
			for i := 0; i < count; i++ {
				at := day.Add(-time.Duration(rng.IntN(24*3600)) * time.Second)
				if at.After(now) {
					continue
				}
				seq++
				env := da.gen(rng, at, seq)
				env["id"] = fmt.Sprintf("%s-%d", da.slug, seq)
				env["source"] = da.slug
				env["schema_version"] = "1.0"
				env["occurred_at"] = at.Format(time.RFC3339Nano)
				raw, _ := json.Marshal(env)
				n, errs := ingest.Normalize(raw, da.slug, "", now)
				if errs != nil {
					return 0, fmt.Errorf("demo event invalid: %v", errs)
				}
				received := at.Add(time.Duration(200+rng.IntN(3000)) * time.Millisecond)
				if _, err := ingest.StoreEvents(ctx, tx, app, []*ingest.Normalized{n}, received, true); err != nil {
					return 0, err
				}
				total++
			}
		}

		// A few integration-level incidents, so Integration Health has something to show.
		var incidents []incident
		switch ai {
		case 1: // Synapse: an old auth failure after a key rotation
			incidents = append(incidents, incident{5 * 24 * time.Hour, integrations.TypeAuthFailed, integrations.SeverityError, "Authentication failed: key was revoked",
				map[string]any{"key_id": "demo00000000", "ip": "10.0.4.17"}})
		case 2: // Clockwork: recent invalid payloads → degraded
			for i := 0; i < 3; i++ {
				incidents = append(incidents, incident{time.Duration(2+i*3) * time.Hour, integrations.TypeRejected, integrations.SeverityError,
					"Invalid payload: occurred_at: occurred_at must be an RFC 3339 timestamp (e.g. 2026-12-18T10:00:00Z) or unix time",
					map[string]any{"errors": []map[string]string{{"field": "occurred_at", "message": "occurred_at must be an RFC 3339 timestamp"}},
						"payload_preview": `{"event_type":"job.completed","occurred_at":"18/12/2026 09:00"}`}})
			}
		case 3: // GitHub: a duplicate redelivery
			incidents = append(incidents, incident{30 * time.Hour, integrations.TypeDuplicate, integrations.SeverityInfo, "1 duplicate event ignored (already stored)",
				map[string]any{"count": 1, "event_ids": []string{"demo-github-3"}}})
		}
		for _, inc := range incidents {
			at := now.Add(-inc.ago)
			if err := integrations.Record(ctx, tx, integrations.Event{WorkspaceID: workspaceID, ApplicationID: app.ID, IsDemo: true,
				Type: inc.typ, Severity: inc.sev, Message: inc.msg, Details: inc.details, OccurredAt: &at}); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}
