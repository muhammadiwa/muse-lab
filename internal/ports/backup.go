package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// BackupRun is one export/import history row (M6).
type BackupRun struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	CreatedBy   *uuid.UUID
	Kind        string // export | import
	Status      string
	Counts      map[string]any
	CreatedAt   time.Time
}

// BackupRepository persists backup history.
type BackupRepository interface {
	CreateBackupRun(ctx context.Context, r *BackupRun) error
	ListBackupRunsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[BackupRun], error)
	// History snapshot (M7 DR): allowlisted tables only, never secret
	// tables/columns. Rows are JSON-friendly maps.
	ExportHistoryRows(ctx context.Context, workspaceID uuid.UUID, table string) ([]map[string]any, error)
	ImportHistoryRows(ctx context.Context, table string, rows []map[string]any) (inserted int, failed int, err error)
	ListActiveWorkspaces(ctx context.Context) ([]BackupWorkspaceRef, error)
}

// BackupWorkspaceRef identifies one workspace for scheduled backup.
type BackupWorkspaceRef struct {
	ID        uuid.UUID
	Slug      string
	CreatedBy uuid.UUID
}
