# Getting started

This page takes you from nothing to your first event in the feed, in about five
minutes.

## 1. Run Orbit

You need Docker.

```bash
git clone https://github.com/farhan-hilmy/Orbit.git
cd Orbit
docker compose up -d postgres
docker build -t orbit-orbit .
docker compose up -d --no-build orbit
```

Open <http://localhost:8080>. Orbit applies its database migrations when it
starts.

!!! tip "Different ports"
    Copy `.env.example` to `.env` and set `ORBIT_PORT`, `ORBIT_DB_PORT` and
    `ORBIT_PUBLIC_URL` if 8080 or 5432 are taken.

## 2. Create an account

Choose **Create an account**. Each account has its own workspace: you only see
applications and events from your workspace.

Want to look around first? On the empty Overview choose **Explore with
demonstration data**. It adds five sample applications with three weeks of
activity, all labelled **Demo**. You can hide or remove them at any time in
**Settings**.

## 3. Register an application

**Applications → Register application.** Give it a name. Orbit suggests an
identifier (`entropy` for "Entropy"); this becomes the event `source` and
cannot be changed later.

Orbit then shows the application's **ingestion key**, once:

```
orb_ab12cd34ef56_Xy9…
```

Copy it into your application's secrets. Orbit stores only a hash of it, so it
cannot show the key again. If you lose it, regenerate it.

## 4. Send an event

```bash
export ORBIT_KEY=orb_…   # the key from step 3

curl -X POST http://localhost:8080/api/v1/events \
  -H "Authorization: Bearer $ORBIT_KEY" \
  -H "Content-Type: application/json" \
  -d '{
        "id": "evt-001",
        "event_type": "experiment.completed",
        "occurred_at": "2026-12-18T10:00:00Z",
        "subject": {"type": "experiment", "id": "exp-001"},
        "outcome": {"status": "failed"},
        "summary": "Redis outage experiment failed"
      }'
```

Response, `202 Accepted`:

```json
{"status": "accepted", "id": "3f1c2a9e-…", "event_id": "evt-001", "received_at": "2026-12-18T10:00:02Z"}
```

Run the same command again. The response is now `200` with
`"status": "duplicate"`: Orbit stored the event once. Retrying is always safe as
long as you reuse the `id`.

## 5. Find it

- **Activity Feed** shows the event. Click it to see every field, the related
  resource, and the original envelope exactly as you sent it.
- **Integration Health** shows the application as *Healthy*, with the duplicate
  delivery listed in the integration log.
- Send something invalid (for example `{"id": "bad"}`) and watch the integration
  log record the rejection with the reason.

## Next

- [Event envelope](envelope.md): every attribute and how Orbit interprets it.
- [Sending events](sending-events.md): batches, webhooks, errors and retries.
- [Go SDK](sdk-go.md), or the snippets on each application's **Integration
  guide** tab.
