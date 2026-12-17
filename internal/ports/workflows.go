package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// WorkflowRunStepUpdate carries the fields a step transition may set.
// Nil pointers leave stored values unchanged, except ClearTask which
// explicitly unlinks the executing task/run (retry reset).
type WorkflowRunStepUpdate struct {
	Status        domain.WorkflowRunStepStatus
	TaskID        *uuid.UUID
	TaskRunID     *uuid.UUID
	ResultSummary *string
	ErrorCode     *string
	MarkStarted   bool
	MarkFinished  bool
}

// WorkflowRepository persists workflow definitions, runs, and run steps (M6).
type WorkflowRepository interface {
	CreateWorkflow(ctx context.Context, w *domain.Workflow) error
	GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error)
	GetWorkflowBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*domain.Workflow, error)
	ListWorkflowsPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error)
	// UpdateWorkflow replaces metadata and the full step list atomically.
	UpdateWorkflow(ctx context.Context, w *domain.Workflow) error
	SetWorkflowStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowStatus) error

	CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error
	GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error)
	ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error)
	// ListActiveWorkflowRuns returns queued/running runs across workspaces
	// for the reconciler, oldest first.
	ListActiveWorkflowRuns(ctx context.Context, limit int) ([]domain.WorkflowRun, error)
	UpdateWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, errorCode *string) error
	UpdateWorkflowRunStep(ctx context.Context, workspaceID, stepID uuid.UUID, up WorkflowRunStepUpdate) error
	// LinkTaskRunWorkflow stamps task_runs.workflow_run_id for traceability.
	LinkTaskRunWorkflow(ctx context.Context, workspaceID, taskRunID, workflowRunID uuid.UUID) error
}
