package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// RunTransition carries the fields a run state change may set. Nil pointer
// fields leave the stored value unchanged.
type RunTransition struct {
	Status              domain.RunStatus
	ErrorCode           *string
	ErrorDetailRedacted *string
	ResultSummary       *string
	Usage               map[string]any
	InputSnapshot       map[string]any
	ProviderRequestID   *string
}

// RuntimeRepository persists tasks, runs, run events, and the outbox (EP-03).
type RuntimeRepository interface {
	// CreateTaskWithRun inserts a task and its first run atomically.
	// Idempotency unique violations surface as domain.ErrConflict.
	CreateTaskWithRun(ctx context.Context, t *domain.Task, r *domain.TaskRun) error
	GetTask(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Task, error)
	GetTaskByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.Task, error)

	// CreateRun inserts the next run of a task and re-queues the task in
	// the same transaction. Unique violations surface as ErrConflict.
	CreateRun(ctx context.Context, r *domain.TaskRun) error
	GetRun(ctx context.Context, workspaceID, id uuid.UUID) (*domain.TaskRun, error)
	GetRunByIdempotencyKey(ctx context.Context, workspaceID uuid.UUID, key string) (*domain.TaskRun, error)
	ListRunsByTask(ctx context.Context, workspaceID, taskID uuid.UUID) ([]domain.TaskRun, error)
	ListRunsByTaskPaged(ctx context.Context, workspaceID, taskID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.TaskRun], error)

	// ClaimRun atomically leases the oldest claimable run (queued, or a
	// non-terminal run whose lease expired or was released) to owner.
	// Returns domain.ErrNotFound when nothing is claimable.
	ClaimRun(ctx context.Context, owner string, leaseTTL time.Duration) (*domain.TaskRun, error)
	// HeartbeatRun extends the lease; ErrConflict when the lease is lost.
	HeartbeatRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string, leaseTTL time.Duration) error
	// ReleaseRunLease clears the lease without changing run status, making
	// a running run immediately reclaimable after a worker stop.
	ReleaseRunLease(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error
	// RequeueRun returns a leased run to queued and clears the lease.
	RequeueRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error
	// TransitionRun applies a state change guarded by lease owner, syncs the
	// parent task status, and appends the outbox row — all in one tx.
	TransitionRun(ctx context.Context, workspaceID, runID uuid.UUID, owner string, tr RunTransition) error
	// CountRunningRunsForAgent counts non-terminal leased runs of an agent,
	// excluding excludeRunID (the caller's own run).
	CountRunningRunsForAgent(ctx context.Context, workspaceID, agentID, excludeRunID uuid.UUID) (int, error)

	// AppendRunEvent persists one sequenced event. inserted=false when the
	// (run_id, sequence_no) pair already exists (resume dedupe).
	AppendRunEvent(ctx context.Context, workspaceID, runID uuid.UUID, sequenceNo int64, eventType string, payload map[string]any) (bool, error)
	ListRunEvents(ctx context.Context, workspaceID, runID uuid.UUID) ([]domain.RunEvent, error)
	// ListRunEventsAfter returns events with sequence_no greater than after,
	// in sequence order (replay cursor, S401/QA-020).
	ListRunEventsAfter(ctx context.Context, workspaceID, runID uuid.UUID, after int64) ([]domain.RunEvent, error)

	// Agent-scoped read models for the agent detail view (EP-08).
	ListTasksByAgent(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]domain.Task, error)
	ListTasksByAgentPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Task], error)
	ListAgentRunEvents(ctx context.Context, workspaceID, agentID uuid.UUID, limit int) ([]domain.RunEvent, error)
	ListAgentRunEventsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.RunEvent], error)
	AgentRunMetrics(ctx context.Context, workspaceID, agentID uuid.UUID) (*domain.AgentRunMetrics, error)

	// SetRunAccount records the account actually executing the run (M8-B
	// failover + approval sentinel), guarded by lease owner.
	SetRunAccount(ctx context.Context, workspaceID, runID uuid.UUID, owner string, accountID uuid.UUID) error

	// ParkRunForApproval moves a leased run to waiting_approval and
	// releases its lease so no worker claims it while approval is pending.
	ParkRunForApproval(ctx context.Context, workspaceID, runID uuid.UUID, owner string) error
	// ResumeRunFromApproval returns a waiting_approval run to queued.
	ResumeRunFromApproval(ctx context.Context, workspaceID, runID uuid.UUID) error
	// CancelWaitingRun terminally cancels a waiting_approval run.
	CancelWaitingRun(ctx context.Context, workspaceID, runID uuid.UUID) error

	// RequestCancel persists a cancellation request idempotently; the
	// executing worker observes it and ends the run cancelled (S403).
	RequestCancel(ctx context.Context, workspaceID, runID, userID uuid.UUID) (*domain.TaskRun, error)
	// CancelQueuedRun terminally cancels a still-queued run in one tx
	// (task sync + outbox). ErrConflict when the run is no longer queued.
	CancelQueuedRun(ctx context.Context, workspaceID, runID uuid.UUID) error

	// DrainOutbox marks due pending outbox rows published and purges
	// published/failed rows older than retention. The outbox is a
	// transactional audit log of run transitions, not the work queue:
	// the real queue is the claim lease on task_runs (ClaimRun).
	DrainOutbox(ctx context.Context, retention time.Duration) (published, purged int64, err error)
}
