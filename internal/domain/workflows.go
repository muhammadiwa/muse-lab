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
}

// WorkflowStep is one step of a workflow definition. DependsOn lists step
// keys that must succeed before this step runs; execution is sequential in
// topological order (position breaks ties), never parallel.
type WorkflowStep struct {
	ID             uuid.UUID
	WorkspaceID    uuid.UUID
	WorkflowID     uuid.UUID
	StepKey        string
	Position       int
	Name           string
	AgentID        uuid.UUID
	AgentName      string
	PromptTemplate string
	DependsOn      []string
	CreatedAt      time.Time
	UpdatedAt      time.Time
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
	ID           uuid.UUID
	WorkspaceID  uuid.UUID
	WorkflowID   uuid.UUID
	WorkflowName string
	Status       WorkflowRunStatus
	Input        map[string]any
	ErrorCode    *string
	RetryOfID    *uuid.UUID
	CreatedBy    *uuid.UUID
	StartedAt    *time.Time
	FinishedAt   *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Steps        []WorkflowRunStep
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
	ID             uuid.UUID
	WorkspaceID    uuid.UUID
	WorkflowRunID  uuid.UUID
	StepKey        string
	Position       int
	Name           string
	AgentID        uuid.UUID
	AgentName      string
	PromptTemplate string
	DependsOn      []string
	Status         WorkflowRunStepStatus
	TaskID         *uuid.UUID
	TaskRunID      *uuid.UUID
	ResultSummary  *string
	ErrorCode      *string
	StartedAt      *time.Time
	FinishedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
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
