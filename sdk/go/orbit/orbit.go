// Package orbit is a small, dependency-free Go client for sending events to
// an Orbit instance.
//
//	client := orbit.New("https://orbit.example.com", os.Getenv("ORBIT_KEY"))
//	res, err := client.Send(ctx, orbit.Event{
//	    ID: "evt-001", Type: "experiment.completed", OccurredAt: time.Now(),
//	    Subject: &orbit.Subject{Type: "experiment", ID: "exp-001"},
//	    Outcome: &orbit.Outcome{Status: "failed"},
//	})
//
// Sending the same ID twice is safe: Orbit stores it once and reports the
// second delivery as a duplicate. Retries therefore reuse the event ID.
package orbit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Event is the universal Orbit event envelope. Only Type is required.
type Event struct {
	ID            string         `json:"id,omitempty"`
	Source        string         `json:"source,omitempty"` // defaults to the key's application
	Type          string         `json:"event_type"`
	Category      string         `json:"category,omitempty"`
	SchemaVersion string         `json:"schema_version,omitempty"`
	OccurredAt    time.Time      `json:"-"`
	Subject       *Subject       `json:"subject,omitempty"`
	Outcome       *Outcome       `json:"outcome,omitempty"`
	Summary       string         `json:"summary,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	Payload       any            `json:"payload,omitempty"`
	Links         []Link         `json:"links,omitempty"`
	// Extra attributes are merged into the envelope as-is; Orbit keeps them.
	Extra map[string]any `json:"-"`
}

type Subject struct {
	Type string `json:"type,omitempty"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

type Outcome struct {
	Status     string `json:"status"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

// Link is a related resource. Rel "report" also lists it in the Report Center.
type Link struct {
	Rel         string `json:"rel,omitempty"`
	Href        string `json:"href"`
	Title       string `json:"title,omitempty"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
}

// MarshalJSON writes occurred_at in RFC 3339 and merges Extra.
func (e Event) MarshalJSON() ([]byte, error) {
	type plain Event
	b, err := json.Marshal(plain(e))
	if err != nil {
		return nil, err
	}
	if e.OccurredAt.IsZero() && len(e.Extra) == 0 {
		return b, nil
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	for k, v := range e.Extra {
		if _, exists := m[k]; exists {
			continue
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		m[k] = raw
	}
	if !e.OccurredAt.IsZero() {
		m["occurred_at"], _ = json.Marshal(e.OccurredAt.UTC().Format(time.RFC3339Nano))
	}
	return json.Marshal(m)
}

// Result of one delivered event.
type Result struct {
	Status  string       `json:"status"` // accepted | duplicate | rejected
	ID      string       `json:"id"`     // Orbit's id
	EventID string       `json:"event_id"`
	Errors  []FieldError `json:"errors,omitempty"`
}

type BatchResult struct {
	Accepted   int      `json:"accepted"`
	Duplicates int      `json:"duplicates"`
	Rejected   int      `json:"rejected"`
	Results    []Result `json:"results"`
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// APIError is returned when Orbit refuses a request.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Fields     []FieldError
}

func (e *APIError) Error() string {
	s := fmt.Sprintf("orbit: %d %s: %s", e.StatusCode, e.Code, e.Message)
	for _, f := range e.Fields {
		s += fmt.Sprintf("; %s: %s", f.Field, f.Message)
	}
	return s
}

// Retryable reports whether retrying the same request may succeed.
func (e *APIError) Retryable() bool { return e.StatusCode == 429 || e.StatusCode >= 500 }

type Client struct {
	BaseURL    string
	Key        string
	HTTP       *http.Client
	MaxRetries int // for network errors, 429 and 5xx; default 4
	UserAgent  string
}

func New(baseURL, key string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), Key: key,
		HTTP: &http.Client{Timeout: 15 * time.Second}, MaxRetries: 4, UserAgent: "orbit-go-sdk/0.1",
	}
}

// Send delivers one event.
func (c *Client) Send(ctx context.Context, e Event) (*Result, error) {
	var r Result
	if err := c.post(ctx, "/api/v1/events", e, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// SendBatch delivers up to 100 events in one request. Rejected events are
// reported per item in the result, not as an error.
func (c *Client) SendBatch(ctx context.Context, events []Event) (*BatchResult, error) {
	var r BatchResult
	if err := c.post(ctx, "/api/v1/events/batch", map[string]any{"events": events}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<(attempt-1))*500*time.Millisecond + time.Duration(rand.IntN(250))*time.Millisecond
			var apiErr *APIError
			if errors.As(last, &apiErr) && apiErr.StatusCode == 429 {
				wait = max(wait, time.Second)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		last = c.do(ctx, path, data, out)
		if last == nil {
			return nil
		}
		var apiErr *APIError
		if errors.As(last, &apiErr) && !apiErr.Retryable() {
			return last
		}
	}
	return last
}

func (c *Client) do(ctx context.Context, path string, data []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 300 {
		var env struct {
			Error struct {
				Code    string       `json:"code"`
				Message string       `json:"message"`
				Details []FieldError `json:"details"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &env)
		msg := env.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
			if msg == "" {
				msg = http.StatusText(res.StatusCode)
			}
		}
		return &APIError{StatusCode: res.StatusCode, Code: env.Error.Code, Message: msg, Fields: env.Error.Details}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("orbit: decode response (%s): %w", strconv.Itoa(res.StatusCode), err)
	}
	return nil
}
