package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orbit/sdk/orbit"
)

// fakeSynapse serves two pages of events and their timelines.
func fakeSynapse(t *testing.T) *httptest.Server {
	pages := map[string]string{
		"": `{"items":[
			{"id":"e1","type":"app.order.created","status":"delivered","source_connection_id":"c1","idempotency_key":"k1","received_at":"2026-12-18T10:00:00Z","completed_at":"2026-12-18T10:00:02Z"},
			{"id":"e2","type":"app.order.created","status":"pending","source_connection_id":null,"idempotency_key":"k2","received_at":"2026-12-18T10:01:00Z","completed_at":null}
		],"next_cursor":"p2"}`,
		"p2": `{"items":[
			{"id":"e3","type":"entropy.run.finished","status":"failed","source_connection_id":"c2","idempotency_key":"k3","received_at":"2026-12-18T09:00:00Z","completed_at":"2026-12-18T09:05:00Z"},
			{"id":"e4","type":"app.ping","status":"no_route","source_connection_id":null,"idempotency_key":"k4","received_at":"2026-12-18T08:00:00Z","completed_at":"2026-12-18T08:00:00Z"}
		],"next_cursor":null}`,
	}
	timelines := map[string]string{
		"e1": `{"source":{"connection_id":"c1","name":"shop","kind":"webhook_in"},"payload":{"secret":"stays in Synapse"},
			"deliveries":[{"route":"all","destination":"crm","status":"succeeded","attempts":1,"max_attempts":5,"last_error":null}]}`,
		"e3": `{"source":{"connection_id":"c2","name":"entropy-poller","kind":"poll_http"},"payload":{},
			"deliveries":[{"route":"failed-runs","destination":"ops-webhook","status":"dead","attempts":3,"max_attempts":3,"last_error":"HTTP 503 Service Unavailable"},
			              {"route":"all","destination":"archive","status":"succeeded","attempts":1,"max_attempts":3,"last_error":null}]}`,
		"e4": `{"source":null,"payload":{},"deliveries":[]}`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer syn_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("from") == "" {
			t.Error("from is missing")
		}
		_, _ = io.WriteString(w, pages[r.URL.Query().Get("cursor")])
	})
	mux.HandleFunc("GET /v1/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "e2" {
			t.Error("timeline of a pending event was fetched")
		}
		_, _ = io.WriteString(w, timelines[r.PathValue("id")])
	})
	return httptest.NewServer(mux)
}

func TestSync(t *testing.T) {
	syn := fakeSynapse(t)
	defer syn.Close()

	var batches [][]map[string]any
	orb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []map[string]any `json:"events"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		batches = append(batches, body.Events)
		results := []map[string]any{}
		for _, e := range body.Events {
			results = append(results, map[string]any{"status": "accepted", "event_id": e["id"]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": len(results), "results": results})
	}))
	defer orb.Close()

	f := &forwarder{
		synapse: syn.URL, key: "syn_key", project: "p1", orbit: orbit.New(orb.URL, "orb_key"),
		http: syn.Client(), sent: map[string]bool{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := f.sync(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 || len(batches[0]) != 3 {
		t.Fatalf("batches = %v, want one batch of 3 (pending skipped)", batches)
	}
	byID := map[string]map[string]any{}
	for _, e := range batches[0] {
		byID[e["id"].(string)] = e
	}

	want := map[string]struct{ typ, outcome, summary string }{
		"synapse-event-e1": {"event.delivered", "delivered", "app.order.created delivered to 1 destination(s)"},
		"synapse-event-e3": {"event.failed", "failed", "entropy.run.finished: 1 of 2 deliveries failed: HTTP 503 Service Unavailable"},
		"synapse-event-e4": {"event.unrouted", "no_route", "app.ping matched no route"},
	}
	for id, w := range want {
		e := byID[id]
		if e == nil {
			t.Errorf("%s not sent", id)
			continue
		}
		if e["event_type"] != w.typ || e["outcome"].(map[string]any)["status"] != w.outcome || e["summary"] != w.summary {
			t.Errorf("%s = %v / %v / %q", id, e["event_type"], e["outcome"], e["summary"])
		}
	}
	e1 := byID["synapse-event-e1"]
	if e1["occurred_at"] != "2026-12-18T10:00:02Z" {
		t.Errorf("occurred_at = %v, want completed_at", e1["occurred_at"])
	}
	if d := e1["outcome"].(map[string]any)["duration_ms"]; d != float64(2000) {
		t.Errorf("duration_ms = %v", d)
	}
	if links := e1["links"].([]any); links[0].(map[string]any)["href"] != syn.URL+"/ui/projects/p1/events/e1" {
		t.Errorf("links = %v", links)
	}
	if p, _ := json.Marshal(e1["payload"]); strings.Contains(string(p), "stays in Synapse") {
		t.Error("the Synapse event's own payload was copied to Orbit")
	}

	// A second poll sends nothing new.
	if err := f.sync(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 {
		t.Errorf("second poll sent %d more batches", len(batches)-1)
	}
}
