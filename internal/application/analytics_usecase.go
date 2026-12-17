package application

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AnalyticsSummary aggregates workspace usage over the last `days` days
// (clamped to 1..90, default 30) from live tables.
func (u *OpsUseCase) AnalyticsSummary(ctx context.Context, workspaceID uuid.UUID, days int) (*domain.AnalyticsSummary, error) {
	if days <= 0 {
		days = 30
	}
	if days > 90 {
		days = 90
	}
	since := time.Now().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	return u.store.AnalyticsSummary(ctx, workspaceID, since, days)
}
