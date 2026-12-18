package ports

import (
	"context"
	"time"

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
	ApprovalID    *uuid.UUID
	Attempt       *int
	ResultSummary *string
	ErrorCode     *string
	MarkStarted   bool
	MarkFinished  bool
	// ClearTask unlinks task/run/approval and clears started/finished so
	// a retry attempt starts from a clean slate.
	ClearTask bool
	// BranchResult records a condition step outcome.
	BranchResult *bool
	// Iteration sets the QA-loop iteration counter.
	Iteration *int
	// NextAttemptAt schedules the earliest retry time (backoff gate);
	// ClearNextAttempt removes a previously scheduled gate.
	NextAttemptAt      *time.Time
	ClearNextAttempt   bool
	LastBackoffSeconds *int
	// ResetForLoop returns a succeeded step to pending for another QA
	// iteration: clears task/result/branch and bumps iteration.
	ResetForLoop bool
}

// WorkflowTriggerUpdate replaces a workflow's trigger configuration.
// WebhookSecretHash/Hint are written only when SetWebhookSecret is true;
// clearing happens by switching the trigger type away from webhook.
type WorkflowTriggerUpdate struct {
	TriggerType             domain.WorkflowTriggerType
	ScheduleKind            *string
	ScheduleTime            *string
	ScheduleIntervalMinutes *int
	ScheduleTimezone        string
	NextRunAt               *time.Time
	SetWebhookSecret        bool
	WebhookSecretHash       *string
	WebhookSecretHint       *string
	// GitHub trigger fields. GitHubSecretRefID/Hint are written only
	// when SetGitHubSecret is true; switching away from github clears.
	GitHubEvents      []string
	SetGitHubSecret   bool
	GitHubSecretRefID *uuid.UUID
	GitHubSecretHint  *string
}

// WorkflowStepPosition is one canvas node position update.
type WorkflowStepPosition struct {
	StepKey string
	PosX    float64
	PosY    float64
}

// WorkflowRunMetrics carries the real per-step token usage and MCP tool
// invocations derived from task_runs/tool_invocations of one run.
type WorkflowRunMetrics struct {
	// TokensByStep sums provider-reported tokens per step key. Steps
	// whose provider reported no token counts are absent (not zero).
	TokensByStep map[string]int64
	ToolCalls    []domain.WorkflowToolCall
}

// LatestWorkflowStepResult is the most recent succeeded result of one
// step across a workflow's runs (pin-from-last-run + partial execution).
type LatestWorkflowStepResult struct {
	StepKey      string
	Result       string
	BranchResult *bool
	RunID        uuid.UUID
	FinishedAt   *time.Time
}

// WorkflowRepository persists workflow definitions, runs, and run steps (M6).
type WorkflowRepository interface {
	CreateWorkflow(ctx context.Context, w *domain.Workflow) error
	GetWorkflow(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Workflow, error)
	GetWorkflowBySlug(ctx context.Context, workspaceID uuid.UUID, slug string) (*domain.Workflow, error)
	// GetWorkflowByID loads a workflow without a workspace scope; used by
	// the public webhook endpoint and the schedule scheduler only.
	GetWorkflowByID(ctx context.Context, id uuid.UUID) (*domain.Workflow, error)
	ListWorkflowsPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.Workflow], error)
	// UpdateWorkflow replaces metadata and the full step list atomically,
	// bumps the version, and snapshots a revision.
	UpdateWorkflow(ctx context.Context, w *domain.Workflow) error
	SetWorkflowStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowStatus) error
	// PublishWorkflow snapshots the draft as the live definition.
	PublishWorkflow(ctx context.Context, w *domain.Workflow) error
	// RestoreWorkflowLiveState writes draft version + published snapshot
	// exactly (backup DR restore of draft-vs-live state).
	RestoreWorkflowLiveState(ctx context.Context, workspaceID, workflowID uuid.UUID, version int, publishedVersion *int, publishedName *string, publishedSteps []domain.WorkflowStep) error
	UpdateWorkflowTrigger(ctx context.Context, workspaceID, id uuid.UUID, up WorkflowTriggerUpdate) error
	// UpdateWorkflowStepPositions persists canvas positions without
	// bumping the workflow version or snapshotting a revision.
	UpdateWorkflowStepPositions(ctx context.Context, workspaceID, id uuid.UUID, positions []WorkflowStepPosition) error
	// ListDueScheduledWorkflows returns published schedule workflows whose
	// next_run_at has passed, oldest first.
	ListDueScheduledWorkflows(ctx context.Context, now time.Time, limit int) ([]domain.Workflow, error)
	// ClaimScheduledWorkflow advances next_run_at only if it still equals
	// expected, so two scheduler ticks never fire the same slot twice.
	ClaimScheduledWorkflow(ctx context.Context, id uuid.UUID, expected, next time.Time) (bool, error)
	ListWorkflowRevisions(ctx context.Context, workspaceID, workflowID uuid.UUID, limit int) ([]domain.WorkflowRevision, error)

	CreateWorkflowRun(ctx context.Context, r *domain.WorkflowRun) error
	// CreateWorkflowRunRetry inserts a retry run (RetryOfID set) only if
	// no retry of that run exists yet, atomically under an advisory
	// lock keyed by the original run; ErrConflict when already retried.
	CreateWorkflowRunRetry(ctx context.Context, r *domain.WorkflowRun) error
	GetWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.WorkflowRun, error)
	GetWorkflowRunByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.WorkflowRun, error)
	ListWorkflowRunsPaged(ctx context.Context, workspaceID, workflowID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.WorkflowRun], error)
	// ListActiveWorkflowRuns returns queued/running runs across workspaces
	// for the reconciler, oldest first.
	ListActiveWorkflowRuns(ctx context.Context, limit int) ([]domain.WorkflowRun, error)
	UpdateWorkflowRun(ctx context.Context, workspaceID, id uuid.UUID, status domain.WorkflowRunStatus, errorCode *string) error
	UpdateWorkflowRunStep(ctx context.Context, workspaceID, stepID uuid.UUID, up WorkflowRunStepUpdate) error
	// LinkTaskRunWorkflow stamps task_runs.workflow_run_id for traceability.
	LinkTaskRunWorkflow(ctx context.Context, workspaceID, taskRunID, workflowRunID uuid.UUID) error
	// WorkflowRunMetrics derives token/tool-call metrics for one run.
	WorkflowRunMetrics(ctx context.Context, workspaceID, runID uuid.UUID) (*WorkflowRunMetrics, error)

	// ReplaceWorkflowStickyNotes replaces the canvas sticky notes of one
	// workflow atomically (no version bump, like canvas positions).
	ReplaceWorkflowStickyNotes(ctx context.Context, workspaceID, workflowID uuid.UUID, notes []domain.WorkflowStickyNote) error
	// UpsertWorkflowPinnedData creates or replaces the pin for one step.
	UpsertWorkflowPinnedData(ctx context.Context, pin *domain.WorkflowPinnedData) error
	// DeleteWorkflowPinnedData removes one step's pin; ErrNotFound when absent.
	DeleteWorkflowPinnedData(ctx context.Context, workspaceID, workflowID uuid.UUID, stepKey string) error
	// LatestWorkflowStepResults returns, per step key, the newest
	// succeeded result across the workflow's runs.
	LatestWorkflowStepResults(ctx context.Context, workspaceID, workflowID uuid.UUID) (map[string]LatestWorkflowStepResult, error)
}
