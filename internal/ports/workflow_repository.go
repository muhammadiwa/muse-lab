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
	UpdateWorkflowVersionDefinition(ctx context.Context, workspaceID, versionID uuid.UUID, definition domain.WorkflowDefinition, hash, expectedHash string) error
	PublishWorkflowVersion(ctx context.Context, workspaceID, versionID uuid.UUID) error

	CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error
	GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error)
	ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error)
	CancelWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) error
	// ClaimNextWorkflowRun atomically claims the oldest claimable run
	// (queued, delay-due, or stale-running) for the engine worker.
	ClaimNextWorkflowRun(ctx context.Context) (*domain.WorkflowRun, error)
	// UpdateWorkflowRunState persists engine progress: status, current
	// node, per-node results, and next-run wake time. The write is
	// CAS-guarded by attempt and a non-terminal current status so a
	// stale executor cannot overwrite a cancel or a newer claim.
	UpdateWorkflowRunState(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, currentNodeKey *string, results []domain.WorkflowNodeResult, nextRunAt *time.Time, expectedAttempt int) error
	// HeartbeatWorkflowRun refreshes started_at for a live claim so
	// the stale reclaim does not steal a run being executed.
	HeartbeatWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID, expectedAttempt int) error
	// RetryWorkflowRun requeues a failed run from its failed node,
	// resetting attempt/started_at and backfilling created_by.
	RetryWorkflowRun(ctx context.Context, workspaceID, id, userID uuid.UUID) error
	// ResumeWorkflowRunAfterApproval requeues a run parked on approval.
	ResumeWorkflowRunAfterApproval(ctx context.Context, workspaceID, id uuid.UUID) error
	// CreateWorkflowWithVersion inserts workflow and version in one tx.
	CreateWorkflowWithVersion(ctx context.Context, w *domain.Workflow, v *domain.WorkflowVersion) error
	// PublishWorkflowAtomic publishes a version (CAS on definition
	// hash) and mirrors workflow status in one tx.
	PublishWorkflowAtomic(ctx context.Context, workspaceID, versionID, workflowID uuid.UUID, expectedHash string) error
	// GetWorkflowAny returns a workflow including archived rows.
	GetWorkflowAny(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error)
}
