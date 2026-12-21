# Orbit

**A new way of connectivity.** Orbit is a universal application activity platform: connect independent applications, collect their activity through one standard event envelope, and see what is happening across all of them in one place.

Orbit **observes**: it collects, organises and presents activity. It never triggers, controls or modifies anything in the applications it integrates with.

📖 **Documentation: <https://farhan-hilmy.github.io/Orbit/>**: [getting started](https://farhan-hilmy.github.io/Orbit/getting-started/), [event envelope](https://farhan-hilmy.github.io/Orbit/envelope/), [sending events](https://farhan-hilmy.github.io/Orbit/sending-events/), [REST API](https://farhan-hilmy.github.io/Orbit/api/) ([`openapi.yaml`](docs/openapi.yaml)).

| Module | What it does |
|---|---|
| **Overview** | Registered apps, integration health, event volume, success/failure where reported, trend, recent activity |
| **Activity Feed** | One chronological feed across every app: filters, keyword search, live updates, the original envelope of each event |
| **Applications** | Register, edit, disconnect, delete; one-time key reveal; key rotation; integration snippets |
| **Integration Health** | Whether each app's events reach Orbit, and why deliveries were refused |
| **Analytics** | Events over time, by app, by category, outcomes, ingestion trend |
| **Reports** | Reports that apps published elsewhere, linked from the event that produced them |
| **Settings** | Theme, demonstration data, API reference, audit log |

## Quick start

```bash
docker compose up -d postgres
docker build -t orbit-orbit . && docker compose up -d --no-build orbit
# → http://localhost:8080: create an account, then "Explore with demonstration data"
#   or register an application and send it an event:

curl -X POST http://localhost:8080/api/v1/events \
  -H "Authorization: Bearer $ORBIT_KEY" -H "Content-Type: application/json" \
  -d '{"id":"evt-001","event_type":"experiment.completed",
       "subject":{"type":"experiment","id":"exp-001"},
       "outcome":{"status":"failed"},"summary":"Redis outage experiment failed"}'
# → 202 {"status":"accepted", ...}; send it again → 200 {"status":"duplicate", ...}
```

Ports and the public URL come from `.env` (see `.env.example`).

## Repository

```
backend/               Go API (net/http, pgx, slog) + PostgreSQL migrations
web/                   React + TypeScript UI (Vite)
sdk/go/                Go SDK
integrations/          example integrations: Entropy and Synapse (pollers), Clockwork (webhook relay)
docs/                  documentation site (MkDocs) and openapi.yaml
```

## Development

Requirements: Go 1.26+, Node 22+, Docker.

```bash
docker compose up -d postgres
cd backend && go run ./cmd/orbit          # API on :8080
cd web && npm install && npm run dev      # UI on :5173

cd backend && go test ./...               # unit tests, OpenAPI ↔ routes check
bash scripts/smoke-test.sh                # end-to-end against a running instance
```

See [Contributing](https://farhan-hilmy.github.io/Orbit/contributing/) for the layout and the rules that keep Orbit's core application-agnostic.
