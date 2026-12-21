# Orbit

**A new way of connectivity.** Orbit collects activity from independent
applications and shows it in one place. Instead of opening each application to
find out what happened, you read one feed.

```
Entropy ─┐
Synapse ─┤  POST /api/v1/events   ┌────────┐
GitHub  ─┼──────────────────────► │ Orbit  │ ──► feed · health · analytics · reports
CI/CD   ─┤  (one envelope, one key │        │
your app ┘   per application)      └────────┘
```

Each application sends events in one standard format, the
[event envelope](envelope.md), authenticated with its own key. Orbit validates
each event, stores it once even if it is delivered twice, and keeps the original
exactly as it was sent.

## What you get

- **Activity Feed:** every application's activity in one chronological feed,
  with filters, keyword search, live updates and the original payload of each
  event.
- **Applications:** register applications, issue and rotate their keys,
  disconnect them, and copy integration snippets.
- **Integration Health:** whether each application can deliver events, and
  why a delivery was refused: wrong key, invalid payload, rate limit.
- **Analytics:** volume over time, activity per application and category,
  success and failure where applications report them.
- **Reports:** links to reports that applications published elsewhere,
  next to the event that produced them.

## What Orbit is not

Orbit **observes**. It never triggers, controls or changes anything in a
connected application. It is not a message broker, a workflow engine, a
replacement for observability or log management, or an integration orchestrator.

## Where to start

| If you want to… | Read |
|---|---|
| run Orbit and send a first event | [Getting started](getting-started.md) |
| understand applications, events and the two kinds of activity | [Concepts](concepts.md) |
| connect your application | [Event envelope](envelope.md) and [Sending events](sending-events.md) |
| send events from Go | [Go SDK](sdk-go.md) |
| see a complete integration | [Entropy](integrations/entropy.md) and [Synapse](integrations/synapse.md) (polling an API), [Clockwork](integrations/clockwork.md) (signed webhooks) |
| find out why deliveries fail | [Integration health](integration-health.md) |
| call the API | [REST API](api.md) |
| deploy and configure Orbit | [Deployment & configuration](deployment.md) |
