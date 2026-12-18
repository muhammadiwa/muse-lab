package domain

import (
	"time"

	"github.com/google/uuid"
)

// RiskLevel grades an approval or tool by blast radius.
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

func (r RiskLevel) IsValid() bool {
	switch r {
	case RiskLow, RiskMedium, RiskHigh, RiskCritical:
		return true
	}
	return false
}

// Approval requires approval before execution proceeds (S501).
type ApprovalStatus string

const (
	ApprovalPending   ApprovalStatus = "pending"
	ApprovalApproved  ApprovalStatus = "approved"
	ApprovalRejected  ApprovalStatus = "rejected"
	ApprovalExpired   ApprovalStatus = "expired"
	ApprovalCancelled ApprovalStatus = "cancelled"
)

type ApprovalResourceType string

const (
	ApprovalResourceRun            ApprovalResourceType = "run"
	ApprovalResourceToolInvocation ApprovalResourceType = "tool_invocation"
	ApprovalResourceWorkflowRun    ApprovalResourceType = "workflow_run"
)

type Approval struct {
	ID                 uuid.UUID
	WorkspaceID        uuid.UUID
	ResourceType       ApprovalResourceType
	ResourceID         uuid.UUID
	RequestedByAgentID *uuid.UUID
	ActionSummary      string
	RiskLevel          RiskLevel
	Status             ApprovalStatus
	DecidedBy          *uuid.UUID
	DecisionNote       *string
	ExpiresAt          *time.Time
	CreatedAt          time.Time
	DecidedAt          *time.Time
	UpdatedAt          time.Time
}

// MCPServer is an external tool server registered in a workspace (S502).
type MCPServerStatus string

const (
	MCPServerDraft     MCPServerStatus = "draft"
	MCPServerConnected MCPServerStatus = "connected"
	MCPServerDegraded  MCPServerStatus = "degraded"
	MCPServerDisabled  MCPServerStatus = "disabled"
	MCPServerError     MCPServerStatus = "error"
)

type MCPTransport string

const (
	MCPTransportHTTP           MCPTransport = "http"
	MCPTransportSSE            MCPTransport = "sse"
	MCPTransportStreamableHTTP MCPTransport = "streamable_http"
	MCPTransportStdio          MCPTransport = "stdio"
)

func (t MCPTransport) IsValid() bool {
	switch t {
	case MCPTransportHTTP, MCPTransportSSE, MCPTransportStreamableHTTP, MCPTransportStdio:
		return true
	}
	return false
}

type MCPServer struct {
	ID             uuid.UUID
	WorkspaceID    uuid.UUID
	Name           string
	Transport      MCPTransport
	Endpoint       *string
	SecretRefID    *uuid.UUID
	Status         MCPServerStatus
	TimeoutMs      int
	EgressPolicy   map[string]any
	LastProbeAt    *time.Time
	LastProbeError *string
	CreatedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ArchivedAt     *time.Time
}

// MCPTool is one tool offered by an MCP server. Enabled defaults to
// false: catalog presence alone never grants execution (deny-by-default).
type MCPTool struct {
	ID           uuid.UUID
	WorkspaceID  uuid.UUID
	ServerID     uuid.UUID
	ToolName     string
	Description  *string
	InputSchema  map[string]any
	OutputSchema map[string]any
	Enabled      bool
	RiskLevel    RiskLevel
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ToolBindingInfo joins one tool binding with its agent and version for
// the MCP detail page. IsActiveVersion marks the agent's current version.
type ToolBindingInfo struct {
	AgentID         uuid.UUID
	AgentName       string
	AgentVersionID  uuid.UUID
	VersionNo       int
	IsActiveVersion bool
	Binding         AgentToolBinding
}

// ApprovalMode decides whether a bound tool call needs approval first.
// auto means approval is required only for high-risk tools.
type ApprovalMode string

const (
	ApprovalModeNever  ApprovalMode = "never"
	ApprovalModeAuto   ApprovalMode = "auto"
	ApprovalModeAlways ApprovalMode = "always"
)

func (m ApprovalMode) IsValid() bool {
	switch m {
	case ApprovalModeNever, ApprovalModeAuto, ApprovalModeAlways:
		return true
	}
	return false
}

// RequiresApproval resolves the effective gate for one call: always
// gates; auto gates only high/critical risk tools; never never gates.
func (m ApprovalMode) RequiresApproval(toolRisk RiskLevel) bool {
	switch m {
	case ApprovalModeAlways:
		return true
	case ApprovalModeAuto:
		return toolRisk == RiskHigh || toolRisk == RiskCritical
	}
	return false
}

// AgentToolBinding binds one catalog tool to one immutable agent version.
type AgentToolBinding struct {
	WorkspaceID    uuid.UUID
	AgentVersionID uuid.UUID
	ToolID         uuid.UUID
	Enabled        bool
	ApprovalMode   ApprovalMode
	Limits         map[string]any
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ToolInvocationStatus string

const (
	InvocationPending   ToolInvocationStatus = "pending"
	InvocationApproved  ToolInvocationStatus = "approved"
	InvocationRunning   ToolInvocationStatus = "running"
	InvocationSucceeded ToolInvocationStatus = "succeeded"
	InvocationFailed    ToolInvocationStatus = "failed"
	InvocationDenied    ToolInvocationStatus = "denied"
	InvocationTimedOut  ToolInvocationStatus = "timed_out"
)

// ToolInvocation is the durable record of one gateway tool call,
// including policy violations (denied calls are recorded, never silent).
type ToolInvocation struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	RunID       *uuid.UUID
	// AgentID is nil for manual tool tests run from the MCP detail page.
	AgentID        *uuid.UUID
	ToolID         *uuid.UUID
	ToolName       string
	ToolCallID     string
	Status         ToolInvocationStatus
	InputRedacted  map[string]any
	OutputRedacted map[string]any
	DurationMs     *int64
	ErrorCode      *string
	Violation      bool
	ApprovalID     *uuid.UUID
	// WorkflowRunStepID links invocations made by workflow MCP/adapter
	// nodes (no agent task run) to their run step.
	WorkflowRunStepID *uuid.UUID
	TraceID           uuid.UUID
	CreatedAt         time.Time
	FinishedAt        *time.Time
}
