# Contributing

## Run it locally

Requirements: Go 1.26+, Node 22+, Docker (for PostgreSQL).

```bash
docker compose up -d postgres
cd backend && go run ./cmd/orbit       # API on :8080, runs migrations
cd web && npm install && npm run dev   # UI on :5173, proxies /api to :8080
```

## Tests

```bash
cd backend && go test ./...            # envelope rules; OpenAPI spec matches the routes
cd integrations/synapse && go test ./...    # likewise integrations/clockwork
bash scripts/smoke-test.sh             # end-to-end against a running instance (ORBIT_URL=…)
cd web && npm run typecheck
```

## Layout

```
backend/
  cmd/orbit/            entry point
  internal/
    ingest/             envelope validation, normalisation, idempotent storage, webhooks
    apps/               application registry and credentials
    activity/           feed, search, filters, detail
    integrations/       integration activity and health
    analytics/          aggregates
    reports/            Report Center
    auth/ audit/        accounts, sessions, keys; audit log
    demo/               demonstration data
    server/             routes
    db/migrations/      schema
web/                    React + TypeScript UI (Vite)
sdk/go/                 Go SDK
integrations/           example integrations: entropy and synapse (pollers), clockwork (webhook relay)
docs/                   this site, and openapi.yaml
```

One Go service, one database. There is no message broker and there are no
microservices: PostgreSQL handles idempotency (a unique constraint), search
(full-text) and time series (`date_bin`).

## Rules that keep Orbit universal

- **No application-specific code in the core.** A new integration is an envelope
  producer outside `backend/`, like `integrations/entropy`.
- **Keep the original.** Normalise only the common attributes; never rewrite
  `payload` or drop unknown attributes.
- **Application activity and integration activity stay separate:** separate
  tables, views and counts.
- **Never fail silently.** Every refused delivery gets a precise error response
  and an integration log entry.
- **Orbit observes.** It never calls back into, controls or changes a connected
  application.

## Changing the API

1. Change the handler and its route in `backend/internal/server/server.go`.
2. Update `docs/openapi.yaml`. `go test ./internal/server` fails if a route
   and the spec disagree.
3. Lint the spec: `npx @redocly/cli lint docs/openapi.yaml`.

## Docs

The site is built with MkDocs Material and published to GitHub Pages on every
push to `main` that changes `docs/` or `mkdocs.yml`.

```bash
pip install -r docs/requirements.txt
mkdocs serve                            # http://127.0.0.1:8000
mkdocs build --strict                   # what CI runs: broken links fail
```
