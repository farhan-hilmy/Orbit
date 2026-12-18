// Package integrations covers integration activity: what happens to the
// connection and event delivery between an application and Orbit. It is kept
// apart from application activity (package activity) on purpose.
package integrations

import (
	"context"
	"time"

	"orbit/internal/db"
)

// Integration event types. These describe delivery and connection, never
// something that happened inside the application itself.
const (
	TypeConnected        = "integration.connected"
	TypeDisconnected     = "integration.disconnected"
	TypeCredentialIssued = "credential.issued"
	TypeCredentialRotate = "credential.rotated"
	TypeFirstEvent       = "ingestion.first_event"
	TypeRejected         = "ingestion.rejected"     // payload failed validation
	TypeAuthFailed       = "ingestion.auth_failed"  // wrong / revoked key, disconnected app
	TypeDuplicate        = "ingestion.duplicate"    // same event id delivered again
	TypeRateLimited      = "ingestion.rate_limited" // too many requests
	TypeMalformed        = "ingestion.malformed"    // not JSON / too large
)

const (
	SeverityInfo    = "info"
	SeverityWarning = "warning"
	SeverityError   = "error"
)

type Event struct {
	WorkspaceID   string
	ApplicationID string // may be empty when the app cannot be identified
	Type          string
	Severity      string
	Message       string
	Details       map[string]any
	IsDemo        bool
	OccurredAt    *time.Time // defaults to now
}

// Record stores an integration event and, for delivery failures, bumps the
// application's rejected counter.
func Record(ctx context.Context, q db.DBTX, e Event) error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	var appID any
	if e.ApplicationID != "" {
		appID = e.ApplicationID
	}
	at := time.Now().UTC()
	if e.OccurredAt != nil {
		at = *e.OccurredAt
	}
	if _, err := q.Exec(ctx, `INSERT INTO integration_events (workspace_id, application_id, type, severity, message, details, is_demo, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, e.WorkspaceID, appID, e.Type, e.Severity, e.Message, e.Details, e.IsDemo, at); err != nil {
		return err
	}
	if e.ApplicationID != "" && IsRejection(e.Type) {
		_, err := q.Exec(ctx, `UPDATE applications SET rejected_events = rejected_events + 1,
			last_event_at = greatest(coalesce(last_event_at, $2), $2) WHERE id = $1`, e.ApplicationID, at)
		return err
	}
	return nil
}

// IsRejection reports whether the type counts as a rejected delivery.
func IsRejection(t string) bool {
	switch t {
	case TypeRejected, TypeAuthFailed, TypeRateLimited, TypeMalformed:
		return true
	}
	return false
}
