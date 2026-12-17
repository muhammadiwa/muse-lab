package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AuditFilter narrows the audit log listing; nil fields match everything.
// Action matches exactly, or as a prefix when it ends with a dot
// (e.g. "skill." matches every skill action).
type AuditFilter struct {
	Action       *string
	ResourceType *string
	Result       *string
}

// DashboardRepository aggregates KPI counts and the audit-derived activity feed.
type DashboardRepository interface {
	DashboardCounts(ctx context.Context, workspaceID uuid.UUID) (domain.DashboardCounts, error)
	ListRecentAudit(ctx context.Context, workspaceID uuid.UUID, limit int) ([]AuditRow, error)
	ListAuditPaged(ctx context.Context, workspaceID uuid.UUID, filter AuditFilter, page domain.PageRequest) (domain.PageResult[AuditRow], error)
}
