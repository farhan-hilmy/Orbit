# Event envelope

Every application sends events in the same format. Only `event_type` is
required. Everything else is optional, and attributes Orbit does not know are
kept.

```json
{
  "id": "evt-001",
  "source": "entropy",
  "event_type": "experiment.completed",
  "category": "experiment",
  "schema_version": "1.0",
  "occurred_at": "2026-12-18T10:00:00Z",
  "subject": { "type": "experiment", "id": "exp-001", "name": "Redis outage" },
  "outcome": { "status": "failed", "duration_ms": 93000 },
  "summary": "Redis outage experiment failed",
  "metadata": { "environment": "staging" },
  "payload": { "anything": "the application wants to keep" },
  "links": [
    { "rel": "report", "href": "https://entropy.example.com/runs/42", "title": "Run report" }
  ]
}
```

## Attributes

| Attribute | Type | Rule |
|---|---|---|
| `event_type` | string | **Required.** Dot-separated segments of letters, digits, `_` and `-`, at most 128 characters: `experiment.completed`, `job.failed`, `pull_request.merged`. |
| `id` | string | Your id for the event, 1–200 characters. Used to deduplicate: unique per application. See [Idempotency](#idempotency). |
| `source` | string | Optional. If present, it must equal the identifier of the application that owns the key. |
| `category` | string | 1–64 lowercase letters, digits, `_`, `-`. Default: the first segment of `event_type`. |
| `schema_version` | string | Your envelope version, free text up to 20 characters. Default `1.0`. |
| `occurred_at` | string or number | When it happened. RFC 3339 (`2026-12-18T10:00:00Z`), or unix time in seconds or milliseconds. Default: the time Orbit received it. Rejected if more than 24 hours in the future or before 2000. |
| `subject` | object | The related resource: `type`, `id`, `name`, each up to 200 characters. |
| `outcome` | object or string | `{"status": "failed"}` or just `"failed"`. Status up to 64 characters. See [Outcome](concepts.md#outcome). |
| `summary` | string | One line shown in the feed, up to 1000 characters. `description` is accepted as an alias. |
| `metadata` | object | Context for the event: environment, version, tags… Every field can be a feed filter (see [Metadata](#metadata)). |
| `payload` | any JSON | The application's own data, stored as-is. |
| `links` | array | Up to 20 `{rel, href, title, category, description}`. `href` must be an absolute `http(s)` URL (`url` is accepted as an alias). `rel: "report"` adds the link to the [Report Center](concepts.md#report). |
| *anything else* | any | Kept. |

Strings may also be sent as numbers (`"id": 42` is stored as `"42"`). A
`null` value is treated as absent.

## What Orbit stores

- The **original envelope**, byte for byte, in a JSON column. The event's detail
  view shows it as *Original envelope*: key order, unknown attributes and
  formatting are all kept.
- The **normalised attributes** listed above, used for filtering, search,
  analytics and the feed.
- `received_at`, set by Orbit. Applications cannot set it.

Orbit never rewrites the payload or maps it to its own model. Two applications
can use completely different payloads and still show up side by side in the
feed.

## Metadata

`metadata` is free-form, and any field in it can filter the feed:
`GET /api/v1/activities?meta.environment=staging` returns events whose
`metadata.environment` is `staging`, or a list that contains `staging`.

One field has a meaning in the UI: **`targets`**, a list of the systems an event
is about. Use it when the event's application acts *on* other systems, such as a
test tool, a deploy tool or a monitor.

```json
"metadata": { "targets": ["clockwork"] }
```

The event's detail view lists the targets. Each one links to everything that
targets it (`meta.targets=clockwork`), and to that application's own activity
when a connected application has the same identifier. Name targets after
application identifiers to get the second link. The
[Entropy](integrations/entropy.md) integration sets `targets` to the services an
experiment breaks.

## Idempotency

Events are stored once per `(application, id)`. Sending the same id again
returns `200` with `"status": "duplicate"` and changes nothing. The first
version wins.

If the envelope has no `id`, Orbit uses, in order:

1. the `Idempotency-Key` request header (single events) or `X-Orbit-Event-Id` /
   `Idempotency-Key` (webhooks);
2. a hash of the body (`sha256:…`). Identical bodies are therefore the same
   event.

!!! tip
    Always set `id` from something stable on your side, such as a job run id or
    a database row id. Then retries, restarts and backfills are all safe.

## Versioning

`schema_version` describes *your* envelope, not Orbit's API. Change it when you
change the shape of your `payload` or `metadata`. Orbit stores it with each event
and shows it in the detail view, so you can tell old events from new ones.

The Orbit API itself is versioned in the path (`/api/v1`). New optional
attributes may be added to v1. Nothing that is accepted today will be refused
by v1 later.

## Validation errors

An invalid envelope is refused with `422` and every problem found, not only the
first:

```json
{
  "error": {
    "code": "validation_failed",
    "message": "request validation failed",
    "details": [
      { "field": "event_type", "message": "event_type is required, e.g. \"experiment.completed\"" },
      { "field": "links[0].href", "message": "href must be an absolute http(s) URL" }
    ]
  },
  "request_id": "…"
}
```

The rejection is also recorded in the application's
[integration log](integration-health.md), with a preview of the payload.
