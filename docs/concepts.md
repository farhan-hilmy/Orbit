# Concepts

## Workspace

Everything belongs to a workspace: applications, events, reports, the audit
log. You see only your own workspace's data. Each account currently has one
workspace.

## Application

An independent system that sends activity to Orbit: a test platform, a job
scheduler, a code host, a CI/CD pipeline, your own service.

Each application has:

| | |
|---|---|
| **Identifier** (slug) | e.g. `entropy`. Fixed once registered. It is the `source` of the application's events. |
| **Integration type** | REST API, Webhook or SDK. Describes how it sends events; every type uses the same endpoints and envelope. |
| **Ingestion key** | `orb_<key id>_<secret>`. Shown once, stored as a hash. Regenerating revokes the old key immediately. |
| **Connection status** | *Connected*, or *Disconnected*: keys revoked and new events refused, history kept. |

## Event

One thing that happened, sent as an [envelope](envelope.md). Orbit reads the
common attributes (type, time, subject, outcome…) to make events searchable
and comparable across applications. It keeps everything else, and the original
envelope itself, untouched.

Two timestamps are kept apart:

- `occurred_at`: when it happened, according to the application.
- `received_at`: when Orbit received it.

Events that arrive late are stored at the time they occurred. The feed is
ordered by `occurred_at`, and the detail view shows the delay between the two.

## Two kinds of activity

This distinction runs through the whole product.

| | Application activity | Integration activity |
|---|---|---|
| **What** | Something happened *inside* an application | Something happened to the *connection or delivery* between an application and Orbit |
| **Examples** | `experiment.completed`, `job.failed`, `pull_request.merged` | invalid payload, authentication failure, rate limit, duplicate ignored, key rotated, disconnected |
| **Produced by** | the application | Orbit |
| **Shown in** | Activity Feed, Analytics, Reports | Integration Health, integration log |

An application reporting a *failed job* is application activity: the
integration works fine. Orbit refusing a malformed event is integration
activity: the job may have gone well, but Orbit never learnt about it.

## Outcome

Applications *may* report an outcome (`"outcome": {"status": "failed"}`). Orbit
keeps the status as sent and classifies it:

- **success:** `success`, `succeeded`, `passed`, `ok`, `completed`, `done`,
  `delivered`, `processed`, `resolved`, `merged`, `deployed`, `published`…
- **failure:** `failed`, `failure`, `error`, `timeout`, `crashed`, `rejected`,
  `undeliverable`, `dead_lettered`…
- **neutral:** anything else (`inconclusive`, `retrying`, `skipped`…).

Events without an outcome stay without one. Orbit never forces an event into
success or failure. Success rates are computed only over events that reported
an outcome, and the UI says how many did.

## Category

A coarse grouping for filtering and analytics. By default it is the first
segment of the event type (`experiment.completed` → `experiment`). An
application can set it explicitly.

## Related resource

The `subject` of an event (`{"type": "experiment", "id": "exp-001"}`). The
detail view lists other activity about the same resource, and the feed can be
filtered by it.

## Report

A document an application published somewhere else: a test report, a
deployment summary. Attach it to any event as a link with `"rel": "report"`.
Orbit lists it in the Report Center with its source application and the event
that produced it. Orbit stores the reference, never the file.

## Demonstration data

Sample applications and activity for trying Orbit out. Everything is flagged
`is_demo`, labelled **Demo**, can be hidden from every view (**Settings →
Real data only**), and is removed in one click without touching real data.
Demo events go through the same validation as real ones.
