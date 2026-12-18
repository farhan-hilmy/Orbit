package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"orbit/internal/integrations"
)

// AppRef identifies the application an event belongs to.
type AppRef struct {
	ID          string
	WorkspaceID string
	Slug        string
	Name        string
	Status      string
	IsDemo      bool
	TotalEvents int64
}

// Result of storing one event.
type Result struct {
	ID        string // Orbit's id for the stored event
	EventID   string // the source's id
	Duplicate bool
}

// StoreEvents inserts already-normalised events for one application in the
// given transaction, updates the application's counters, registers report
// links and records first-event / duplicate integration events.
func StoreEvents(ctx context.Context, tx pgx.Tx, app AppRef, events []*Normalized, receivedAt time.Time, isDemo bool) ([]Result, error) {
	results := make([]Result, len(events))
	accepted, duplicates := 0, 0
	var lastAccepted time.Time
	for i, n := range events {
		res, err := insertEvent(ctx, tx, app, n, receivedAt, isDemo)
		if err != nil {
			return nil, err
		}
		results[i] = res
		if res.Duplicate {
			duplicates++
			continue
		}
		accepted++
		if receivedAt.After(lastAccepted) {
			lastAccepted = receivedAt
		}
		if err := registerReports(ctx, tx, app, res.ID, n, isDemo); err != nil {
			return nil, err
		}
	}

	if accepted > 0 {
		if _, err := tx.Exec(ctx, `UPDATE applications SET total_events = total_events + $2,
			last_accepted_at = greatest(coalesce(last_accepted_at, $3), $3),
			last_event_at = greatest(coalesce(last_event_at, $3), $3)
			WHERE id = $1`, app.ID, accepted, lastAccepted); err != nil {
			return nil, err
		}
		if app.TotalEvents == 0 && !isDemo {
			if err := integrations.Record(ctx, tx, integrations.Event{
				WorkspaceID: app.WorkspaceID, ApplicationID: app.ID, Type: integrations.TypeFirstEvent,
				Severity: integrations.SeverityInfo, Message: "First event received; the integration is live",
				Details: map[string]any{"event_type": events[0].EventType},
			}); err != nil {
				return nil, err
			}
		}
	}
	if duplicates > 0 {
		var ids []string
		for _, r := range results {
			if r.Duplicate && len(ids) < 20 {
				ids = append(ids, r.EventID)
			}
		}
		if err := integrations.Record(ctx, tx, integrations.Event{
			WorkspaceID: app.WorkspaceID, ApplicationID: app.ID, Type: integrations.TypeDuplicate, IsDemo: isDemo,
			Severity: integrations.SeverityInfo, Message: pluralize(duplicates, "duplicate event", "duplicate events") + " ignored (already stored)",
			Details: map[string]any{"count": duplicates, "event_ids": ids},
		}); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE applications SET last_event_at = greatest(coalesce(last_event_at, $2), $2) WHERE id = $1`, app.ID, receivedAt); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func insertEvent(ctx context.Context, tx pgx.Tx, app AppRef, n *Normalized, receivedAt time.Time, isDemo bool) (Result, error) {
	links := n.Links
	if links == nil {
		links = []Link{}
	}
	linksJSON, _ := json.Marshal(links)
	res := Result{EventID: n.EventID}
	err := tx.QueryRow(ctx, `INSERT INTO events
		(workspace_id, application_id, event_id, source, event_type, category, schema_version, occurred_at, received_at,
		 subject_type, subject_id, subject_name, outcome_status, outcome_class, summary, metadata, payload, links, envelope, is_demo)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		ON CONFLICT (application_id, event_id) DO NOTHING
		RETURNING id`,
		app.WorkspaceID, app.ID, n.EventID, n.Source, n.EventType, n.Category, n.SchemaVersion, n.OccurredAt, receivedAt,
		n.SubjectType, n.SubjectID, n.SubjectName, n.OutcomeStatus, n.OutcomeClass, n.Summary,
		string(n.Metadata), string(n.Payload), string(linksJSON), string(n.Envelope), isDemo,
	).Scan(&res.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		res.Duplicate = true
		err = tx.QueryRow(ctx, `SELECT id FROM events WHERE application_id = $1 AND event_id = $2`, app.ID, n.EventID).Scan(&res.ID)
	}
	return res, err
}

// registerReports turns every link with rel "report" into a Report Center
// entry. The report itself stays where the application published it.
func registerReports(ctx context.Context, tx pgx.Tx, app AppRef, eventRef string, n *Normalized, isDemo bool) error {
	for _, l := range n.Links {
		if l.Rel != "report" {
			continue
		}
		title := l.Title
		if title == "" && n.Summary != nil {
			title = *n.Summary
		}
		if title == "" {
			title = n.EventType
		}
		category := l.Category
		if category == "" {
			category = n.Category
		}
		desc := l.Description
		if desc == "" && n.Summary != nil && *n.Summary != title {
			desc = *n.Summary
		}
		if _, err := tx.Exec(ctx, `INSERT INTO reports (workspace_id, application_id, event_ref, title, category, description, url, created_at, is_demo)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (application_id, url) DO UPDATE SET title = EXCLUDED.title, description = EXCLUDED.description,
			    category = EXCLUDED.category, event_ref = EXCLUDED.event_ref, created_at = EXCLUDED.created_at`,
			app.WorkspaceID, app.ID, eventRef, truncate(title, 200), category, desc, l.Href, n.OccurredAt, isDemo); err != nil {
			return err
		}
	}
	return nil
}

func pluralize(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
