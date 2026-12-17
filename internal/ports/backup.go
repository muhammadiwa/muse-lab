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
}
