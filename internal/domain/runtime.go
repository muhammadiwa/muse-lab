package domain

import (
	"time"

	"github.com/google/uuid"
)

// ExecutionMode is how a task's runs are orchestrated (S301).
type ExecutionMode string

const (
	ExecSingle           ExecutionMode = "single"
	ExecParallel         ExecutionMode = "parallel"
	ExecSequentialReview ExecutionMode = "sequential_review"
	ExecA2ARelay         ExecutionMode = "a2a_relay"
)

func (m ExecutionMode) IsValid() bool {
	switch m {
	case ExecSingle, ExecParallel, ExecSequentialReview, ExecA2ARelay:
		return true
	}
	return false
}

// TaskStatus is the lifecycle of a task (aggregate of its runs).
type TaskStatus string

const (
	TaskDraft           TaskStatus = "draft"
	TaskQueued          TaskStatus = "queued"
	TaskRunning         TaskStatus = "running"
	TaskWaitingApproval TaskStatus = "waiting_approval"
	TaskSucceeded       TaskStatus = "succeeded"
	TaskFailed          TaskStatus = "failed"
	TaskCancelled       TaskStatus = "cancelled"
)

func (s TaskStatus) IsTerminal() bool {
	return s == TaskSucceeded || s == TaskFailed || s == TaskCancelled
}

// Task is a durable unit of agent work submitted to a workspace.
type Task struct {
	ID              uuid.UUID
	WorkspaceID     uuid.UUID
	RoomID          *uuid.UUID
	Title           string
	Description     *string
	Input           map[string]any
	CreatedBy       *uuid.UUID
	AssignedAgentID *uuid.UUID
	Priority        int
	Status          TaskStatus
	ExecutionMode   ExecutionMode
	IdempotencyKey  *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time
}

// RunStatus is the lifecycle of one execution attempt of a task.
type RunStatus string

const (
	RunQueued          RunStatus = "queued"
	RunValidating      RunStatus = "validating"
	RunRunning         RunStatus = "running"
	RunStreaming       RunStatus = "streaming"
	RunWaitingApproval RunStatus = "waiting_approval"
	RunSucceeded       RunStatus = "succeeded"
	RunFailed          RunStatus = "failed"
	RunCancelled       RunStatus = "cancelled"
)

func (s RunStatus) IsTerminal() bool {
	return s == RunSucceeded || s == RunFailed || s == RunCancelled
}

// CanTransition reports whether a run may move to next. Same-state is
// allowed (idempotent persists). Failed may return to queued only via
// lease reclaim of a non-terminal run, never from terminal failed.
func (s RunStatus) CanTransition(next RunStatus) bool {
	if s == next {
		return true
	}
	switch s {
	case RunQueued:
		return next == RunValidating || next == RunCancelled
	case RunValidating:
		return next == RunRunning || next == RunQueued || next == RunFailed || next == RunCancelled || next == RunWaitingApproval
	case RunRunning:
		return next == RunStreaming || next == RunQueued || next == RunFailed || next == RunCancelled || next == RunWaitingApproval
	case RunStreaming:
		return next == RunRunning || next == RunSucceeded || next == RunFailed || next == RunCancelled || next == RunWaitingApproval
	case RunWaitingApproval:
		return next == RunRunning || next == RunFailed || next == RunCancelled
	}
	return false
}

// TaskRun is one frozen-version execution of a task with lease recovery.
type TaskRun struct {
	ID                  uuid.UUID
	WorkspaceID         uuid.UUID
	TaskID              uuid.UUID
	AgentID             uuid.UUID
	AgentVersionID      uuid.UUID
	ParentRunID         *uuid.UUID
	WorkflowRunID       *uuid.UUID
	RunNo               int
	Status              RunStatus
	StartedAt           *time.Time
	FinishedAt          *time.Time
	LeaseOwner          *string
	LeaseExpiresAt      *time.Time
	Attempt             int
	InputSnapshot       map[string]any
	ResultSummary       *string
	ErrorCode           *string
	ErrorDetailRedacted *string
	ProviderRequestID   *string
	TraceID             uuid.UUID
	Usage               map[string]any
	IdempotencyKey      *string
	// AccountID is the account that actually executed (or last attempted)
	// this run, recorded by the worker; nil until first claimed (M8-B).
	AccountID           *uuid.UUID
	CancelRequestedAt   *time.Time
	CancelRequestedBy   *uuid.UUID
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// RunEvent is one append-only, per-run sequenced execution event.
type RunEvent struct {
	ID          int64
	WorkspaceID uuid.UUID
	RunID       uuid.UUID
	SequenceNo  int64
	EventType   string
	Payload     map[string]any
	CreatedAt   time.Time
}

// AgentRunMetrics aggregates run outcomes for one agent (EP-08 detail
// view; read model over task_runs, no separate counters table).
type AgentRunMetrics struct {
	TotalRuns  int
	ByStatus   map[string]int
	TasksCount int
	LastRunAt  *time.Time
}

// OutboxEvent is a durable publisher row written in the same transaction
// as the aggregate state change it describes.
type OutboxEvent struct {
	ID            int64
	AggregateType string
	AggregateID   uuid.UUID
	EventType     string
	Payload       map[string]any
	Status        string
	AvailableAt   time.Time
	LockedUntil   *time.Time
	Attempts      int
	PublishedAt   *time.Time
	CreatedAt     time.Time
}
