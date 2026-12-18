# Deployment & configuration

Orbit is one Go binary and one PostgreSQL database. The Docker image contains
the binary and the built UI. It runs as a non-root user and serves both on one
port.

## Docker Compose

```bash
cp .env.example .env          # ports, public URL
docker compose up -d postgres
docker build -t orbit-orbit .
docker compose up -d --no-build orbit
```

`docker compose up -d --build` does the same, where Compose's builder is allowed
to read the Dockerfile.

Migrations run when Orbit starts, guarded by a database lock, so several
instances can start at once. Orbit shuts down gracefully on `SIGTERM`, finishing
requests in flight.

Health check: `GET /healthz` returns `200 {"status": "ok"}` once the database
is reachable.

## Behind HTTPS

In production, put Orbit behind a reverse proxy that terminates TLS, and set:

```bash
ORBIT_PUBLIC_URL=https://orbit.example.com
ORBIT_COOKIE_SECURE=true
ORBIT_TRUST_PROXY=true        # only if the proxy sets X-Forwarded-For
ORBIT_ALLOW_SIGNUP=false      # after creating your account
```

## Configuration

All settings are environment variables.

| Variable | Default | |
|---|---|---|
| `ORBIT_DATABASE_URL` | `postgres://orbit:orbit@localhost:5432/orbit?sslmode=disable` | PostgreSQL 14 or later (Compose runs 17) |
| `ORBIT_HTTP_ADDR` | `:8080` | listen address |
| `ORBIT_PUBLIC_URL` | `http://localhost:8080` | shown in integration snippets |
| `ORBIT_STATIC_DIR` | empty (API only) | built UI to serve; `/app/web` in the image |
| `ORBIT_COOKIE_SECURE` | `false` | set `true` behind HTTPS |
| `ORBIT_ALLOW_SIGNUP` | `true` | allow new accounts |
| `ORBIT_TRUST_PROXY` | `false` | use `X-Forwarded-For` for client IPs (rate limits, audit log) |
| `ORBIT_SESSION_TTL` | `168h` | how long a sign-in lasts |
| `ORBIT_MAX_EVENT_BYTES` | `262144` | largest single event or webhook body (256 KiB) |
| `ORBIT_MAX_BATCH_BYTES` | `4194304` | largest batch body (4 MiB) |
| `ORBIT_MAX_BATCH_SIZE` | `100` | most events in one batch |
| `ORBIT_INGEST_RATE_PER_SEC` | `50` | requests per second per key |
| `ORBIT_INGEST_BURST` | `200` | burst per key |
| `ORBIT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

Compose also reads `ORBIT_PORT` (default `8080`) and `ORBIT_DB_PORT` (default
`5432`) for the published ports.

## Security

- **Ingestion keys** are `orb_<key id>_<256-bit secret>`. Only a SHA-256 hash is
  stored. A key is shown once, and regenerating it revokes the old one
  immediately.
- **Passwords** are hashed with bcrypt (cost 12). **Sessions** are random
  256-bit tokens, stored hashed, in an HttpOnly, SameSite=Strict cookie.
- **Workspace isolation:** every query is scoped to the caller's workspace.
- **Validation:** every field is validated; bodies must be JSON and are
  size-limited; link URLs must be `http(s)`.
- **Rate limits:** per key on ingestion, and per IP on sign-in and sign-up.
- **Audit log:** registering, editing, disconnecting and deleting applications,
  rotating keys, and loading or removing demo data are recorded, in the same
  transaction as the change. Shown in **Settings → Audit log**.
- **Headers:** a Content Security Policy for the UI, `X-Content-Type-Options`,
  `Referrer-Policy` and frame protection on every response.
- **Logs:** structured JSON with a request id. Keys and passwords are never
  logged.

## Backups

All state is in PostgreSQL. Back it up the way you back up any database
(`pg_dump`, volume snapshots). There is nothing to back up on the Orbit
container.

## Current limits

- One workspace per account; no invitations or roles yet.
- Rate limits are kept in memory, so each instance counts separately.
- Webhook bodies without an id are deduplicated by content.
- Feed search matches whole words and word prefixes (PostgreSQL full-text
  search), not arbitrary substrings.
