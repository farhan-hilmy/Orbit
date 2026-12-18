# Orbit

**A new way of connectivity.** Orbit is a universal application activity platform: connect independent applications, collect their activities through one standard event envelope, and see what is happening across all of them in one place.

Orbit **observes** — it collects, organises and presents activity. It never triggers, controls or modifies anything in the applications it integrates with.

| Module | What it does |
|---|---|
| **Overview** | Registered apps, integration health, event volume, success/failure where reported, trend, most active apps, recent activity |
| **Activity Feed** | One chronological feed across every app: filter by app / category / event type / outcome / date, keyword search, live updates, detail drawer with the original envelope |
| **Applications** | Register, edit, disconnect, reconnect, delete; one-time key reveal; key regeneration; integration snippets |
| **Integration Health** | Connection status, last successful event, rejected deliveries, auth failures, invalid payloads, ingestion trend, integration log |
| **Analytics** | Events over time, by app, by category, outcomes, failure trend, ingestion trend, per-app table |
| **Reports** | Reports that apps published elsewhere, registered by a `rel: "report"` link on any event |
| **Settings** | Theme, demonstration data, API reference, audit log |

## Quick start

```bash
docker compose up -d postgres
docker build -t orbit-orbit . && docker compose up -d --no-build orbit
# → http://localhost:8080 — create an account, then "Explore with demonstration data"
#   or register an application and send it an event.
```

`docker compose up --build` also works where Compose's builder is allowed to read the Dockerfile.

Ports and the public URL shown in integration snippets come from `.env` (see `.env.example`).

### Send your first event

Register an application in the UI and copy its key (shown once). Then:

```bash
curl -X POST http://localhost:8080/api/v1/events \
  -H "Authorization: Bearer $ORBIT_KEY" -H "Content-Type: application/json" \
  -d '{"id":"evt-001","event_type":"experiment.completed",
       "occurred_at":"2026-12-18T10:00:00Z",
       "subject":{"type":"experiment","id":"exp-001"},
       "outcome":{"status":"failed"},"summary":"Redis outage experiment failed"}'
# → 202 {"status":"accepted", ...}; send it again → 200 {"status":"duplicate", ...}
```

The event appears in the Activity Feed; open it to see the normalised fields and the original envelope.

## Development

Requirements: Go 1.26+, Node 22+, Docker (for PostgreSQL).

```bash
docker compose up -d postgres
cd backend && go run ./cmd/orbit          # API on :8080, migrations run on start
cd web && npm install && npm run dev      # UI on :5173, proxies /api to :8080
```

Tests:

```bash
cd backend && go test ./...               # envelope validation & normalisation
bash scripts/smoke-test.sh                # end-to-end against a running instance (ORBIT_URL=…)
cd web && npm run typecheck
```

## Architecture

```
web/  React + TypeScript (Vite) ── /api/v1 ──▶ backend/  Go (net/http, pgx, slog) ──▶ PostgreSQL
                                                   ▲
              applications ── POST /events ────────┘   (application keys)
```

One Go service, one database. No message broker, no microservices. In production the Go binary also serves the built UI (`ORBIT_STATIC_DIR`), so the image is a single container.

```
backend/internal/
  ingest/        universal envelope: validation, normalisation, idempotent storage, webhooks
  apps/          application registry and credentials
  activity/      unified feed, search, filters, detail
  integrations/  integration activity (delivery & connection) and health
  analytics/     aggregates over application and integration activity
  reports/       Report Center (external references)
  auth/          accounts, sessions, API keys
  audit/         audit log of management actions
  demo/          demonstration data (flagged is_demo)
  db/migrations/ schema
sdk/go/          dependency-free Go SDK
integrations/entropy/  Entropy → Orbit forwarder (first real integration)
```

### Two kinds of activity

- **Application activity** (`events` table): something happened inside an integrated app — `experiment.completed`, `job.failed`, `pull_request.merged`.
- **Integration activity** (`integration_events` table): something happened to the connection or delivery between the app and Orbit — invalid payload, authentication failure, rate limit, duplicate, key rotation, disconnect.

They are stored, shown and counted separately. An app reporting a *failed job* is application activity; Orbit *rejecting* a malformed event is integration activity.

## The universal event envelope

```json
{
  "id": "evt-001",
  "source": "entropy",
  "event_type": "experiment.completed",
  "schema_version": "1.0",
  "occurred_at": "2026-12-18T10:00:00Z",
  "subject": { "type": "experiment", "id": "exp-001" },
  "outcome": { "status": "failed" },
  "summary": "Redis outage experiment failed",
  "metadata": {},
  "payload": {},
  "links": [{ "rel": "report", "href": "https://…", "title": "Run report" }]
}
```

| Attribute | Rule |
|---|---|
| `event_type` | **Required.** Dot-separated segments of letters, digits, `_`, `-`. First segment is the default category. |
| `id` | Deduplication key, unique per application. If missing: `Idempotency-Key` header, else a hash of the body. |
| `source` | Optional; must equal the application identifier of the key. |
| `occurred_at` | RFC 3339 or unix seconds/ms. Default: received time. Rejected if > 24 h in the future. `received_at` is always set by Orbit. |
| `schema_version` | Free text, default `1.0`. |
| `subject` | Related resource `{type, id, name}`. |
| `outcome` | Optional. `status` is kept verbatim and classified as success / failure / neutral (`passed`, `succeeded`, `delivered`… → success; `failed`, `error`, `timeout`… → failure; anything else → neutral). Events without an outcome are never forced into one. |
| `summary` (or `description`) | Up to 1000 characters. |
| `metadata`, `payload` | Any JSON, stored as-is. |
| `links` | Up to 20 `{rel, href, title, category, description}`; `href` must be http(s). `rel: "report"` registers a Report Center entry. |
| anything else | Kept: the whole envelope is stored byte for byte (`json` column) and shown as "Original envelope". |

## API

All management endpoints use the signed-in session (HttpOnly, SameSite=Strict cookie). Ingestion endpoints use an application key: `Authorization: Bearer orb_…` or `X-Orbit-Key`.

| | |
|---|---|
| `POST /api/v1/events` | One envelope. `202` accepted, `200` duplicate, `401`, `413`, `422` (field errors), `429`. |
| `POST /api/v1/events/batch` | `{"events": [...]}` or an array, up to 100. Per-item `accepted` / `duplicate` / `rejected`. |
| `POST /api/v1/webhooks` | Any JSON. Envelopes are stored as such; other bodies are wrapped (`X-Orbit-Event-Type`, `X-Orbit-Event-Id`). Key may be `?key=` for senders that can't set headers. |
| `GET/POST /api/v1/applications`, `GET/PATCH/DELETE /api/v1/applications/{id}` | Registry |
| `POST /api/v1/applications/{id}/credentials` | Regenerate key (revokes old ones; reconnects a disconnected app) |
| `POST /api/v1/applications/{id}/disconnect` | Revoke keys, keep history |
| `GET /api/v1/activities[/{id}]`, `/activities/facets` | Feed: `application`, `category`, `event_type`, `outcome` (`success,failure,neutral,none`), `from`, `to`, `q`, `subject_id`, `demo`, `cursor`, `limit` |
| `GET /api/v1/integrations`, `/{id}/health`, `/{id}/activities`, `/integrations/activities` | Health and integration log |
| `GET /api/v1/analytics/overview`, `/activity`, `/applications` | `range=24h\|7d\|30d\|90d`, `application`, `demo` |
| `GET /api/v1/reports[/{id}]` | Report Center |
| `GET /api/v1/audit-logs`, `GET/POST/DELETE /api/v1/demo` | Settings |

Errors are always `{"error": {"code", "message", "details"}, "request_id"}`.

### Integration health status

| Status | Rule |
|---|---|
| Disconnected | keys revoked by a user |
| Failing | failed deliveries and no accepted event in the last hour |
| Awaiting events | connected, nothing received yet |
| Degraded | some failed deliveries in the last 24 h |
| Idle | no accepted event for 7 days |
| Healthy | otherwise |

## Security & reliability

- API keys: `orb_<id>_<256-bit secret>`; only a SHA-256 hash is stored; shown once; rotation revokes old keys immediately.
- Passwords: bcrypt (cost 12). Sessions: random 256-bit tokens, stored hashed, HttpOnly + SameSite=Strict cookie (`ORBIT_COOKIE_SECURE=true` behind HTTPS).
- Every query is scoped to the caller's workspace.
- Input validation on every field; JSON-only bodies; size limits (256 KiB event, 4 MiB batch); link URLs restricted to http(s).
- Rate limits: per key (default 50 req/s, burst 200) and per IP on sign-in/sign-up.
- Idempotent ingestion (`UNIQUE (application_id, event_id)`), transactions around every multi-row change, audit log in the same transaction as the change it records.
- Malformed, oversized, duplicated, unauthenticated or rate-limited deliveries never fail silently: they are answered with a precise error and recorded as integration activity (throttled so a misbehaving client cannot flood the log).
- Security headers, CSP for the UI, structured JSON logs with request ids.

## Integrations

**Go SDK** (`sdk/go/orbit`): `orbit.New(url, key).Send(ctx, orbit.Event{...})` / `SendBatch`, with retries on network errors, 429 and 5xx.

**Entropy** (`integrations/entropy`): forwards Entropy experiment runs from its local API to Orbit — `experiment.started` and `experiment.completed` (verdict as outcome, the run as payload, the run page as a report link). Event ids come from run ids, so it can be re-run safely.

```bash
cd integrations/entropy
ORBIT_URL=http://localhost:8080 ORBIT_KEY=orb_… go run . -entropy http://127.0.0.1:7400          # keep in sync
ORBIT_URL=http://localhost:8080 ORBIT_KEY=orb_… go run . -once                                   # backfill and exit
```

Synapse, Clockwork, GitHub and CI/CD platforms are represented in the demonstration data with the same envelope; none of them has code in Orbit's core.

## Demonstration data

Settings → *Load demonstration data* (or the button on an empty Overview) creates five sample applications with three weeks of activity. Everything is flagged `is_demo`, labelled **Demo** in the UI, can be hidden from every view (*Real data only*), and is removed in one click without touching real data.

## Configuration

| Variable | Default |
|---|---|
| `ORBIT_DATABASE_URL` | `postgres://orbit:orbit@localhost:5432/orbit?sslmode=disable` |
| `ORBIT_HTTP_ADDR` | `:8080` |
| `ORBIT_PUBLIC_URL` | `http://localhost:8080` (shown in snippets) |
| `ORBIT_STATIC_DIR` | empty (API only); `/app/web` in the image |
| `ORBIT_COOKIE_SECURE` | `false` |
| `ORBIT_ALLOW_SIGNUP` | `true` |
| `ORBIT_TRUST_PROXY` | `false` (honour `X-Forwarded-For` only behind a trusted proxy) |
| `ORBIT_SESSION_TTL` | `168h` |
| `ORBIT_MAX_EVENT_BYTES` / `ORBIT_MAX_BATCH_BYTES` / `ORBIT_MAX_BATCH_SIZE` | `262144` / `4194304` / `100` |
| `ORBIT_INGEST_RATE_PER_SEC` / `ORBIT_INGEST_BURST` | `50` / `200` |
| `ORBIT_LOG_LEVEL` | `info` |

## Current limits (MVP)

- One workspace per account; no invitations or roles yet.
- Rate limits are in memory, so they are per instance.
- Webhook bodies without an id are deduplicated by content: two identical bodies count as one event.
- Feed search matches whole words and prefixes (PostgreSQL full-text), not arbitrary substrings.
