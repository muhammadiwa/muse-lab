package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// PlatformRepository persists gateway/knowledge/settings state (Stitch
// 04/08/08b/10). Implemented by the PostgreSQL Store.
type PlatformRepository interface {
	// Workspace settings (typed view over the workspace row).
	GetWorkspaceSettings(ctx context.Context, workspaceID uuid.UUID) (*domain.WorkspaceSettings, error)
	UpdateWorkspaceSettings(ctx context.Context, s *domain.WorkspaceSettings) error
	// RescheduleDailyWorkflows moves published daily-schedule workflows to
	// a new timezone; next_run_at values are recomputed by the caller via
	// the returned rows and written back with UpdateWorkflowScheduleNext.
	ListDailyScheduledWorkflows(ctx context.Context, workspaceID uuid.UUID) ([]domain.Workflow, error)
	UpdateWorkflowScheduleTimezone(ctx context.Context, workspaceID, workflowID uuid.UUID, timezone string, nextRunAt *time.Time) error

	// Gateway aggregate.
	GatewayOverview(ctx context.Context, workspaceID uuid.UUID) (*domain.GatewayOverview, error)

	// Knowledge base (full-text).
	CreateKnowledgeSource(ctx context.Context, src *domain.KnowledgeSource, chunks []domain.KnowledgeChunk) error
	ListKnowledgeSources(ctx context.Context, workspaceID uuid.UUID, sourceType, status string) ([]domain.KnowledgeSource, error)
	GetKnowledgeSource(ctx context.Context, workspaceID, id uuid.UUID) (*domain.KnowledgeSource, error)
	UpdateKnowledgeSource(ctx context.Context, src *domain.KnowledgeSource) error
	ReplaceKnowledgeChunks(ctx context.Context, workspaceID, sourceID uuid.UUID, chunks []domain.KnowledgeChunk) error
	DeleteKnowledgeSource(ctx context.Context, workspaceID, id uuid.UUID) error
	ListKnowledgeChunks(ctx context.Context, workspaceID, sourceID uuid.UUID, limit int) ([]domain.KnowledgeChunk, error)
	SearchKnowledge(ctx context.Context, workspaceID uuid.UUID, tsQuery string, sourceID, agentID *uuid.UUID, topK int) ([]domain.KnowledgeChunk, error)
	RecordKnowledgeQuery(ctx context.Context, workspaceID uuid.UUID, sourceID, agentID *uuid.UUID, query string, hitSourceIDs []uuid.UUID, hitCount int, durationMs float64, origin string) error
	KnowledgeStats(ctx context.Context, workspaceID uuid.UUID) (*domain.KnowledgeStats, error)
	AgentHasKnowledge(ctx context.Context, workspaceID, agentID uuid.UUID) (bool, error)

	// Revoke sessions: bump token_version for every active member and
	// disconnect the workspace's Muse accounts. Returns counts.
	RevokeWorkspaceSessions(ctx context.Context, workspaceID uuid.UUID) (members int, accounts int, err error)
}
