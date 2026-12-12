package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// WorkflowRepository persists workflows, their versions (with mirrored
// node/edge rows), and workflow runs.
type WorkflowRepository interface {
	CreateWorkflow(ctx context.Context, w *domain.Workflow) error
	GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error)
	ListWorkflowsPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error)
	UpdateWorkflow(ctx context.Context, workspaceID, id uuid.UUID, name, description, status *string) error
	ArchiveWorkflow(ctx context.Context, workspaceID, id uuid.UUID) error
	SetWorkflowStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowStatus) error

	CreateWorkflowVersion(ctx context.Context, v *domain.WorkflowVersion) error
	GetWorkflowVersion(ctx context.Context, workspaceID, versionID uuid.UUID) (*domain.WorkflowVersion, error)
	GetLatestWorkflowVersion(ctx context.Context, workspaceID, workflowID uuid.UUID) (*domain.WorkflowVersion, error)
	GetPublishedWorkflowVersion(ctx context.Context, workspaceID, workflowID uuid.UUID) (*domain.WorkflowVersion, error)
	UpdateWorkflowVersionDefinition(ctx context.Context, workspaceID, versionID uuid.UUID, definition domain.WorkflowDefinition, hash string) error
	PublishWorkflowVersion(ctx context.Context, workspaceID, versionID uuid.UUID) error

	CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error
	GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error)
	ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error)
	CancelWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) error
	// ClaimNextWorkflowRun atomically claims the oldest claimable run
	// (queued, delay-due, or stale-running) for the engine worker.
	ClaimNextWorkflowRun(ctx context.Context) (*domain.WorkflowRun, error)
	// UpdateWorkflowRunState persists engine progress: status, current
	// node, per-node results, and next-run wake time.
	UpdateWorkflowRunState(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, currentNodeKey *string, results []domain.WorkflowNodeResult, nextRunAt *time.Time) error
	// RetryWorkflowRun requeues a failed run from its failed node.
	RetryWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) error
	// ResumeWorkflowRunAfterApproval requeues a run parked on approval.
	ResumeWorkflowRunAfterApproval(ctx context.Context, workspaceID, id uuid.UUID) error
}
