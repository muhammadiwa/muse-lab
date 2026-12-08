package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// DashboardRepository aggregates KPI counts and the audit-derived activity feed.
type DashboardRepository interface {
	DashboardCounts(ctx context.Context, workspaceID uuid.UUID) (domain.DashboardCounts, error)
	ListRecentAudit(ctx context.Context, workspaceID uuid.UUID, limit int) ([]AuditRow, error)
}
