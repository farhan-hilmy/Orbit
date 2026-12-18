package ingest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 18, 10, 0, 2, 0, time.UTC)

func mustNormalize(t *testing.T, raw string) *Normalized {
	t.Helper()
	n, errs := Normalize(json.RawMessage(raw), "entropy", "", now)
	if errs != nil {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	return n
}

func fieldErrs(t *testing.T, raw string) map[string]string {
	t.Helper()
	_, errs := Normalize(json.RawMessage(raw), "entropy", "", now)
	if errs == nil {
		t.Fatalf("expected validation errors for %s", raw)
	}
	m := map[string]string{}
	for _, e := range errs {
		m[e.Field] = e.Message
	}
	return m
}

func TestFullEnvelope(t *testing.T) {
	raw := `{"id":"evt-001","source":"entropy","event_type":"experiment.completed","schema_version":"1.0",
		"occurred_at":"2026-12-18T10:00:00Z","received_at":"ignored","subject":{"type":"experiment","id":"exp-001"},
		"outcome":{"status":"failed"},"metadata":{"env":"staging"},"payload":{"x":1},"links":[],"custom":true}`
	n := mustNormalize(t, raw)
	if n.EventID != "evt-001" || n.EventType != "experiment.completed" || n.Category != "experiment" {
		t.Fatalf("bad normalisation: %+v", n)
	}
	if !n.OccurredAt.Equal(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("occurred_at = %v", n.OccurredAt)
	}
	if *n.OutcomeStatus != "failed" || *n.OutcomeClass != "failure" {
		t.Errorf("outcome = %v/%v", *n.OutcomeStatus, *n.OutcomeClass)
	}
	if *n.SubjectID != "exp-001" {
		t.Errorf("subject id = %v", *n.SubjectID)
	}
	if string(n.Envelope) != strings.TrimSpace(raw) {
		t.Error("original envelope (with unknown attributes) must be kept byte for byte")
	}
}

func TestMinimalEnvelopeDefaults(t *testing.T) {
	n := mustNormalize(t, `{"event_type":"Job.Completed"}`)
	if n.Source != "entropy" || n.SchemaVersion != "1.0" || !n.OccurredAt.Equal(now) || n.Category != "job" {
		t.Errorf("defaults not applied: %+v", n)
	}
	if n.OutcomeClass != nil {
		t.Error("no outcome must stay unclassified")
	}
	again := mustNormalize(t, `{"event_type":"Job.Completed"}`)
	if !strings.HasPrefix(n.EventID, derivedIDPrefix) || n.EventID != again.EventID {
		t.Errorf("derived id must be stable: %q vs %q", n.EventID, again.EventID)
	}
}

func TestFallbackIDFromHeader(t *testing.T) {
	n, _ := Normalize(json.RawMessage(`{"event_type":"a.b"}`), "entropy", "idem-1", now)
	if n.EventID != "idem-1" {
		t.Errorf("event id = %q", n.EventID)
	}
}

func TestOutcomeClassification(t *testing.T) {
	cases := map[string]string{"passed": "success", "SUCCEEDED": "success", "error": "failure", "inconclusive": "neutral", "retrying": "neutral"}
	for status, want := range cases {
		n := mustNormalize(t, `{"event_type":"a.b","outcome":"`+status+`"}`)
		if *n.OutcomeClass != want {
			t.Errorf("%s → %s, want %s", status, *n.OutcomeClass, want)
		}
	}
}

func TestUnixTimestamps(t *testing.T) {
	n := mustNormalize(t, `{"event_type":"a.b","occurred_at":1797588000}`)
	if n.OccurredAt.Unix() != 1797588000 {
		t.Errorf("seconds: %v", n.OccurredAt)
	}
	n = mustNormalize(t, `{"event_type":"a.b","occurred_at":1797588000123}`)
	if n.OccurredAt.UnixMilli() != 1797588000123 {
		t.Errorf("millis: %v", n.OccurredAt)
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		raw, field string
	}{
		{`{}`, "event_type"},
		{`{"event_type":"has space"}`, "event_type"},
		{`{"event_type":"a.b","source":"github"}`, "source"},
		{`{"event_type":"a.b","occurred_at":"yesterday"}`, "occurred_at"},
		{`{"event_type":"a.b","occurred_at":"2027-01-30T00:00:00Z"}`, "occurred_at"},
		{`{"event_type":"a.b","metadata":[1]}`, "metadata"},
		{`{"event_type":"a.b","subject":"exp-1"}`, "subject"},
		{`{"event_type":"a.b","links":[{"href":"javascript:alert(1)"}]}`, "links[0].href"},
		{`{"event_type":"a.b","category":"Has Space"}`, "category"},
		{`{"event_type":"a.b","id":""}`, "id"},
	}
	for _, tc := range tests {
		errs := fieldErrs(t, tc.raw)
		if _, ok := errs[tc.field]; !ok {
			t.Errorf("%s: expected error on %q, got %v", tc.raw, tc.field, errs)
		}
	}
}

func TestRejectsNonObjectsAndNul(t *testing.T) {
	for _, raw := range []string{`[]`, `"x"`, `{bad json`, `{"event_type":"a.b","summary":"x\u0000y"}`} {
		if _, errs := Normalize(json.RawMessage(raw), "entropy", "", now); errs == nil {
			t.Errorf("%s should be rejected", raw)
		}
	}
	// An escaped backslash followed by u0000 is literal text, not a NUL.
	mustNormalize(t, `{"event_type":"a.b","summary":"path\\u0000"}`)
}

func TestReportLinks(t *testing.T) {
	n := mustNormalize(t, `{"event_type":"a.b","links":[{"rel":"Report","url":"https://x.example/r/1","title":"R1"}]}`)
	if len(n.Links) != 1 || n.Links[0].Rel != "report" || n.Links[0].Href != "https://x.example/r/1" {
		t.Errorf("links = %+v", n.Links)
	}
}
