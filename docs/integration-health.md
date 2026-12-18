# Integration health

Integration Health answers one question: **are this application's events
reaching Orbit?** It is about delivery, not about what the application reports.
An application whose jobs all fail is still *Healthy* when every failure is
delivered. See [Two kinds of activity](concepts.md#two-kinds-of-activity).

## Status

Each application has one status. Orbit checks the rules in this order, and the
first match wins:

| Status | When |
|---|---|
| **Disconnected** | A user disconnected the application. Its keys are revoked. |
| **Failing** | Failed deliveries in the last hour, and no accepted event in that hour. |
| **Awaiting events** | Connected, but nothing received yet. |
| **Degraded** | Some failed deliveries in the last 24 hours, but events are also getting through. |
| **Idle** | No accepted event for 7 days. |
| **Healthy** | Otherwise. |

A *failed delivery* is any of: invalid payload, malformed body, authentication
failure, or rate limit. Duplicates are not failures: they show a retry worked.

## Integration log

Everything that happens to the connection is recorded, per application:

| Type | Severity | Recorded when |
|---|---|---|
| `integration.connected` | info | the application is registered or reconnected |
| `integration.disconnected` | warning | a user disconnects it |
| `credential.issued` / `credential.rotated` | info | a key is created or regenerated |
| `ingestion.first_event` | info | the first event is accepted |
| `ingestion.rejected` | error | an envelope fails validation (with the field errors and a payload preview) |
| `ingestion.malformed` | error | the body is not JSON, has the wrong content type, or is too large |
| `ingestion.auth_failed` | error | the key is wrong or revoked, or the application is disconnected |
| `ingestion.rate_limited` | warning | the key exceeded its rate limit |
| `ingestion.duplicate` | info | an event id was delivered again |

To keep a misbehaving client from flooding the log, authentication failures and
rate limits are recorded at most once every 10 seconds per application. The
`401` and `429` responses are still returned every time.

A request with a key that does not exist cannot be attributed to an
application. It is refused and logged by the server, but it does not appear in
any application's log.

## Troubleshooting

| You see | Check |
|---|---|
| `ingestion.auth_failed`: *key secret does not match* | The key was copied incompletely, or it belongs to another Orbit instance. |
| `ingestion.auth_failed`: *key was revoked* | The key was regenerated. Update the application's secret. |
| `ingestion.rejected` | Open the entry: it lists each field error and the payload as received. |
| `ingestion.malformed` | Send `Content-Type: application/json` and keep bodies under 256 KiB (4 MiB for batches). |
| `ingestion.rate_limited` | Use [batches](sending-events.md#batches), or raise the limit. |
| Many `ingestion.duplicate` | Usually harmless: a sender retrying, or re-sending its history on restart. |
| *Awaiting events* for a long time | The application never reached Orbit: check its URL and network path. Failures with an unknown key are only in Orbit's server log. |
