# Go SDK

`sdk/go/orbit` is a small client with no dependencies, for Go 1.24 and later.
It sets the headers, marshals the envelope, and retries safely.

## Install

The SDK lives in this repository as the module `orbit/sdk`. Until it is
published under its own path, use a `replace` directive:

```text title="go.mod"
require orbit/sdk v0.0.0
replace orbit/sdk => ../path/to/Orbit/sdk/go
```

## Send an event

```go
import "orbit/sdk/orbit"

client := orbit.New("https://orbit.example.com", os.Getenv("ORBIT_KEY"))

res, err := client.Send(ctx, orbit.Event{
    ID:         "job-7781",            // stable id: retries become duplicates
    Type:       "job.completed",
    OccurredAt: finishedAt,
    Subject:    &orbit.Subject{Type: "job", ID: "nightly-backup"},
    Outcome:    &orbit.Outcome{Status: "succeeded", DurationMs: 42_000},
    Summary:    "Nightly backup completed",
    Metadata:   map[string]any{"environment": "production"},
    Payload:    job,                    // any value that marshals to JSON
    Links: []orbit.Link{{
        Rel: "report", Href: "https://ci.example.com/runs/7781", Title: "Backup log",
    }},
})
if err != nil {
    return err
}
fmt.Println(res.Status) // "accepted" or "duplicate"
```

`Extra` adds attributes that are not part of the envelope. Orbit keeps them in
the original envelope:

```go
orbit.Event{Type: "deploy.finished", Extra: map[string]any{"region": "eu-west-1"}}
```

## Send a batch

```go
res, err := client.SendBatch(ctx, events) // up to 100
if err != nil {
    return err // the request failed as a whole
}
for i, r := range res.Results {
    if r.Status == "rejected" {
        log.Printf("event %s rejected: %v", events[i].ID, r.Errors)
    }
}
```

Rejected events are reported in the result, not as an error.

## Errors and retries

`Send` and `SendBatch` retry network errors, `429` and `5xx` up to
`MaxRetries` times (default 4), with exponential backoff and jitter, and at
least one second after a `429`. They do not retry other errors.

Orbit's refusals are returned as `*orbit.APIError`:

```go
var apiErr *orbit.APIError
if errors.As(err, &apiErr) {
    log.Printf("%d %s: %s", apiErr.StatusCode, apiErr.Code, apiErr.Message)
    for _, f := range apiErr.Fields { // validation errors
        log.Printf("  %s: %s", f.Field, f.Message)
    }
}
```

## Client options

| Field | Default |
|---|---|
| `BaseURL` | as passed to `New`, trailing `/` removed |
| `Key` | as passed to `New` |
| `HTTP` | `&http.Client{Timeout: 15 * time.Second}` |
| `MaxRetries` | `4` |
| `UserAgent` | `orbit-go-sdk/0.1` |

## Other languages

Any HTTP client works: the API is plain JSON over HTTPS. Each application's
**Integration guide** tab in Orbit has ready-to-copy snippets for curl, Node.js
and Go, pre-filled with that application's identifier. The
[REST API reference](api.md) has the full contract, and you can generate a
client from [`openapi.yaml`](openapi.yaml).
