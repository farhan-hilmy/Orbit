package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"orbit/sdk/orbit"
)

const secret = "whsec_test"

func sign(body string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

const failedBody = `{"id":"evt_01","type":"execution.failed","created_at":"2026-12-18T10:00:05Z","application_id":"app_1",
 "data":{"execution":{"id":"exe_9","task_id":"tsk_3","task_name":"nightly-backup","trigger":"schedule","status":"failed",
 "attempt":3,"duration_ms":1200,"error":{"kind":"http_status","message":"HTTP 503","retryable":true},"output":{"status_code":503}}}}`

func TestVerify(t *testing.T) {
	now := time.Now()
	body := []byte(failedBody)
	if err := verify(secret, sign(failedBody, now), body, now, time.Minute); err != nil {
		t.Fatalf("valid signature refused: %v", err)
	}
	cases := map[string]string{
		"wrong secret": "t=" + strconv.FormatInt(now.Unix(), 10) + ",v1=00",
		"stale":        sign(failedBody, now.Add(-10*time.Minute)),
		"malformed":    "v1=abc",
		"empty":        "",
	}
	for name, header := range cases {
		if verify(secret, header, body, now, 5*time.Minute) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if verify(secret, sign(failedBody, now), []byte(failedBody+" "), now, time.Minute) == nil {
		t.Error("modified body accepted")
	}
}

func TestToEvent(t *testing.T) {
	rl := &relay{clockwork: "http://clockwork.local"}
	var ev event
	if err := json.Unmarshal([]byte(failedBody), &ev); err != nil {
		t.Fatal(err)
	}
	e := rl.toEvent(ev, "dlv_7")
	if e.ID != "clockwork-evt_01" || e.Type != "execution.failed" {
		t.Errorf("id/type = %q/%q", e.ID, e.Type)
	}
	if e.Outcome == nil || e.Outcome.Status != "failed" || e.Outcome.DurationMs != 1200 {
		t.Errorf("outcome = %+v", e.Outcome)
	}
	if e.Subject == nil || e.Subject.ID != "tsk_3" || e.Subject.Name != "nightly-backup" {
		t.Errorf("subject = %+v", e.Subject)
	}
	if want := `Task "nightly-backup" failed (attempt 3): HTTP 503`; e.Summary != want {
		t.Errorf("summary = %q, want %q", e.Summary, want)
	}
	if len(e.Links) != 1 || e.Links[0].Href != "http://clockwork.local/executions?task_id=tsk_3" {
		t.Errorf("links = %+v", e.Links)
	}
	if !e.OccurredAt.Equal(time.Date(2026, 12, 18, 10, 0, 5, 0, time.UTC)) {
		t.Errorf("occurred_at = %v", e.OccurredAt)
	}

	started := strings.Replace(failedBody, `"type":"execution.failed"`, `"type":"execution.started"`, 1)
	_ = json.Unmarshal([]byte(started), &ev)
	if e := rl.toEvent(ev, ""); e.Outcome != nil {
		t.Errorf("started event has an outcome: %+v", e.Outcome)
	}

	var test event
	_ = json.Unmarshal([]byte(`{"id":"evt_2","type":"webhook.test","created_at":"2026-12-18T10:00:00Z","data":{}}`), &test)
	if e := rl.toEvent(test, ""); e.Subject != nil || e.Payload != nil || e.Summary != "Clockwork webhook.test" {
		t.Errorf("test event = %+v", e)
	}
}

// TestServeHTTP checks the answers Clockwork gets back, which decide whether it retries.
func TestServeHTTP(t *testing.T) {
	cases := []struct {
		name      string
		orbit     int // Orbit's status
		signature func() string
		want      int
		forwarded bool
	}{
		{"forwarded", http.StatusAccepted, func() string { return sign(failedBody, time.Now()) }, 200, true},
		{"Orbit down: Clockwork retries", http.StatusServiceUnavailable, func() string { return sign(failedBody, time.Now()) }, 502, true},
		{"Orbit refuses: no retry", http.StatusUnprocessableEntity, func() string { return sign(failedBody, time.Now()) }, 200, true},
		{"bad signature", http.StatusAccepted, func() string { return "t=1,v1=00" }, 401, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			orb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer orb_key" {
					t.Errorf("auth header = %q", r.Header.Get("Authorization"))
				}
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &got)
				w.WriteHeader(tc.orbit)
				_, _ = io.WriteString(w, `{"status":"accepted","id":"x","event_id":"clockwork-evt_01"}`)
			}))
			defer orb.Close()
			client := orbit.New(orb.URL, "orb_key")
			client.MaxRetries = 0
			rl := &relay{secret: secret, tolerance: time.Minute, orbit: client, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

			req := httptest.NewRequest(http.MethodPost, "/clockwork", strings.NewReader(failedBody))
			req.Header.Set("Clockwork-Signature", tc.signature())
			rec := httptest.NewRecorder()
			rl.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
			if (got != nil) != tc.forwarded {
				t.Fatalf("forwarded = %v, want %v", got != nil, tc.forwarded)
			}
			if got != nil && got["id"] != "clockwork-evt_01" {
				t.Errorf("forwarded id = %v", got["id"])
			}
		})
	}
}
