// Package ingest receives events from integrated applications. It validates
// the universal event envelope, normalises only the common attributes, keeps
// the original envelope untouched, and stores events idempotently.
package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"orbit/internal/apps"
	"orbit/internal/httpx"
)

// Link is a related resource attached to an event. A link with rel "report"
// also registers the resource in the Report Center.
type Link struct {
	Rel         string `json:"rel,omitempty"`
	Href        string `json:"href"`
	Title       string `json:"title,omitempty"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
}

// Normalized holds the attributes Orbit understands. Everything else stays in
// Envelope, exactly as it was sent.
type Normalized struct {
	EventID       string
	Source        string
	EventType     string
	Category      string
	SchemaVersion string
	OccurredAt    time.Time
	SubjectType   *string
	SubjectID     *string
	SubjectName   *string
	OutcomeStatus *string
	OutcomeClass  *string
	Summary       *string
	Metadata      json.RawMessage
	Payload       json.RawMessage
	Links         []Link
	Envelope      json.RawMessage
}

var (
	eventTypeRe = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	categoryRe  = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
)

const (
	maxIDLen        = 200
	maxTypeLen      = 128
	maxSummaryLen   = 1000
	maxSubjectLen   = 200
	maxLinks        = 20
	maxFutureSkew   = 24 * time.Hour
	derivedIDPrefix = "sha256:"
)

// Outcome words that map to success or failure. Anything else is neutral:
// Orbit never forces an event into a success/failure classification.
var (
	successWords = set("success", "succeeded", "successful", "passed", "pass", "ok", "completed", "complete",
		"done", "delivered", "processed", "resolved", "merged", "deployed", "published", "healthy")
	failureWords = set("failed", "failure", "fail", "error", "errored", "timeout", "timed_out", "crashed",
		"rejected", "undeliverable", "dead_lettered", "unhealthy", "broken")
)

func set(words ...string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words {
		m[w] = true
	}
	return m
}

// ClassifyOutcome maps an application's outcome status to success, failure
// or neutral.
func ClassifyOutcome(status string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	switch {
	case successWords[s]:
		return "success"
	case failureWords[s]:
		return "failure"
	default:
		return "neutral"
	}
}

// Normalize validates one envelope. appSlug is the authenticated
// application's identifier; fallbackID is used when the envelope has no id
// (e.g. an Idempotency-Key header).
func Normalize(raw json.RawMessage, appSlug, fallbackID string, now time.Time) (*Normalized, []httpx.FieldError) {
	raw = bytes.TrimSpace(raw)
	var fields map[string]json.RawMessage
	if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &fields) != nil {
		return nil, []httpx.FieldError{{Field: "", Message: "event must be a JSON object"}}
	}
	if hasNullChar(raw) {
		return nil, []httpx.FieldError{{Field: "", Message: `event contains a \u0000 character, which cannot be stored`}}
	}

	n := &Normalized{Envelope: raw}
	var errs []httpx.FieldError
	fail := func(field, msg string) { errs = append(errs, httpx.FieldError{Field: field, Message: msg}) }

	// id
	if v, ok := fields["id"]; ok && !isNull(v) {
		id, err := stringish(v)
		switch {
		case err != nil:
			fail("id", "id must be a string")
		case id == "" || len(id) > maxIDLen || !utf8.ValidString(id):
			fail("id", fmt.Sprintf("id must be 1-%d characters", maxIDLen))
		default:
			n.EventID = id
		}
	}
	if n.EventID == "" && len(errs) == 0 {
		if fallbackID != "" && len(fallbackID) <= maxIDLen {
			n.EventID = fallbackID
		} else {
			// Same bytes → same id, so blind retries are still deduplicated.
			sum := sha256.Sum256(raw)
			n.EventID = derivedIDPrefix + hex.EncodeToString(sum[:16])
		}
	}

	// source: optional, but if present it must match the authenticated app.
	n.Source = appSlug
	if v, ok := fields["source"]; ok && !isNull(v) {
		src, err := stringish(v)
		if err != nil || src != appSlug {
			fail("source", fmt.Sprintf("source must be %q, the identifier of the application that owns this key", appSlug))
		}
	}

	// event_type: required.
	if v, ok := fields["event_type"]; !ok || isNull(v) {
		fail("event_type", "event_type is required, e.g. \"experiment.completed\"")
	} else if t, err := stringish(v); err != nil || t == "" || len(t) > maxTypeLen || !eventTypeRe.MatchString(t) {
		fail("event_type", "event_type must be dot-separated segments of letters, digits, '_' or '-' (max 128 characters)")
	} else {
		n.EventType = t
	}

	// category: optional, defaults to the first segment of event_type.
	if v, ok := fields["category"]; ok && !isNull(v) {
		c, err := stringish(v)
		c = strings.ToLower(c)
		if err != nil || !categoryRe.MatchString(c) {
			fail("category", "category must be 1-64 lowercase letters, digits, '_' or '-'")
		} else {
			n.Category = c
		}
	}
	if n.Category == "" && n.EventType != "" {
		first, _, _ := strings.Cut(n.EventType, ".")
		n.Category = strings.ToLower(first)
		if len(n.Category) > 64 {
			n.Category = n.Category[:64]
		}
	}

	// schema_version
	n.SchemaVersion = "1.0"
	if v, ok := fields["schema_version"]; ok && !isNull(v) {
		sv, err := stringish(v)
		if err != nil || sv == "" || len(sv) > 20 {
			fail("schema_version", "schema_version must be a short string such as \"1.0\"")
		} else {
			n.SchemaVersion = sv
		}
	}

	// occurred_at: optional; defaults to the time Orbit received the event.
	n.OccurredAt = now
	if v, ok := fields["occurred_at"]; ok && !isNull(v) {
		t, err := parseTime(v)
		switch {
		case err != nil:
			fail("occurred_at", "occurred_at must be an RFC 3339 timestamp (e.g. 2026-12-18T10:00:00Z) or unix time")
		case t.After(now.Add(maxFutureSkew)):
			fail("occurred_at", "occurred_at is more than 24 hours in the future")
		case t.Year() < 2000:
			fail("occurred_at", "occurred_at is before the year 2000")
		default:
			n.OccurredAt = t.UTC()
		}
	}

	// subject
	if v, ok := fields["subject"]; ok && !isNull(v) {
		var s map[string]json.RawMessage
		if json.Unmarshal(v, &s) != nil {
			fail("subject", "subject must be an object like {\"type\": \"experiment\", \"id\": \"exp-001\"}")
		} else {
			n.SubjectType = optString(s["type"], "subject.type", maxSubjectLen, fail)
			n.SubjectID = optString(s["id"], "subject.id", maxSubjectLen, fail)
			n.SubjectName = optString(s["name"], "subject.name", maxSubjectLen, fail)
		}
	}

	// outcome: an object with a status, or a bare status string.
	if v, ok := fields["outcome"]; ok && !isNull(v) {
		var status string
		var o map[string]json.RawMessage
		if json.Unmarshal(v, &o) == nil {
			if sv, ok := o["status"]; ok && !isNull(sv) {
				s, err := stringish(sv)
				if err != nil {
					fail("outcome.status", "outcome.status must be a string")
				}
				status = s
			}
		} else if s, err := stringish(v); err == nil {
			status = s
		} else {
			fail("outcome", "outcome must be an object like {\"status\": \"failed\"}")
		}
		status = strings.ToLower(strings.TrimSpace(status))
		if len(status) > 64 {
			fail("outcome.status", "outcome.status must be at most 64 characters")
		} else if status != "" {
			class := ClassifyOutcome(status)
			n.OutcomeStatus, n.OutcomeClass = &status, &class
		}
	}

	// summary (alias: description)
	for _, key := range []string{"summary", "description"} {
		if n.Summary != nil {
			break
		}
		n.Summary = optString(fields[key], key, maxSummaryLen, fail)
	}

	// metadata: object
	n.Metadata = json.RawMessage(`{}`)
	if v, ok := fields["metadata"]; ok && !isNull(v) {
		if bytes.TrimSpace(v)[0] != '{' {
			fail("metadata", "metadata must be an object")
		} else {
			n.Metadata = v
		}
	}

	// payload: any JSON value, stored as-is.
	n.Payload = json.RawMessage(`{}`)
	if v, ok := fields["payload"]; ok && !isNull(v) {
		n.Payload = v
	}

	// links
	if v, ok := fields["links"]; ok && !isNull(v) {
		var raws []json.RawMessage
		if json.Unmarshal(v, &raws) != nil {
			fail("links", "links must be an array of {\"rel\", \"href\", \"title\"} objects")
		} else if len(raws) > maxLinks {
			fail("links", fmt.Sprintf("at most %d links are allowed", maxLinks))
		} else {
			for i, lr := range raws {
				var l struct {
					Rel, Href, URL, Title, Category, Description string
				}
				field := fmt.Sprintf("links[%d]", i)
				if json.Unmarshal(lr, &l) != nil {
					fail(field, "link must be an object with string attributes")
					continue
				}
				if l.Href == "" {
					l.Href = l.URL
				}
				if !apps.IsHTTPURL(l.Href) {
					fail(field+".href", "href must be an absolute http(s) URL")
					continue
				}
				n.Links = append(n.Links, Link{
					Rel: truncate(strings.ToLower(l.Rel), 64), Href: l.Href, Title: truncate(l.Title, 200),
					Category: truncate(strings.ToLower(l.Category), 64), Description: truncate(l.Description, 1000),
				})
			}
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}
	return n, nil
}

func isNull(v json.RawMessage) bool { return len(v) == 0 || string(bytes.TrimSpace(v)) == "null" }

// stringish accepts a JSON string, or a number which is converted to text.
func stringish(v json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return strings.TrimSpace(s), nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	if err := dec.Decode(&num); err == nil {
		return num.String(), nil
	}
	return "", fmt.Errorf("not a string")
}

func optString(v json.RawMessage, field string, max int, fail func(string, string)) *string {
	if isNull(v) {
		return nil
	}
	s, err := stringish(v)
	if err != nil {
		fail(field, field+" must be a string")
		return nil
	}
	if len(s) > max {
		fail(field, fmt.Sprintf("%s must be at most %d characters", field, max))
		return nil
	}
	if s == "" {
		return nil
	}
	return &s
}

func parseTime(v json.RawMessage) (time.Time, error) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05Z07:00"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		return time.Time{}, fmt.Errorf("bad time")
	}
	f, err := strconv.ParseFloat(string(bytes.TrimSpace(v)), 64)
	if err != nil {
		return time.Time{}, err
	}
	if f > 1e12 { // milliseconds
		return time.UnixMilli(int64(f)), nil
	}
	sec := int64(f)
	return time.Unix(sec, int64((f-float64(sec))*1e9)), nil
}

// hasNullChar detects an escaped NUL (\u0000), which PostgreSQL text and
// jsonb cannot store. An escaped backslash before it ("\\u0000") is fine.
func hasNullChar(raw []byte) bool {
	idx := 0
	for {
		i := bytes.Index(raw[idx:], []byte(`\u0000`))
		if i < 0 {
			return false
		}
		pos := idx + i
		bs := 0
		for j := pos - 1; j >= 0 && raw[j] == '\\'; j-- {
			bs++
		}
		if bs%2 == 0 {
			return true
		}
		idx = pos + 1
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
