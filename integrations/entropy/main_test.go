package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/sdk/orbit"
)

// A run of postgres-outage-clockwork, trimmed to what the forwarder reads.
// The environment has a second service (synapse) that the experiment
// doesn't touch: it must not count as a target.
const doneDetail = `{
  "id": "r1", "experiment": "postgres-outage-clockwork", "version": 2, "state": "done",
  "verdict": "passed", "reason": "all assertions hold",
  "startedAt": "2026-12-23T07:13:15Z", "endedAt": "2026-12-23T07:14:58Z",
  "snapshot": {
    "experiment": {
      "faults": [{"dependency": "clockwork-postgres", "type": "outage", "durationSec": 30}],
      "triggers": [{"name": "ready", "service": "clockwork"}, {"name": "run", "command": "clockwork/run"}],
      "assertions": [{"type": "recovery", "service": "clockwork"}]
    },
    "services": {
      "clockwork": {"uses": ["clockwork-postgres"]},
      "synapse": {"uses": ["synapse-postgres"]}
    },
    "dependencies": {
      "clockwork-postgres": {"kind": "postgres"},
      "synapse-postgres": {"kind": "postgres"}
    }
  }
}`

func fakeEntropy(t *testing.T, detailCalls *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"id": "r1", "experiment": "postgres-outage-clockwork", "version": 2, "state": "done",
			"verdict": "passed", "reason": "all assertions hold",
			"startedAt": "2026-12-23T07:13:15Z", "endedAt": "2026-12-23T07:14:58Z"}]`)
	})
	mux.HandleFunc("GET /api/runs/r1", func(w http.ResponseWriter, r *http.Request) {
		detailCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, doneDetail)
	})
	return httptest.NewServer(mux)
}

func TestSyncNamesTheTarget(t *testing.T) {
	var detailCalls atomic.Int32
	ent := fakeEntropy(t, &detailCalls)
	defer ent.Close()

	var sent []map[string]any
	orb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []map[string]any `json:"events"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body.Events...)
		results := []map[string]any{}
		for _, e := range body.Events {
			results = append(results, map[string]any{"status": "accepted", "event_id": e["id"]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": len(results), "results": results})
	}))
	defer orb.Close()

	b := &bridge{
		entropy: ent.URL, orbit: orbit.New(orb.URL, "orb_key"), http: ent.Client(),
		sent: map[string]bool{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := b.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 {
		t.Fatalf("sent %d events, want started + completed", len(sent))
	}
	started, completed := sent[0], sent[1]

	for _, e := range sent {
		meta := e["metadata"].(map[string]any)
		if got := meta["targets"]; !reflect.DeepEqual(got, []any{"clockwork"}) {
			t.Errorf("%s: targets = %v, want [clockwork] (synapse isn't broken)", e["id"], got)
		}
		faults, _ := meta["faults"].([]any)
		if len(faults) != 1 {
			t.Fatalf("%s: faults = %v", e["id"], meta["faults"])
		}
		f := faults[0].(map[string]any)
		if f["dependency"] != "clockwork-postgres" || f["kind"] != "postgres" || f["type"] != "outage" || f["duration_sec"] != 30.0 {
			t.Errorf("%s: fault = %v", e["id"], f)
		}
	}
	if s := started["summary"]; s != "Experiment postgres-outage-clockwork v2 started against clockwork: clockwork-postgres (postgres) outage for 30 s" {
		t.Errorf("started summary = %q", s)
	}
	if s := completed["summary"]; s != "Experiment postgres-outage-clockwork v2 against clockwork: passed — all assertions hold" {
		t.Errorf("completed summary = %q", s)
	}
	if p, _ := json.Marshal(completed["payload"]); !strings.Contains(string(p), `"snapshot"`) {
		t.Errorf("completed payload should be the detailed run, got %s", p)
	}

	// Everything is sent: the next poll neither fetches details nor sends.
	sent = nil
	if err := b.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 0 || detailCalls.Load() != 1 {
		t.Errorf("second sync: sent %d, detail fetched %d times in total; want 0 and 1", len(sent), detailCalls.Load())
	}
}

func TestTargetFallsBackToCalledServices(t *testing.T) {
	// A fault on a dependency no service declares (an external API, say):
	// the services the experiment calls are the target.
	var s snapshot
	err := json.Unmarshal([]byte(`{
	  "experiment": {
	    "faults": [{"dependency": "payments-api", "type": "latency", "durationSec": 20}],
	    "triggers": [{"command": "checkout/pay"}, {"service": "checkout"}, {"service": "orders"}]
	  },
	  "services": {"checkout": {"uses": []}, "orders": {"uses": ["orders-db"]}}
	}`), &s)
	if err != nil {
		t.Fatal(err)
	}
	targets, faults := s.target()
	if !reflect.DeepEqual(targets, []string{"checkout", "orders"}) {
		t.Errorf("targets = %v", targets)
	}
	if got := describe(faults); got != "payments-api latency for 20 s" {
		t.Errorf("describe = %q", got)
	}
}

func TestWithoutDetailsStillSends(t *testing.T) {
	b := &bridge{entropy: "http://e", sent: map[string]bool{}}
	r := run{ID: "r2", Experiment: "x", Version: 1, State: "running"}
	r.StartedAt = mustTime(t, "2026-12-23T07:00:00Z")
	events := b.toEvents(r, nil)
	if len(events) != 1 || events[0].Summary != "Experiment x v1 started" {
		t.Fatalf("events = %+v", events)
	}
	if _, ok := events[0].Metadata["targets"]; ok {
		t.Error("no details, so no targets")
	}
}

func TestTruncateKeepsRunes(t *testing.T) {
	s := strings.Repeat("a", 899) + "é" + "tail"
	got := truncate(s)
	if !strings.HasSuffix(got, "a…") || len(got) > 900+len("…") {
		t.Errorf("truncate cut inside a rune or kept too much: %q", got[len(got)-8:])
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
