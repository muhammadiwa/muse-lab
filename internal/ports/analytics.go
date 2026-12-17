package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AnalyticsRepository aggregates workspace usage from live tables (M6).
type AnalyticsRepository interface {
	AnalyticsSummary(ctx context.Context, workspaceID uuid.UUID, since time.Time, days int) (*domain.AnalyticsSummary, error)
}
