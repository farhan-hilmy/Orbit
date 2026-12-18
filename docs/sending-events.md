# Sending events

There are three ingestion endpoints. All of them take the application's
ingestion key and accept the same [envelope](envelope.md).

| Endpoint | Use it for |
|---|---|
| `POST /api/v1/events` | one event per request |
| `POST /api/v1/events/batch` | up to 100 events per request: backfills, buffered senders |
| `POST /api/v1/webhooks` | senders that can only post their own JSON, such as GitHub or CI webhooks |

## Authentication

Send the key in one of these headers:

```http
Authorization: Bearer orb_ab12cd34ef56_…
X-Orbit-Key: orb_ab12cd34ef56_…
```

Webhooks may also pass it as `?key=orb_…` for senders that cannot set headers.
URLs end up in logs, so prefer a header where you can.

Every body must be JSON with `Content-Type: application/json`.

## One event

```bash
curl -X POST "$ORBIT_URL/api/v1/events" \
  -H "Authorization: Bearer $ORBIT_KEY" \
  -H "Content-Type: application/json" \
  -d '{"id": "job-7781", "event_type": "job.completed", "outcome": "succeeded"}'
```

| Status | Meaning |
|---|---|
| `202` | `{"status": "accepted", "id", "event_id", "received_at"}`: stored |
| `200` | `{"status": "duplicate", …}`: this id was already stored, nothing changed |
| `401` | missing, malformed, wrong or revoked key, or the application is disconnected |
| `413` | body larger than 256 KiB |
| `415` | `Content-Type` is not `application/json` |
| `422` | invalid envelope: `details` lists every field error |
| `429` | rate limit for this key; `details.retry_after_ms` says when to retry |

## Batches

Send `{"events": [ … ]}` or a bare JSON array, with up to 100 events and 4 MiB
in total:

```bash
curl -X POST "$ORBIT_URL/api/v1/events/batch" \
  -H "Authorization: Bearer $ORBIT_KEY" \
  -H "Content-Type: application/json" \
  -d '{"events": [
        {"id": "job-1", "event_type": "job.completed", "outcome": "succeeded"},
        {"id": "job-2", "event_type": "job.failed",    "outcome": "failed"},
        {"id": "job-3"}
      ]}'
```

A batch is not all-or-nothing. Valid events are stored even when others in the
same batch are invalid. The response is `200` with a result per item, in request
order:

```json
{
  "accepted": 2, "duplicates": 0, "rejected": 1,
  "received_at": "2026-12-18T10:00:02Z",
  "results": [
    {"index": 0, "status": "accepted", "id": "…", "event_id": "job-1"},
    {"index": 1, "status": "accepted", "id": "…", "event_id": "job-2"},
    {"index": 2, "status": "rejected", "errors": [{"field": "event_type", "message": "event_type is required, e.g. \"experiment.completed\""}]}
  ]
}
```

Check `rejected`. A `200` response does not mean every event was stored.

## Webhooks

`POST /api/v1/webhooks` accepts **any JSON body**:

- If the body already has an `event_type`, it is treated as an envelope.
- Otherwise Orbit wraps it: the body becomes the `payload`, and the event type
  comes from the `X-Orbit-Event-Type` header or the `?event_type=` query
  parameter (default `webhook.received`).

| Header / parameter | Effect |
|---|---|
| `X-Orbit-Event-Type` or `?event_type=` | event type of a wrapped body |
| `X-Orbit-Event-Id` or `Idempotency-Key` | event id (otherwise a hash of the body) |
| `X-Orbit-Summary` | summary of a wrapped body |
| `?key=` | ingestion key, if the sender cannot set headers |

For example, as a GitHub webhook URL:

```
https://orbit.example.com/api/v1/webhooks?key=orb_…&event_type=github.push
```

Without an id, two identical webhook bodies count as one event.

## Retries

Retry on network errors, `429` and `5xx`, with backoff, and **reuse the same
`id`**. A delivery that did arrive is then reported as a duplicate instead of
being stored twice. Do not retry `401`, `413`, `415` or `422`: the same request
will fail again. Fix the key or the payload.

The [Go SDK](sdk-go.md) does this for you.

## Rate limits

Each key may send 50 requests per second, with bursts of up to 200 (configurable,
see [Deployment](deployment.md#configuration)). Use batches when you send more
than that.

## Errors

Every error response has the same shape:

```json
{
  "error": { "code": "unauthorized", "message": "invalid ingestion key: key was revoked" },
  "request_id": "b1946ac92492d2347c6235b4d2611184"
}
```

The `request_id` is also returned in the `X-Request-Id` header and written to
Orbit's logs.

Rejected deliveries never fail silently. Each one is also recorded in the
application's [integration log](integration-health.md), with the reason.
