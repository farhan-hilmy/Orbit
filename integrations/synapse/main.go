// Command orbit-synapse forwards Synapse's event processing to Orbit.
//
// Synapse routes events between applications and records what happened to
// each one. This forwarder reads that record from Synapse's monitoring API
// (GET /v1/events, GET /v1/events/{id}) and sends one Orbit event per Synapse
// event once its processing has finished:
//
//	event.delivered  every delivery succeeded
//	event.failed     at least one delivery is dead (with the errors)
//	event.unrouted   no route matched
//
// Events still pending are picked up on a later poll. Orbit event ids are
// derived from Synapse's event ids, so the forwarder can be restarted or
// re-run at any time. The event's own payload is not copied to Orbit: only
// how Synapse processed it. Nothing in Orbit's core knows about Synapse.
//
//	SYNAPSE_KEY=… ORBIT_KEY=orb_… go run . -synapse http://localhost:8081
//	go run . -once -lookback 720h   # backfill the last 30 days and exit
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"orbit/sdk/orbit"
)

// eventSummary is one item of GET /v1/events.
type eventSummary struct {
	ID                 string     `json:"id"`
	Type               string     `json:"type"`
	Status             string     `json:"status"` // no_route | pending | delivered | failed
	SourceConnectionID *string    `json:"source_connection_id"`
	IdempotencyKey     string     `json:"idempotency_key"`
	ReceivedAt         time.Time  `json:"received_at"`
	CompletedAt        *time.Time `json:"completed_at"`
}

// timeline is GET /v1/events/{id}, minus the payload, which stays in Synapse.
type timeline struct {
	Source *struct {
		ConnectionID string `json:"connection_id"`
		Name         string `json:"name"`
		Kind         string `json:"kind"`
	} `json:"source"`
	Deliveries []struct {
		Route       string     `json:"route"`
		Destination *string    `json:"destination"`
		Status      string     `json:"status"`
		Attempts    int        `json:"attempts"`
		MaxAttempts int        `json:"max_attempts"`
		LastError   *string    `json:"last_error"`
		CompletedAt *time.Time `json:"completed_at"`
	} `json:"deliveries"`
}

func main() {
	synapseURL := flag.String("synapse", envOr("SYNAPSE_URL", "http://localhost:8081"), "Synapse base URL")
	orbitURL := flag.String("orbit", envOr("ORBIT_URL", "http://localhost:8080"), "Orbit base URL")
	project := flag.String("project", os.Getenv("SYNAPSE_PROJECT_ID"), "Synapse project id, for links to its dashboard (optional)")
	interval := flag.Duration("interval", 30*time.Second, "poll interval")
	lookback := flag.Duration("lookback", 24*time.Hour, "how far back to read events on each poll")
	once := flag.Bool("once", false, "forward every finished event in the lookback window once and exit")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	synapseKey, orbitKey := os.Getenv("SYNAPSE_KEY"), os.Getenv("ORBIT_KEY")
	if synapseKey == "" || orbitKey == "" {
		log.Error("SYNAPSE_KEY (a Synapse project API key) and ORBIT_KEY (the ingestion key of the Synapse application in Orbit) are required")
		os.Exit(2)
	}
	f := &forwarder{
		synapse: strings.TrimRight(*synapseURL, "/"), key: synapseKey, project: *project,
		orbit: orbit.New(*orbitURL, orbitKey),
		http:  &http.Client{Timeout: 10 * time.Second},
		sent:  map[string]bool{},
		log:   log,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		if err := f.sync(ctx, time.Now().Add(-*lookback)); err != nil {
			log.Error("sync failed", "err", err)
			if *once {
				os.Exit(1)
			}
		}
		if *once {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(*interval):
		}
	}
}

type forwarder struct {
	synapse, key, project string
	orbit                 *orbit.Client
	http                  *http.Client
	sent                  map[string]bool // Orbit event ids already delivered by this process
	log                   *slog.Logger
}

// sync reads every event received since `from` and forwards the finished ones.
func (f *forwarder) sync(ctx context.Context, from time.Time) error {
	var events []orbit.Event
	cursor := ""
	for {
		q := url.Values{"from": {from.UTC().Format(time.RFC3339)}, "limit": {"200"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Items      []eventSummary `json:"items"`
			NextCursor *string        `json:"next_cursor"`
		}
		if err := f.getJSON(ctx, "/v1/events?"+q.Encode(), &page); err != nil {
			return fmt.Errorf("list Synapse events: %w", err)
		}
		for _, e := range page.Items {
			if e.Status == "pending" || f.sent[orbitID(e)] {
				continue
			}
			events = append(events, f.toEvent(ctx, e))
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		cursor = *page.NextCursor
	}

	for start := 0; start < len(events); start += 100 {
		chunk := events[start:min(start+100, len(events))]
		res, err := f.orbit.SendBatch(ctx, chunk)
		if err != nil {
			return fmt.Errorf("send to Orbit: %w", err)
		}
		for i, item := range res.Results {
			if item.Status == "rejected" {
				f.log.Warn("Orbit rejected event", "event_id", chunk[i].ID, "errors", item.Errors)
				continue
			}
			f.sent[chunk[i].ID] = true
		}
		f.log.Info("forwarded", "accepted", res.Accepted, "duplicates", res.Duplicates, "rejected", res.Rejected)
	}
	return nil
}

func orbitID(e eventSummary) string { return "synapse-event-" + e.ID }

func (f *forwarder) toEvent(ctx context.Context, e eventSummary) orbit.Event {
	at := e.ReceivedAt
	if e.CompletedAt != nil {
		at = *e.CompletedAt
	}
	ev := orbit.Event{
		ID: orbitID(e), SchemaVersion: "1.0", OccurredAt: at,
		// Group by Synapse event type: "every app.order.created" is the related activity.
		Subject: &orbit.Subject{Type: "event_type", ID: e.Type, Name: e.Type},
		Outcome: &orbit.Outcome{Status: e.Status, DurationMs: at.Sub(e.ReceivedAt).Milliseconds()},
		Metadata: map[string]any{
			"synapse_event_id": e.ID, "synapse_event_type": e.Type,
			"idempotency_key": e.IdempotencyKey, "synapse_url": f.synapse,
		},
	}
	if e.SourceConnectionID != nil {
		ev.Metadata["source_connection_id"] = *e.SourceConnectionID
	}

	// The timeline says which deliveries succeeded or died, and why.
	payload := map[string]any{"event": e}
	var t timeline
	if err := f.getJSON(ctx, "/v1/events/"+e.ID, &t); err == nil {
		payload["source"], payload["deliveries"] = t.Source, t.Deliveries
		if t.Source != nil {
			ev.Metadata["source"] = t.Source.Name
		}
	}
	ev.Payload = payload

	switch e.Status {
	case "delivered":
		ev.Type = "event.delivered"
		ev.Summary = fmt.Sprintf("%s delivered to %d destination(s)", e.Type, len(t.Deliveries))
	case "failed":
		ev.Type = "event.failed"
		dead, firstErr := 0, ""
		for _, d := range t.Deliveries {
			if d.Status == "dead" {
				dead++
				if firstErr == "" && d.LastError != nil {
					firstErr = *d.LastError
				}
			}
		}
		ev.Summary = fmt.Sprintf("%s: %d of %d deliveries failed", e.Type, dead, len(t.Deliveries))
		if firstErr != "" {
			ev.Summary += ": " + firstErr
		}
	default: // no_route
		ev.Type = "event.unrouted"
		ev.Summary = e.Type + " matched no route"
	}
	if r := []rune(ev.Summary); len(r) > 900 {
		ev.Summary = string(r[:900]) + "…"
	}
	if f.project != "" {
		ev.Links = []orbit.Link{{
			Rel: "timeline", Href: fmt.Sprintf("%s/ui/projects/%s/events/%s", f.synapse, f.project, e.ID),
			Title: "Event timeline in Synapse",
		}}
	}
	return ev
}

func (f *forwarder) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.synapse+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+f.key)
	res, err := f.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", strings.SplitN(path, "?", 2)[0], res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
