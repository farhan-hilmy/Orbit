// Package audit records who changed what in the application registry and
// workspace settings.
package audit

import (
	"context"
	"time"

	"orbit/internal/db"
)

type Entry struct {
	WorkspaceID string
	ActorUserID string
	ActorEmail  string
	Action      string // e.g. application.created
	TargetType  string // e.g. application
	TargetID    string
	TargetName  string
	Details     map[string]any
	IP          string
}

// Record writes an audit entry. Call it inside the same transaction as the
// change it describes so the two cannot diverge.
func Record(ctx context.Context, q db.DBTX, e Entry) error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	var actor any
	if e.ActorUserID != "" {
		actor = e.ActorUserID
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_logs
		(workspace_id, actor_user_id, actor_email, action, target_type, target_id, target_name, details, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.WorkspaceID, actor, e.ActorEmail, e.Action, e.TargetType, e.TargetID, e.TargetName, e.Details, e.IP)
	return err
}

type Log struct {
	ID         string         `json:"id"`
	ActorEmail string         `json:"actor_email"`
	Action     string         `json:"action"`
	TargetType string         `json:"target_type"`
	TargetID   string         `json:"target_id"`
	TargetName string         `json:"target_name"`
	Details    map[string]any `json:"details"`
	IP         string         `json:"ip"`
	CreatedAt  time.Time      `json:"created_at"`
}

func List(ctx context.Context, q db.DBTX, workspaceID string, limit int) ([]Log, error) {
	rows, err := q.Query(ctx, `SELECT id, actor_email, action, target_type, target_id, target_name, details, ip, created_at
		FROM audit_logs WHERE workspace_id = $1 ORDER BY created_at DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Log{}
	for rows.Next() {
		var l Log
		if err := rows.Scan(&l.ID, &l.ActorEmail, &l.Action, &l.TargetType, &l.TargetID, &l.TargetName, &l.Details, &l.IP, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
