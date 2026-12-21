# Clockwork

[Clockwork](https://farhan-hilmy.github.io/Clockwork/) schedules and runs
tasks: HTTP calls and shell commands on cron schedules, with retries. It sends
a **signed webhook** for every run event.

So this integration is **pushed, not polled**. `integrations/clockwork` is a
small relay that Clockwork sends its webhooks to. It checks each signature,
turns the run into an Orbit event and forwards it before answering.

```
Clockwork  ── signed webhook ──►  orbit-clockwork  ── POST /api/v1/events ──►  Orbit
(:8082)                            (:9100/clockwork)
```

## Why a relay, and not Orbit's webhook endpoint?

Orbit's [`/webhooks`](../sending-events.md#webhooks) endpoint would accept
Clockwork's body as it is. The relay adds three things:

- **It verifies Clockwork's signature.** Only Clockwork can create events for it.
- **It maps the run**: task as subject, run status as outcome, error in the
  summary, so the feed and analytics show Clockwork's runs properly.
- **It keeps Clockwork's event id**, so a redelivered webhook is a duplicate
  in Orbit.

## What it sends

The Clockwork event type is kept as the Orbit event type:

| Clockwork event | Outcome in Orbit |
|---|---|
| `execution.started` | none: the run has only begun |
| `execution.succeeded` | `succeeded`: success |
| `execution.failed` | `failed`: failure (no attempt follows) |
| `execution.retrying` | `retrying`: neutral (another attempt is queued) |
| `execution.interrupted` | `interrupted`: neutral |
| `execution.skipped` | `skipped`: neutral |
| `webhook.test` | none. Use **Send test** in Clockwork to check the whole path to Orbit. |

For each run event:

- **id**: `clockwork-<Clockwork event id>`.
- **occurred_at**: when Clockwork emitted the event.
- **subject**: the task (`{"type": "task", "id": "tsk_…", "name": "nightly-backup"}`).
  All runs of a task are grouped as related activity.
- **summary**: `Task "nightly-backup" failed (attempt 2): dial tcp …: connection refused`.
- **payload**: the execution as Clockwork sent it: trigger, attempt, timings,
  output and error.
- **metadata**: execution id, attempt, trigger, Clockwork application, delivery id.
- **links**: the task's runs in Clockwork's UI, when `-clockwork` is set.

## Delivery guarantees

The relay keeps no state of its own:

| Orbit's answer | Relay answers Clockwork | Effect |
|---|---|---|
| accepted or duplicate | `200` | done |
| unreachable, `429` or `5xx` | `502` | Clockwork retries for about a day (10 attempts) |
| `4xx`, e.g. invalid event | `200`, and logs the error | no retry: it would fail again. Orbit records the rejection in its [integration log](../integration-health.md). |
| signature invalid or older than 5 minutes | `401` | nothing is forwarded |

If the relay or Orbit is down, nothing is lost while Clockwork is still
retrying. A late delivery keeps its original `occurred_at`.

## Set up

1. In Orbit, register an application named **Clockwork** (identifier
   `clockwork`, integration type *Webhook*) and copy its key.
2. In Clockwork, register the relay as a webhook endpoint, under
   **Integrations**, or:

    ```bash
    curl -X POST "$CLOCKWORK_URL/api/v1/webhooks" \
      -H "Authorization: Bearer $CLOCKWORK_TOKEN" -H "Content-Type: application/json" \
      -d '{"url": "https://relay.example.com/clockwork", "description": "Orbit"}'
    ```

    Copy the `secret` (`whsec_…`) from the response. It is shown once. An empty
    `events` list sends every event.

3. Run the relay where Clockwork can reach it:

    ```bash
    cd integrations/clockwork
    export CLOCKWORK_WEBHOOK_SECRET=whsec_…
    export ORBIT_KEY=orb_…

    go run . -clockwork http://localhost:8082     # listens on :9100, path /clockwork
    ```

| Flag | Environment | Default |
|---|---|---|
| `-addr` | `ADDR` | `:9100` |
| `-orbit` | `ORBIT_URL` | `http://localhost:8080` |
| `-clockwork` | `CLOCKWORK_URL` | none (no links to runs) |
| — | `CLOCKWORK_WEBHOOK_SECRET`, `ORBIT_KEY` | required |
| `-tolerance` | — | `5m`: maximum signature age |

!!! note "Local addresses"
    Clockwork can refuse webhook endpoints on private addresses (such as
    `localhost`): see its Security guide. Setting
    `CLOCKWORK_APP_HTTP_ALLOW_PRIVATE=true` on the Clockwork server allows them.
    When Clockwork runs in Docker and the relay on the host, use
    `http://host.docker.internal:9100/clockwork`.
