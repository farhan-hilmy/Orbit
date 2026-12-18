// Command orbit-entropy forwards Entropy experiment runs to Orbit.
//
// It reads runs from Entropy's local API (GET /api/runs, /api/runs/{id}) and
// sends each one to Orbit through the Go SDK as a standard envelope:
//
//	experiment.started    when a run is seen running
//	experiment.completed  when a run has finished, with the verdict as outcome
//
// Event ids are derived from Entropy's run ids, so the bridge can be restarted
// or re-run at any time: Orbit stores each run once and reports the rest as
// duplicates. Nothing in Orbit's core knows about Entropy.
//
//	ORBIT_URL=http://localhost:8080 ORBIT_KEY=orb_… go run . -entropy http://127.0.0.1:7400
//	go run . -once   # backfill everything and exit
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"orbit/sdk/orbit"
)

type run struct {
	ID         string    `json:"id"`
	Experiment string    `json:"experiment"`
	Version    int       `json:"version"`
	State      string    `json:"state"`
	Verdict    string    `json:"verdict"`
	Reason     string    `json:"reason"`
	StartedAt  time.Time `json:"startedAt"`
	EndedAt    time.Time `json:"endedAt"`
	RerunOf    string    `json:"rerunOf"`
}

func main() {
	entropyURL := flag.String("entropy", envOr("ENTROPY_URL", "http://127.0.0.1:7400"), "Entropy base URL")
	orbitURL := flag.String("orbit", envOr("ORBIT_URL", "http://localhost:8080"), "Orbit base URL")
	interval := flag.Duration("interval", 15*time.Second, "poll interval")
	once := flag.Bool("once", false, "forward every run once and exit")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	key := os.Getenv("ORBIT_KEY")
	if key == "" {
		log.Error("ORBIT_KEY is required (the ingestion key of the Entropy application in Orbit)")
		os.Exit(2)
	}
	b := &bridge{
		entropy: strings.TrimRight(*entropyURL, "/"),
		orbit:   orbit.New(*orbitURL, key),
		http:    &http.Client{Timeout: 10 * time.Second},
		sent:    map[string]bool{},
		log:     log,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		if err := b.sync(ctx); err != nil {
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

type bridge struct {
	entropy string
	orbit   *orbit.Client
	http    *http.Client
	sent    map[string]bool // event ids already delivered by this process
	log     *slog.Logger
}

func (b *bridge) sync(ctx context.Context) error {
	var runs []run
	if err := b.getJSON(ctx, "/api/runs", &runs); err != nil {
		return fmt.Errorf("list Entropy runs: %w", err)
	}
	var events []orbit.Event
	for _, r := range runs {
		for _, e := range b.toEvents(ctx, r) {
			if !b.sent[e.ID] {
				events = append(events, e)
			}
		}
	}
	for start := 0; start < len(events); start += 100 {
		chunk := events[start:min(start+100, len(events))]
		res, err := b.orbit.SendBatch(ctx, chunk)
		if err != nil {
			return fmt.Errorf("send to Orbit: %w", err)
		}
		for i, item := range res.Results {
			if item.Status == "rejected" {
				b.log.Warn("Orbit rejected event", "event_id", chunk[i].ID, "errors", item.Errors)
				continue
			}
			b.sent[chunk[i].ID] = true
		}
		b.log.Info("forwarded", "accepted", res.Accepted, "duplicates", res.Duplicates, "rejected", res.Rejected)
	}
	return nil
}

func (b *bridge) toEvents(ctx context.Context, r run) []orbit.Event {
	subject := &orbit.Subject{Type: "experiment", ID: r.Experiment, Name: r.Experiment}
	meta := map[string]any{"run_id": r.ID, "experiment_version": r.Version, "entropy_url": b.entropy}
	if r.RerunOf != "" {
		meta["rerun_of"] = r.RerunOf
	}
	runURL := b.entropy + "/runs/" + r.ID
	var out []orbit.Event
	if !r.StartedAt.IsZero() {
		out = append(out, orbit.Event{
			ID: "entropy-run-" + r.ID + "-started", Type: "experiment.started", SchemaVersion: "1.0",
			OccurredAt: r.StartedAt, Subject: subject, Metadata: meta,
			Summary: fmt.Sprintf("Experiment %s v%d started", r.Experiment, r.Version),
			Payload: r,
			Links:   []orbit.Link{{Rel: "run", Href: runURL, Title: "Run " + r.ID}},
		})
	}
	if r.State != "done" || r.EndedAt.IsZero() {
		return out
	}
	summary := fmt.Sprintf("Experiment %s v%d: %s", r.Experiment, r.Version, r.Verdict)
	if r.Reason != "" {
		summary += " — " + r.Reason
	}
	if len(summary) > 900 {
		summary = summary[:900] + "…"
	}
	// The detailed run (experiment snapshot, assertions, timeline) is the
	// payload; fall back to the summary record if it cannot be fetched.
	var payload any = r
	var detail json.RawMessage
	if err := b.getJSON(ctx, "/api/runs/"+r.ID, &detail); err == nil && len(detail) < 200<<10 {
		payload = detail
	}
	out = append(out, orbit.Event{
		ID: "entropy-run-" + r.ID, Type: "experiment.completed", SchemaVersion: "1.0",
		OccurredAt: r.EndedAt, Subject: subject, Metadata: meta, Summary: summary,
		Outcome: &orbit.Outcome{Status: r.Verdict, DurationMs: r.EndedAt.Sub(r.StartedAt).Milliseconds()},
		Payload: payload,
		Links: []orbit.Link{{
			Rel: "report", Href: runURL, Category: "experiment-report",
			Title: fmt.Sprintf("Entropy run %s — %s (%s)", r.ID, r.Experiment, r.Verdict),
		}},
	})
	return out
}

func (b *bridge) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.entropy+path, nil)
	if err != nil {
		return err
	}
	res, err := b.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "json") {
		return fmt.Errorf("GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
