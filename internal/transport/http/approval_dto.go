package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type decideApprovalRequest struct {
	Decision string  `json:"decision"`
	Note     *string `json:"note,omitempty"`
}

type approvalResponse struct {
	ID                 uuid.UUID                   `json:"id"`
	WorkspaceID        uuid.UUID                   `json:"workspace_id"`
	ResourceType       domain.ApprovalResourceType `json:"resource_type"`
	ResourceID         uuid.UUID                   `json:"resource_id"`
	RequestedByAgentID *uuid.UUID                  `json:"requested_by_agent_id,omitempty"`
	ActionSummary      string                      `json:"action_summary"`
	RiskLevel          domain.RiskLevel            `json:"risk_level"`
	Status             domain.ApprovalStatus       `json:"status"`
	DecidedBy          *uuid.UUID                  `json:"decided_by,omitempty"`
	DecisionNote       *string                     `json:"decision_note,omitempty"`
	ExpiresAt          *time.Time                  `json:"expires_at,omitempty"`
	CreatedAt          time.Time                   `json:"created_at"`
	DecidedAt          *time.Time                  `json:"decided_at,omitempty"`
}

func toApprovalResponse(a *domain.Approval) approvalResponse {
	return approvalResponse{
		ID: a.ID, WorkspaceID: a.WorkspaceID, ResourceType: a.ResourceType,
		ResourceID: a.ResourceID, RequestedByAgentID: a.RequestedByAgentID,
		ActionSummary: a.ActionSummary, RiskLevel: a.RiskLevel, Status: a.Status,
		DecidedBy: a.DecidedBy, DecisionNote: a.DecisionNote, ExpiresAt: a.ExpiresAt,
		CreatedAt: a.CreatedAt, DecidedAt: a.DecidedAt,
	}
}

func toApprovalResponses(in []domain.Approval) []approvalResponse {
	out := make([]approvalResponse, 0, len(in))
	for i := range in {
		out = append(out, toApprovalResponse(&in[i]))
	}
	return out
}

type mcpServerRequest struct {
	Name         string         `json:"name"`
	Transport    string         `json:"transport,omitempty"`
	Endpoint     string         `json:"endpoint,omitempty"`
	TimeoutMs    int            `json:"timeout_ms,omitempty"`
	EgressPolicy map[string]any `json:"egress_policy,omitempty"`
	// Secret is write-only: encrypted into the vault, never returned.
	Secret     string `json:"secret,omitempty"`
	AuthMode   string `json:"auth_mode,omitempty"`
	AuthHeader string `json:"auth_header,omitempty"`
}

type updateMCPServerRequest struct {
	Name         *string        `json:"name,omitempty"`
	Transport    *string        `json:"transport,omitempty"`
	Endpoint     *string        `json:"endpoint,omitempty"`
	Status       *string        `json:"status,omitempty"`
	TimeoutMs    *int           `json:"timeout_ms,omitempty"`
	EgressPolicy map[string]any `json:"egress_policy,omitempty"`
	Secret       *string        `json:"secret,omitempty"`
	AuthMode     *string        `json:"auth_mode,omitempty"`
	AuthHeader   *string        `json:"auth_header,omitempty"`
}

type rotateSecretRequest struct {
	Secret     string `json:"secret"`
	AuthMode   string `json:"auth_mode,omitempty"`
	AuthHeader string `json:"auth_header,omitempty"`
}

type testToolRequest struct {
	Arguments map[string]any `json:"arguments,omitempty"`
	Confirm   bool           `json:"confirm,omitempty"`
}

type discoverApplyRequest struct {
	Tools []discoverApplyTool `json:"tools"`
}

type discoverApplyTool struct {
	ToolName  string `json:"tool_name"`
	RiskLevel string `json:"risk_level,omitempty"`
}

type mcpServerResponse struct {
	ID             uuid.UUID              `json:"id"`
	WorkspaceID    uuid.UUID              `json:"workspace_id"`
	Name           string                 `json:"name"`
	Transport      domain.MCPTransport    `json:"transport"`
	Endpoint       *string                `json:"endpoint,omitempty"`
	SecretRefID    *uuid.UUID             `json:"secret_ref_id,omitempty"`
	HasSecret      bool                   `json:"has_secret"`
	Status         domain.MCPServerStatus `json:"status"`
	TimeoutMs      int                    `json:"timeout_ms"`
	EgressPolicy   map[string]any         `json:"egress_policy"`
	LastProbeAt    *time.Time             `json:"last_probe_at,omitempty"`
	LastProbeError *string                `json:"last_probe_error,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

func toMCPServerResponse(s *domain.MCPServer) mcpServerResponse {
	return mcpServerResponse{
		ID: s.ID, WorkspaceID: s.WorkspaceID, Name: s.Name, Transport: s.Transport,
		Endpoint: s.Endpoint, SecretRefID: s.SecretRefID, HasSecret: s.SecretRefID != nil,
		Status: s.Status, TimeoutMs: s.TimeoutMs,
		EgressPolicy: s.EgressPolicy, LastProbeAt: s.LastProbeAt, LastProbeError: s.LastProbeError,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

type mcpToolRequest struct {
	ToolName     string         `json:"tool_name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
	OutputSchema map[string]any `json:"output_schema,omitempty"`
	RiskLevel    string         `json:"risk_level,omitempty"`
}

type updateMCPToolRequest struct {
	Enabled     *bool   `json:"enabled,omitempty"`
	RiskLevel   *string `json:"risk_level,omitempty"`
	Description *string `json:"description,omitempty"`
}

type mcpToolResponse struct {
	ID           uuid.UUID        `json:"id"`
	WorkspaceID  uuid.UUID        `json:"workspace_id"`
	ServerID     uuid.UUID        `json:"server_id"`
	ToolName     string           `json:"tool_name"`
	Description  *string          `json:"description,omitempty"`
	InputSchema  map[string]any   `json:"input_schema,omitempty"`
	OutputSchema map[string]any   `json:"output_schema,omitempty"`
	Enabled      bool             `json:"enabled"`
	RiskLevel    domain.RiskLevel `json:"risk_level"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
}

func toMCPToolResponse(t *domain.MCPTool) mcpToolResponse {
	return mcpToolResponse{
		ID: t.ID, WorkspaceID: t.WorkspaceID, ServerID: t.ServerID, ToolName: t.ToolName,
		Description: t.Description, InputSchema: t.InputSchema, OutputSchema: t.OutputSchema,
		Enabled: t.Enabled, RiskLevel: t.RiskLevel,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

type setVersionToolsRequest struct {
	VersionID string `json:"version_id"`
	Tools     []struct {
		ToolID       string         `json:"tool_id"`
		ApprovalMode string         `json:"approval_mode,omitempty"`
		Enabled      *bool          `json:"enabled,omitempty"`
		Limits       map[string]any `json:"limits,omitempty"`
	} `json:"tools"`
}

type toolBindingResponse struct {
	ToolID         uuid.UUID           `json:"tool_id"`
	AgentVersionID uuid.UUID           `json:"agent_version_id"`
	Enabled        bool                `json:"enabled"`
	ApprovalMode   domain.ApprovalMode `json:"approval_mode"`
	Limits         map[string]any      `json:"limits"`
}

func toToolBindingResponses(in []domain.AgentToolBinding) []toolBindingResponse {
	out := make([]toolBindingResponse, 0, len(in))
	for _, b := range in {
		out = append(out, toolBindingResponse{
			ToolID: b.ToolID, AgentVersionID: b.AgentVersionID, Enabled: b.Enabled,
			ApprovalMode: b.ApprovalMode, Limits: b.Limits,
		})
	}
	return out
}

type toolInvocationResponse struct {
	ID             uuid.UUID                   `json:"id"`
	RunID          *uuid.UUID                  `json:"run_id,omitempty"`
	AgentID        *uuid.UUID                  `json:"agent_id"`
	ToolID         *uuid.UUID                  `json:"tool_id,omitempty"`
	ToolName       string                      `json:"tool_name"`
	ToolCallID     string                      `json:"tool_call_id"`
	Status         domain.ToolInvocationStatus `json:"status"`
	InputRedacted  map[string]any              `json:"input_redacted,omitempty"`
	OutputRedacted map[string]any              `json:"output_redacted,omitempty"`
	ErrorCode      *string                     `json:"error_code,omitempty"`
	Violation      bool                        `json:"violation"`
	ApprovalID     *uuid.UUID                  `json:"approval_id,omitempty"`
	DurationMs     *int64                      `json:"duration_ms,omitempty"`
	CreatedAt      time.Time                   `json:"created_at"`
	FinishedAt     *time.Time                  `json:"finished_at,omitempty"`
}

func toToolInvocationResponses(in []domain.ToolInvocation) []toolInvocationResponse {
	out := make([]toolInvocationResponse, 0, len(in))
	for _, inv := range in {
		out = append(out, toolInvocationResponse{
			ID: inv.ID, RunID: inv.RunID, AgentID: inv.AgentID, ToolID: inv.ToolID,
			ToolName: inv.ToolName, ToolCallID: inv.ToolCallID, Status: inv.Status,
			InputRedacted: inv.InputRedacted, OutputRedacted: inv.OutputRedacted,
			ErrorCode: inv.ErrorCode, Violation: inv.Violation, ApprovalID: inv.ApprovalID,
			DurationMs: inv.DurationMs, CreatedAt: inv.CreatedAt, FinishedAt: inv.FinishedAt,
		})
	}
	return out
}
