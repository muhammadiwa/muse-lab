package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- AuditWriter ---

func (s *Store) WriteAudit(ctx context.Context, e ports.AuditEvent) error {
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	var workspaceID *uuid.UUID = e.WorkspaceID
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_logs (workspace_id, actor_type, actor_id, action, resource_type, resource_id, result, trace_id, metadata_redacted)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		workspaceID, e.ActorType, e.ActorID, e.Action, e.ResourceType, e.ResourceID, e.Result, stringOrNil(e.TraceID), meta)
	return err
}

var _ ports.AuditWriter = (*Store)(nil)
