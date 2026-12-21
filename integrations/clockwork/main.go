// Command orbit-clockwork relays Clockwork's run webhooks to Orbit.
//
// Clockwork schedules and runs tasks, and sends a signed webhook for every
// run event. This relay is the webhook endpoint: it verifies the signature,
// turns each Clockwork event into an Orbit event and forwards it with the Go
// SDK before answering.
//
//	execution.started      a worker starts an attempt
//	execution.succeeded    an attempt succeeded
//	execution.retrying     an attempt failed; another is queued
//	execution.failed       an attempt failed; no attempt follows
//	execution.interrupted  shutdown or a lost worker interrupted an attempt
//	execution.skipped      skipped because another run was active
//
// The relay keeps no state. If Orbit cannot be reached it answers 502, and
// Clockwork retries the delivery later (for about a day). Orbit event ids are
// derived from Clockwork's event ids, so a retried delivery is stored once.
// Nothing in Orbit's core knows about Clockwork.
//
//	CLOCKWORK_WEBHOOK_SECRET=whsec_… ORBIT_KEY=orb_… go run .   # listens on :9100
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"orbit/sdk/orbit"
)

// event is the body of a Clockwork webhook.
type event struct {
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	CreatedAt     time.Time `json:"created_at"`
	ApplicationID string    `json:"application_id"`
	Data          struct {
		Execution json.RawMessage `json:"execution"`
	} `json:"data"`
}

// execution is the part of Clockwork's execution that the relay reads. The
// whole execution is forwarded as the payload.
type execution struct {
	ID         string     `json:"id"`
	TaskID     string     `json:"task_id"`
	TaskName   string     `json:"task_name"`
	Trigger    string     `json:"trigger"`
	Status     string     `json:"status"`
	Attempt    int        `json:"attempt"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	DurationMS *int64     `json:"duration_ms"`
	Error      *struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	} `json:"error"`
}

func main() {
	addr := flag.String("addr", envOr("ADDR", ":9100"), "listen address")
	orbitURL := flag.String("orbit", envOr("ORBIT_URL", "http://localhost:8080"), "Orbit base URL")
	clockworkURL := flag.String("clockwork", os.Getenv("CLOCKWORK_URL"), "Clockwork base URL, for links to its runs (optional)")
	tolerance := flag.Duration("tolerance", 5*time.Minute, "reject signatures older than this")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	secret, key := os.Getenv("CLOCKWORK_WEBHOOK_SECRET"), os.Getenv("ORBIT_KEY")
	if secret == "" || key == "" {
		log.Error("CLOCKWORK_WEBHOOK_SECRET (the endpoint's signing secret, whsec_…) and ORBIT_KEY (the ingestion key of the Clockwork application in Orbit) are required")
		os.Exit(2)
	}
	client := orbit.New(*orbitURL, key)
	client.MaxRetries = 1 // Clockwork waits 10 s for an answer, and retries itself.
	client.HTTP.Timeout = 4 * time.Second

	r := &relay{
		secret: secret, tolerance: *tolerance, orbit: client,
		clockwork: strings.TrimRight(*clockworkURL, "/"), log: log,
	}
	mux := http.NewServeMux()
	mux.Handle("POST /clockwork", r)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Info("listening", "addr", *addr, "path", "/clockwork")
	if err := srv.ListenAndServe(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

type relay struct {
	secret    string
	tolerance time.Duration
	orbit     *orbit.Client
	clockwork string
	log       *slog.Logger
}

func (rl *relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	// Verify before parsing anything.
	if err := verify(rl.secret, r.Header.Get("Clockwork-Signature"), body, time.Now(), rl.tolerance); err != nil {
		rl.log.Warn("rejected delivery", "err", err, "delivery", r.Header.Get("Clockwork-Delivery"))
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var ev event
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.Type == "" {
		http.Error(w, "not a Clockwork event", http.StatusBadRequest)
		return
	}

	e := rl.toEvent(ev, r.Header.Get("Clockwork-Delivery"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res, err := rl.orbit.Send(ctx, e)
	if err != nil {
		var apiErr *orbit.APIError
		if errors.As(err, &apiErr) && !apiErr.Retryable() {
			// Orbit refused the event itself (and recorded why in its
			// integration log). Sending it again would not help.
			rl.log.Error("Orbit rejected event", "event_id", e.ID, "err", err)
			fmt.Fprintln(w, "rejected by Orbit")
			return
		}
		// Orbit is unreachable or busy: let Clockwork retry the delivery.
		rl.log.Warn("Orbit unavailable, asking Clockwork to retry", "event_id", e.ID, "err", err)
		http.Error(w, "Orbit unavailable", http.StatusBadGateway)
		return
	}
	rl.log.Info("forwarded", "type", ev.Type, "event_id", e.ID, "status", res.Status)
	fmt.Fprintln(w, "ok")
}

func (rl *relay) toEvent(ev event, delivery string) orbit.Event {
	e := orbit.Event{
		ID: "clockwork-" + ev.ID, Type: ev.Type, SchemaVersion: "1.0", OccurredAt: ev.CreatedAt,
		Metadata: map[string]any{"clockwork_event_id": ev.ID, "application_id": ev.ApplicationID},
		Payload:  ev.Data.Execution,
	}
	if delivery != "" {
		e.Metadata["delivery_id"] = delivery
	}
	if len(ev.Data.Execution) == 0 || string(ev.Data.Execution) == "null" { // webhook.test and future non-run events
		e.Payload = nil
		e.Summary = "Clockwork " + ev.Type
		return e
	}

	var x execution
	_ = json.Unmarshal(ev.Data.Execution, &x)
	e.Subject = &orbit.Subject{Type: "task", ID: x.TaskID, Name: x.TaskName}
	e.Metadata["execution_id"], e.Metadata["attempt"], e.Metadata["trigger"] = x.ID, x.Attempt, x.Trigger

	switch ev.Type {
	case "execution.started":
		e.Summary = fmt.Sprintf("Task %q started (attempt %d)", x.TaskName, x.Attempt)
	default:
		// The run's status is the outcome: succeeded → success, failed →
		// failure, retrying / interrupted / skipped → neutral.
		e.Outcome = &orbit.Outcome{Status: x.Status}
		if x.DurationMS != nil {
			e.Outcome.DurationMs = *x.DurationMS
		}
		e.Summary = fmt.Sprintf("Task %q %s (attempt %d)", x.TaskName, x.Status, x.Attempt)
		if x.Error != nil && x.Error.Message != "" {
			e.Summary += ": " + x.Error.Message
		}
	}
	if r := []rune(e.Summary); len(r) > 900 {
		e.Summary = string(r[:900]) + "…"
	}
	if rl.clockwork != "" && x.TaskID != "" {
		e.Links = []orbit.Link{{
			Rel: "runs", Href: rl.clockwork + "/executions?task_id=" + url.QueryEscape(x.TaskID),
			Title: "Runs of " + x.TaskName + " in Clockwork",
		}}
	}
	return e
}

// verify checks Clockwork-Signature: "t=<unix>,v1=<hex HMAC-SHA256(secret, "<t>.<body>")>".
func verify(secret, header string, body []byte, now time.Time, tolerance time.Duration) error {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return errors.New("malformed signature header")
	}
	if age := now.Sub(time.Unix(sec, 0)); age > tolerance || age < -tolerance {
		return errors.New("timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	for _, s := range sigs {
		if hmac.Equal([]byte(s), []byte(want)) {
			return nil
		}
	}
	return errors.New("signature mismatch")
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
