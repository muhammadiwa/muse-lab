package domain

import (
	"time"

	"github.com/google/uuid"
)

// WorkflowStatus is the lifecycle state of a workflow row.
type WorkflowStatus string

const (
	WorkflowDraft     WorkflowStatus = "draft"
	WorkflowPublished WorkflowStatus = "published"
	WorkflowPaused    WorkflowStatus = "paused"
	WorkflowArchived  WorkflowStatus = "archived"
)

func (s WorkflowStatus) IsValid() bool {
	switch s {
	case WorkflowDraft, WorkflowPublished, WorkflowPaused, WorkflowArchived:
		return true
	}
	return false
}

// WorkflowRunStatus is the lifecycle state of one workflow run.
type WorkflowRunStatus string

const (
	WorkflowRunQueued            WorkflowRunStatus = "queued"
	WorkflowRunRunning           WorkflowRunStatus = "running"
	WorkflowRunWaitingApproval   WorkflowRunStatus = "waiting_approval"
	WorkflowRunSucceeded         WorkflowRunStatus = "succeeded"
	WorkflowRunFailed            WorkflowRunStatus = "failed"
	WorkflowRunCancelled         WorkflowRunStatus = "cancelled"
)

// WorkflowNodeType enumerates the node types a definition may use
// (FINAL_DATABASE_DESIGN 2.9 workflow_nodes check).
type WorkflowNodeType string

const (
	WorkflowNodeStart      WorkflowNodeType = "start"
	WorkflowNodeAgentTask  WorkflowNodeType = "agent_task"
	WorkflowNodeMCPTool    WorkflowNodeType = "mcp_tool"
	WorkflowNodeCondition  WorkflowNodeType = "condition"
	WorkflowNodeApproval   WorkflowNodeType = "approval"
	WorkflowNodeDelay      WorkflowNodeType = "delay"
	WorkflowNodeTransform  WorkflowNodeType = "transform"
	WorkflowNodeNotify     WorkflowNodeType = "notify"
	WorkflowNodeEnd        WorkflowNodeType = "end"
)

func (t WorkflowNodeType) IsValid() bool {
	switch t {
	case WorkflowNodeStart, WorkflowNodeAgentTask, WorkflowNodeMCPTool,
		WorkflowNodeCondition, WorkflowNodeApproval, WorkflowNodeDelay,
		WorkflowNodeTransform, WorkflowNodeNotify, WorkflowNodeEnd:
		return true
	}
	return false
}

// Workflow is one automation definition owned by a workspace. Versions
// carry the actual graph; status mirrors the published state.
type Workflow struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Name        string
	Description *string
	Status      WorkflowStatus
	CreatedBy   *uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

// WorkflowDefinition is the JSONB graph stored on a version: nodes keyed
// by stable client keys plus edges between those keys.
type WorkflowDefinition struct {
	Nodes []WorkflowNodeDef `json:"nodes"`
	Edges []WorkflowEdgeDef `json:"edges"`
}

type WorkflowNodeDef struct {
	Key    string          `json:"key"`
	Type   string          `json:"type"`
	Config map[string]any  `json:"config"`
}

type WorkflowEdgeDef struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// WorkflowVersion is one immutable snapshot of a workflow definition.
// published_at is set exactly once, when the version goes live.
type WorkflowVersion struct {
	ID         uuid.UUID
	WorkspaceID uuid.UUID
	WorkflowID uuid.UUID
	VersionNo  int
	Definition WorkflowDefinition
	DefinitionHash string
	PublishedAt *time.Time
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
}

// WorkflowRun is one queued/executed run of a published version. Node
// execution is performed by the workflow engine; until it claims a run,
// the run stays queued, which the API reports honestly.
type WorkflowRun struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	WorkflowID  uuid.UUID
	VersionID   uuid.UUID
	Status      WorkflowRunStatus
	TriggerType string
	StartedAt   *time.Time
	FinishedAt  *time.Time
	TraceID     uuid.UUID
	CreatedAt   time.Time
}

// DefaultWorkflowDefinition is the start -> end skeleton every new
// workflow starts from.
func DefaultWorkflowDefinition() WorkflowDefinition {
	return WorkflowDefinition{
		Nodes: []WorkflowNodeDef{
			{Key: "start", Type: string(WorkflowNodeStart), Config: map[string]any{}},
			{Key: "end", Type: string(WorkflowNodeEnd), Config: map[string]any{}},
		},
		Edges: []WorkflowEdgeDef{{Source: "start", Target: "end"}},
	}
}
