# Synapse

[Synapse](https://farhan-hilmy.github.io/Synapse/) routes events between
applications: it receives them, matches routes, and delivers them to
destinations with retries. It records what happened to every event, but has no
outgoing webhooks for that record.

So this integration is a **poller**, like [Entropy's](entropy.md):
`integrations/synapse` reads Synapse's monitoring API and sends one Orbit event
per Synapse event once its processing has finished.

```
Synapse  ── GET /v1/events ──────►  orbit-synapse  ── POST /api/v1/events/batch ──►  Orbit
(:8081)  ── GET /v1/events/{id} ─►  (polls every 30 s)
```

## What it sends

| Synapse event status | Orbit event | Outcome |
|---|---|---|
| `delivered`: every delivery succeeded | `event.delivered` | `delivered`: success |
| `failed`: at least one delivery is dead | `event.failed` | `failed`: failure |
| `no_route`: no route matched | `event.unrouted` | `no_route`: neutral |
| `pending` | nothing yet: picked up by a later poll | |

For each event:

- **id**: `synapse-event-<Synapse event id>`, so restarts and re-runs are stored
  once.
- **occurred_at**: when Synapse finished processing it. The outcome's
  `duration_ms` is the time from receipt to completion.
- **subject**: the Synapse event type (`app.order.created`). All events of one
  type are grouped as related activity.
- **summary**: for a failure, how many deliveries died and the first error:
  `app.payment.failed: 1 of 2 deliveries failed: HTTP 503 Service Unavailable`.
- **payload**: the event summary, its source connection and every delivery
  (route, destination, status, attempts, last error).
- **links**: the event's timeline in Synapse's dashboard, when `-project` is
  set.

!!! note "Your data stays in Synapse"
    The payload of the Synapse event itself (an order, a run) is **not** copied
    to Orbit. Orbit shows how Synapse handled the event, and links back to it.

## Set up

1. In Synapse, create an API key for the project (with the admin token):

    ```bash
    curl -X POST "$SYNAPSE_URL/v1/admin/projects/<project id>/api-keys" \
      -H "Authorization: Bearer $SYNAPSE_ADMIN_TOKEN" -d '{"name": "orbit"}'
    ```

2. In Orbit, register an application named **Synapse** (identifier `synapse`,
   integration type *SDK*) and copy its key.
3. Run the forwarder:

    ```bash
    cd integrations/synapse
    export SYNAPSE_KEY=syn_…            # the Synapse project key
    export ORBIT_KEY=orb_…              # the Orbit application key

    go run . -synapse http://localhost:8081 -once -lookback 720h   # backfill 30 days, then exit
    go run . -synapse http://localhost:8081 -project <project id>  # keep forwarding
    ```

| Flag | Environment | Default |
|---|---|---|
| `-synapse` | `SYNAPSE_URL` | `http://localhost:8081` |
| `-orbit` | `ORBIT_URL` | `http://localhost:8080` |
| `-project` | `SYNAPSE_PROJECT_ID` | none (no dashboard links) |
| — | `SYNAPSE_KEY`, `ORBIT_KEY` | required |
| `-interval` | — | `30s` |
| `-lookback` | — | `24h`: events received earlier are not read |
| `-once` | — | `false` |

Each poll reads every event received within `-lookback`, so an event that is
still pending is forwarded on a later poll, once it has finished. Keep
`-lookback` longer than your longest delivery retry schedule.

## Synapse and Orbit together

The two complement each other. Synapse moves events and keeps the detailed
timeline of each delivery. Orbit shows, next to every other application's
activity, *that* deliveries are failing. You can then open the timeline in
Synapse to see why.
