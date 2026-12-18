package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// SearchRepository persists conversation search + export snapshots (M8-A).
// All queries are workspace-scoped; a hit or export from another workspace
// must never surface.
type SearchRepository interface {
	// SearchConversations runs the full-text query (already built by
	// application.BuildTSQuery) across messages, task runs, tasks, and
	// non-agent workflow steps. resultType "" means all types. roomID
	// optionally scopes to one room. Results are rank-ordered; offset is
	// the pagination cursor position.
	SearchConversations(ctx context.Context, workspaceID uuid.UUID, tsQuery, resultType string, roomID *uuid.UUID, limit, offset int) ([]domain.SearchHit, error)

	RoomExportSnapshot(ctx context.Context, workspaceID, roomID uuid.UUID) (*domain.RoomExport, error)
	TaskExportSnapshot(ctx context.Context, workspaceID, taskID uuid.UUID) (*domain.TaskExport, error)
	WorkflowRunExportSnapshot(ctx context.Context, workspaceID, runID uuid.UUID) (*domain.WorkflowRunExport, error)
}
