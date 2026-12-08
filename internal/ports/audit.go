package ports

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// AuditEvent is a redacted, append-only record of a sensitive mutation.
// Secrets must never be included here.
type AuditEvent struct {
	WorkspaceID  *uuid.UUID
	ActorType    string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	Result       string
	TraceID      string
	Metadata     map[string]any
}

// AuditRow is a read model for the activity feed.
type AuditRow struct {
	ID           int64
	ActorType    string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	Result       string
	CreatedAt    time.Time
}

// AuditWriter persists audit events append-only.
type AuditWriter interface {
	WriteAudit(ctx context.Context, e AuditEvent) error
}
