package domain

import (
	"sort"
	"time"

	"github.com/google/uuid"
)

// WorkflowStatus is the lifecycle of a workflow definition (M6). Only a
// published workflow can be run; archived is terminal for the definition
// (existing runs stay inspectable).
type WorkflowStatus string

const (
	WorkflowDraft     WorkflowStatus = "draft"
	WorkflowPublished WorkflowStatus = "published"
	WorkflowArchived  WorkflowStatus = "archived"
)

// WorkflowTriggerType is how a published workflow starts besides the
// manual run button: a simple in-process schedule or a secret webhook.
type WorkflowTriggerType string

const (
	WorkflowTriggerManual   WorkflowTriggerType = "manual"
	WorkflowTriggerSchedule WorkflowTriggerType = "schedule"
	WorkflowTriggerWebhook  WorkflowTriggerType = "webhook"
	WorkflowTriggerGitHub   WorkflowTriggerType = "github"
)

// WorkflowStepKind distinguishes an agent step from a human approval gate.
// Approval steps pause the run on a real approvals row until decided.
type WorkflowStepKind string

const (
	WorkflowStepAgent     WorkflowStepKind = "agent"
	WorkflowStepApproval  WorkflowStepKind = "approval"
	WorkflowStepMCP       WorkflowStepKind = "mcp"
	WorkflowStepAdapter   WorkflowStepKind = "adapter"
	WorkflowStepCondition WorkflowStepKind = "condition"
)

// WorkflowOnError is the per-step failure policy: stop fails the run,
// continue marks the step failed but lets dependents proceed.
type WorkflowOnError string

const (
	WorkflowOnErrorStop     WorkflowOnError = "stop"
	WorkflowOnErrorContinue WorkflowOnError = "continue"
	// WorkflowOnErrorEscalate routes a terminally failed step to its
	// escalation step instead of failing the run outright.
	WorkflowOnErrorEscalate WorkflowOnError = "escalate"
)

// Workflow is a named, ordered multi-step agent flow in a workspace.
type Workflow struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Slug        string
	Name        string
	Description *string
	Status      WorkflowStatus
	CreatedBy   *uuid.UUID
	ArchivedAt  *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Steps       []WorkflowStep
	RunCount    int
	LastRunAt   *time.Time
	// Aggregates over workflow_runs for the list screen. SuccessRate is
	// derived from finished (succeeded+failed) runs only; nil when none.
	RunsSucceeded int
	RunsFailed    int
	LastRunStatus *string
	Version       int
	// Trigger configuration. WebhookSecretHash never leaves the server;
	// the hint (last 4 chars) is the only displayable trace.
	TriggerType             WorkflowTriggerType
	ScheduleKind            *string // daily | interval
	ScheduleTime            *string // HH:MM for daily
	ScheduleIntervalMinutes *int
	ScheduleTimezone        string
	NextRunAt               *time.Time
	LastTriggeredAt         *time.Time
	WebhookSecretHash       *string
	WebhookSecretHint       *string
	// GitHub trigger: event filter ("issues.opened", "push", ...) and the
	// HMAC secret envelope-encrypted in the vault (secret_references).
	// Only the hint is displayable; the plaintext never leaves the server.
	GitHubEvents      []string
	GitHubSecretRefID *uuid.UUID
	GitHubSecretHint  *string
	// Canvas annotations and pinned node data (n8n parity). Loaded with
	// the workflow definition; empty slices when none exist.
	StickyNotes []WorkflowStickyNote
	PinnedData  []WorkflowPinnedData
	// Published snapshot (draft-vs-live): the definition trigger/manual
	// runs execute. Editing a published workflow changes Steps (the
	// draft) only; PublishedSteps changes on (re-)publish.
	PublishedVersion *int
	PublishedName    *string
	PublishedSteps   []WorkflowStep
}

// HasUnpublishedChanges reports whether the draft differs from the live
// published snapshot (edited after publish, not yet re-published).
func (w *Workflow) HasUnpublishedChanges() bool {
	return w.Status == WorkflowPublished &&
		(w.PublishedVersion == nil || *w.PublishedVersion != w.Version)
}

// LiveSteps returns the steps a trigger/manual run must execute: the
// published snapshot when present, else the current steps (legacy rows
// published before snapshots existed).
func (w *Workflow) LiveSteps() []WorkflowStep {
	if len(w.PublishedSteps) > 0 {
		return w.PublishedSteps
	}
	return w.Steps
}

// WorkflowStickyNote is a free-text note pinned to the builder canvas.
type WorkflowStickyNote struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	WorkflowID  uuid.UUID
	Text        string
	Color       string // kuning | hijau | biru | pink | ungu | abu
	PosX        float64
	PosY        float64
	Width       float64
	Height      float64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WorkflowPinnedData is pinned output for one step: while a pin exists,
// manual/test/partial runs substitute this data instead of executing the
// step (n8n pin data). Production trigger runs (webhook/schedule/github)
// ignore pins so a stale pin never skips a gate or node silently.
// Data is arbitrary JSON (string, object, array, number, bool).
type WorkflowPinnedData struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	WorkflowID  uuid.UUID
	StepKey     string
	Data        any
	Source      string // manual | last_run
	SourceRunID *uuid.UUID
	CreatedBy   *uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SuccessRatePercent returns succeeded/(succeeded+failed)*100, or nil
// when no run has finished yet (never a fabricated number).
func (w *Workflow) SuccessRatePercent() *float64 {
	finished := w.RunsSucceeded + w.RunsFailed
	if finished == 0 {
		return nil
	}
	rate := float64(w.RunsSucceeded) / float64(finished) * 100
	return &rate
}

// WorkflowRevision is one saved definition snapshot (builder history).
type WorkflowRevision struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	WorkflowID  uuid.UUID
	Version     int
	Name        string
	StepCount   int
	CreatedBy   *uuid.UUID
	CreatedAt   time.Time
}

// WorkflowStep is one step of a workflow definition. DependsOn lists step
// keys that must succeed before this step runs; every ready step is
// submitted (fan-out branches run as concurrent tasks), position breaks
// ties for display and previous_result resolution.
type WorkflowStep struct {
	ID             uuid.UUID        `json:"id"`
	WorkspaceID    uuid.UUID        `json:"workspace_id"`
	WorkflowID     uuid.UUID        `json:"workflow_id"`
	StepKey        string           `json:"step_key"`
	Position       int              `json:"position"`
	Name           string           `json:"name"`
	Kind           WorkflowStepKind `json:"kind"`
	AgentID        *uuid.UUID       `json:"agent_id,omitempty"` // nil for approval gates
	AgentName      string           `json:"agent_name,omitempty"`
	AccountLabel   string           `json:"account_label,omitempty"` // primary bound account, display only
	PromptTemplate string           `json:"prompt_template"`
	DependsOn      []string         `json:"depends_on"`
	TimeoutSeconds int              `json:"timeout_seconds"` // 0 = no timeout
	MaxRetry       int              `json:"max_retry"`       // extra attempts after the first failure
	OnError        WorkflowOnError  `json:"on_error"`
	OutputArtifact *string          `json:"output_artifact,omitempty"`
	// Config carries kind-specific settings: mcp/adapter target server +
	// tool + argument/payload templates, condition expression + loop,
	// branch membership (branch_of/branch) for any step.
	Config map[string]any `json:"config,omitempty"`
	// Canvas position in the visual builder; 0,0 means auto-layout.
	PosX float64 `json:"pos_x,omitempty"`
	PosY float64 `json:"pos_y,omitempty"`
	// RetryBackoffSeconds is the base delay before a retry attempt; the
	// actual delay doubles per attempt (capped). 0 = immediate retry.
	RetryBackoffSeconds int `json:"retry_backoff_seconds,omitempty"`
	// EscalateTo is the step key that runs when this step fails after
	// retries with OnError=escalate.
	EscalateTo *string   `json:"escalate_to,omitempty"`
	CreatedAt  time.Time `json:"created_at,omitempty"`
	UpdatedAt  time.Time `json:"updated_at,omitempty"`
}

// WorkflowRunStatus is the lifecycle of one workflow execution.
type WorkflowRunStatus string

const (
	WorkflowRunQueued    WorkflowRunStatus = "queued"
	WorkflowRunRunning   WorkflowRunStatus = "running"
	WorkflowRunSucceeded WorkflowRunStatus = "succeeded"
	WorkflowRunFailed    WorkflowRunStatus = "failed"
	WorkflowRunCancelled WorkflowRunStatus = "cancelled"
)

func (s WorkflowRunStatus) IsTerminal() bool {
	return s == WorkflowRunSucceeded || s == WorkflowRunFailed || s == WorkflowRunCancelled
}

// WorkflowRun is one execution of a workflow with its step snapshot.
type WorkflowRun struct {
	ID            uuid.UUID
	WorkspaceID   uuid.UUID
	WorkflowID    uuid.UUID
	WorkflowName  string
	Status        WorkflowRunStatus
	TriggerSource string // manual | schedule | webhook | test | github | partial
	// PartialFromStepKey is set for partial executions ("jalankan dari
	// sini"): only that step and its downstream executed; upstream steps
	// reused pinned data or the latest run's results.
	PartialFromStepKey *string
	// IdempotencyKey dedupes run submission (webhook/GitHub delivery id
	// or client Idempotency-Key); nil for ordinary submissions.
	IdempotencyKey *string
	Input          map[string]any
	ErrorCode      *string
	RetryOfID      *uuid.UUID
	CreatedBy      *uuid.UUID
	StartedAt      *time.Time
	FinishedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Steps          []WorkflowRunStep
}

// WorkflowRunStepStatus is the lifecycle of one step inside a run.
type WorkflowRunStepStatus string

const (
	WorkflowStepPending   WorkflowRunStepStatus = "pending"
	WorkflowStepRunning   WorkflowRunStepStatus = "running"
	WorkflowStepSucceeded WorkflowRunStepStatus = "succeeded"
	WorkflowStepFailed    WorkflowRunStepStatus = "failed"
	WorkflowStepSkipped   WorkflowRunStepStatus = "skipped"
	WorkflowStepCancelled WorkflowRunStepStatus = "cancelled"
)

// WorkflowRunStep snapshots a definition step at run start and tracks the
// task/run that executes it.
type WorkflowRunStep struct {
	ID                  uuid.UUID
	WorkspaceID         uuid.UUID
	WorkflowRunID       uuid.UUID
	StepKey             string
	Position            int
	Name                string
	Kind                WorkflowStepKind
	AgentID             *uuid.UUID
	AgentName           string
	AccountLabel        string
	PromptTemplate      string
	DependsOn           []string
	TimeoutSeconds      int
	MaxRetry            int
	OnError             WorkflowOnError
	OutputArtifact      *string
	Config              map[string]any
	RetryBackoffSeconds int
	EscalateTo          *string
	Status              WorkflowRunStepStatus
	Attempt             int
	// DataSource records where this step's result came from when it did
	// not execute in this run: "pinned" (pinned data substituted) or
	// "reused" (partial execution carried the latest run's result).
	// Empty means the step executed (or has not run yet).
	DataSource string
	// BranchResult is the evaluated outcome of a condition step.
	BranchResult *bool
	// Iteration counts QA-loop repeats of this step.
	Iteration int
	// NextAttemptAt gates a retry behind its backoff delay;
	// LastBackoffSeconds records the delay that was applied.
	NextAttemptAt      *time.Time
	LastBackoffSeconds int
	ApprovalID         *uuid.UUID
	TaskID             *uuid.UUID
	TaskRunID          *uuid.UUID
	ResultSummary      *string
	ErrorCode          *string
	StartedAt          *time.Time
	FinishedAt         *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	// Metrics derived at read time from task_runs.usage and
	// tool_invocations. Tokens is nil unless a provider really reported
	// token counts; ToolCalls holds the real invocations of this step.
	Tokens    *int64
	ToolCalls []WorkflowToolCall
}

// WorkflowToolCall is one real MCP tool invocation linked to a run step
// through its task run.
type WorkflowToolCall struct {
	ID         uuid.UUID
	StepKey    string
	ToolName   string
	Status     string
	DurationMs *int64
	ErrorCode  *string
	Input      map[string]any
	CreatedAt  time.Time
	FinishedAt *time.Time
}

// TopoSortSteps validates the step DAG (unique keys, known dependencies, no
// self-dependency, acyclic) and returns steps in execution order: Kahn's
// algorithm with position as the stable tie-breaker.
func TopoSortSteps(steps []WorkflowStep) ([]WorkflowStep, error) {
	byKey := make(map[string]WorkflowStep, len(steps))
	for _, s := range steps {
		if _, dup := byKey[s.StepKey]; dup {
			return nil, ErrInvalidInput
		}
		byKey[s.StepKey] = s
	}
	indegree := make(map[string]int, len(steps))
	dependents := make(map[string][]string, len(steps))
	for _, s := range steps {
		seen := map[string]bool{}
		for _, dep := range s.DependsOn {
			if dep == s.StepKey || seen[dep] {
				return nil, ErrInvalidInput
			}
			seen[dep] = true
			if _, ok := byKey[dep]; !ok {
				return nil, ErrInvalidInput
			}
			indegree[s.StepKey]++
			dependents[dep] = append(dependents[dep], s.StepKey)
		}
	}
	ready := make([]WorkflowStep, 0, len(steps))
	for _, s := range steps {
		if indegree[s.StepKey] == 0 {
			ready = append(ready, s)
		}
	}
	out := make([]WorkflowStep, 0, len(steps))
	for len(ready) > 0 {
		sort.Slice(ready, func(i, j int) bool { return ready[i].Position < ready[j].Position })
		next := ready[0]
		ready = ready[1:]
		out = append(out, next)
		for _, depKey := range dependents[next.StepKey] {
			indegree[depKey]--
			if indegree[depKey] == 0 {
				ready = append(ready, byKey[depKey])
			}
		}
	}
	if len(out) != len(steps) {
		return nil, ErrInvalidInput // cycle
	}
	return out, nil
}
