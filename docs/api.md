# REST API

The complete contract is in [`openapi.yaml`](openapi.yaml) (OpenAPI 3.1). It is
rendered below and checked against the server's routes by a test, so it
lists exactly the endpoints the server has.

There are two kinds of credentials:

| Endpoints | Credential |
|---|---|
| Ingestion: `/events`, `/events/batch`, `/webhooks` | the application's ingestion key: `Authorization: Bearer orb_…` or `X-Orbit-Key` (see [Sending events](sending-events.md)) |
| Everything else | the session cookie `orbit_session`, set by `/auth/login` or `/auth/register` |

Management endpoints are designed for Orbit's own UI. They are stable within
`/api/v1`, but there are no personal access tokens yet. To script them, sign in
and reuse the cookie:

```bash
curl -c jar -X POST "$ORBIT_URL/api/v1/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"email": "you@example.com", "password": "…"}'
curl -b jar "$ORBIT_URL/api/v1/activities?outcome=failure&limit=20"
```

The activity feed (`GET /activities`) is paginated with a cursor: pass the
response's `next_cursor` back as `?cursor=` until it is empty.

<swagger-ui src="openapi.yaml"/>
