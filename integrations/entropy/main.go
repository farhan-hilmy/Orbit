// Command orbit-entropy forwards Entropy experiment runs to Orbit.
//
// It reads runs from Entropy's local API (GET /api/runs, /api/runs/{id}) and
// sends each one to Orbit through the Go SDK as a standard envelope:
//
//	experiment.started    when a run is seen running
//	experiment.completed  when a run has finished, with the verdict as outcome
//
// Both name the run's target: the services that use a dependency the
// experiment breaks. They are in the summary, so the feed's search finds
// them, and in metadata.targets, so meta.targets=<service> filters on them.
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
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

// snapshot is the part of GET /api/runs/{id} that says what a run broke and
// which services it was about: the experiment, the services and the
// dependencies as they were when the run started.
type snapshot struct {
	Experiment struct {
		Faults []struct {
			Dependency  string `json:"dependency"`
			Type        string `json:"type"`
			DurationSec int    `json:"durationSec"`
		} `json:"faults"`
		Triggers []struct {
			Service string `json:"service"`
			Command string `json:"command"` // "<service>/<command>"
		} `json:"triggers"`
		Assertions []struct {
			Service string `json:"service"`
		} `json:"assertions"`
	} `json:"experiment"`
	Services map[string]struct {
		Uses []string `json:"uses"`
	} `json:"services"`
	Dependencies map[string]struct {
		Kind string `json:"kind"`
	} `json:"dependencies"`
}

// fault is one fault of a run, as sent in metadata.faults.
type fault struct {
	Dependency  string `json:"dependency"`
	Kind        string `json:"kind,omitempty"`
	Type        string `json:"type"`
	DurationSec int    `json:"duration_sec,omitempty"`
}

// target says what a run was about: the services it targets and the faults
// it applies. A service is a target when it uses a dependency the experiment
// breaks; when none does, the services the experiment calls are.
func (s snapshot) target() (services []string, faults []fault) {
	broken := map[string]bool{}
	for _, f := range s.Experiment.Faults {
		broken[f.Dependency] = true
		faults = append(faults, fault{
			Dependency: f.Dependency, Kind: s.Dependencies[f.Dependency].Kind,
			Type: f.Type, DurationSec: f.DurationSec,
		})
	}
	for name, svc := range s.Services {
		if slices.ContainsFunc(svc.Uses, func(d string) bool { return broken[d] }) {
			services = append(services, name)
		}
	}
	if len(services) == 0 {
		add := func(name string) {
			if name != "" && !slices.Contains(services, name) {
				services = append(services, name)
			}
		}
		for _, t := range s.Experiment.Triggers {
			add(t.Service)
			svc, _, _ := strings.Cut(t.Command, "/")
			add(svc)
		}
		for _, a := range s.Experiment.Assertions {
			add(a.Service)
		}
	}
	slices.Sort(services)
	return services, faults
}

// describe reads faults as text: "clockwork-postgres (postgres) outage for 30 s".
func describe(faults []fault) string {
	parts := make([]string, 0, len(faults))
	for _, f := range faults {
		p := f.Dependency
		if f.Kind != "" {
			p += " (" + f.Kind + ")"
		}
		p += " " + f.Type
		if f.DurationSec > 0 {
			p += fmt.Sprintf(" for %d s", f.DurationSec)
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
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
		if !b.pending(r) {
			continue
		}
		// The detailed run names the target and is the payload of the
		// completed event; without it the events go out without them.
		var detail json.RawMessage
		if err := b.getJSON(ctx, "/api/runs/"+r.ID, &detail); err != nil {
			b.log.Warn("run details unavailable; sending without target", "run_id", r.ID, "err", err)
			detail = nil
		}
		for _, e := range b.toEvents(r, detail) {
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

func startedID(r run) string   { return "entropy-run-" + r.ID + "-started" }
func completedID(r run) string { return "entropy-run-" + r.ID }

func finished(r run) bool { return r.State == "done" && !r.EndedAt.IsZero() }

// pending reports whether r still has an event this process hasn't sent.
func (b *bridge) pending(r run) bool {
	return (!r.StartedAt.IsZero() && !b.sent[startedID(r)]) || (finished(r) && !b.sent[completedID(r)])
}

// toEvents maps a run to its events. detail is GET /api/runs/{id}, or nil.
func (b *bridge) toEvents(r run, detail json.RawMessage) []orbit.Event {
	subject := &orbit.Subject{Type: "experiment", ID: r.Experiment, Name: r.Experiment}
	meta := map[string]any{"run_id": r.ID, "experiment_version": r.Version, "entropy_url": b.entropy}
	if r.RerunOf != "" {
		meta["rerun_of"] = r.RerunOf
	}
	var against, faultText string
	if detail != nil {
		var d struct {
			Snapshot snapshot `json:"snapshot"`
		}
		if json.Unmarshal(detail, &d) == nil {
			targets, faults := d.Snapshot.target()
			if len(targets) > 0 {
				meta["targets"] = targets
				against = " against " + strings.Join(targets, ", ")
			}
			if len(faults) > 0 {
				meta["faults"] = faults
				faultText = describe(faults)
			}
		}
	}
	runURL := b.entropy + "/runs/" + r.ID
	var out []orbit.Event
	if !r.StartedAt.IsZero() {
		summary := fmt.Sprintf("Experiment %s v%d started%s", r.Experiment, r.Version, against)
		if faultText != "" {
			summary += ": " + faultText
		}
		out = append(out, orbit.Event{
			ID: startedID(r), Type: "experiment.started", SchemaVersion: "1.0",
			OccurredAt: r.StartedAt, Subject: subject, Metadata: meta,
			Summary: truncate(summary),
			Payload: r,
			Links:   []orbit.Link{{Rel: "run", Href: runURL, Title: "Run " + r.ID}},
		})
	}
	if !finished(r) {
		return out
	}
	summary := fmt.Sprintf("Experiment %s v%d%s: %s", r.Experiment, r.Version, against, r.Verdict)
	if r.Reason != "" {
		summary += " — " + r.Reason
	}
	summary = truncate(summary)
	// The detailed run (experiment snapshot, assertions, timeline) is the
	// payload; fall back to the summary record if it is missing or too big.
	var payload any = r
	if detail != nil && len(detail) < 200<<10 {
		payload = detail
	}
	out = append(out, orbit.Event{
		ID: completedID(r), Type: "experiment.completed", SchemaVersion: "1.0",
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

// truncate keeps a summary within Orbit's limit without splitting a character.
func truncate(s string) string {
	const limit = 900
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
