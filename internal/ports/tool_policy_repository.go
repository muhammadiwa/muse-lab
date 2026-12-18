package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// ApprovalRepository persists polymorphic approval records (S501).
type ApprovalRepository interface {
	CreateApproval(ctx context.Context, a *domain.Approval) error
	GetApproval(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Approval, error)
	// GetApprovalByResource returns the latest approval for a resource.
	GetApprovalByResource(ctx context.Context, workspaceID uuid.UUID, resourceType domain.ApprovalResourceType, resourceID uuid.UUID) (*domain.Approval, error)
	ListApprovals(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string) ([]domain.Approval, error)
	ListApprovalsPaged(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string, page domain.PageRequest) (domain.PageResult[domain.Approval], error)
	// DecideApproval transitions a pending approval; ErrConflict when the
	// approval is no longer pending.
	DecideApproval(ctx context.Context, workspaceID, id, userID uuid.UUID, status domain.ApprovalStatus, note *string) (*domain.Approval, error)
	// ExpireApproval transitions a pending approval past its expiry.
	ExpireApproval(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Approval, error)
	// CancelPendingApproval closes one still-pending approval to a
	// terminal status (cancelled/expired) with a system note; a decided
	// approval is untouched. Returns whether it was closed.
	CancelPendingApproval(ctx context.Context, workspaceID, id uuid.UUID, status domain.ApprovalStatus, note string) (bool, error)
	// CancelPendingApprovalsByResource closes every still-pending
	// approval of one resource (workflow run terminal/timeout cleanup)
	// to the given terminal status with a system note; already-decided
	// approvals are untouched. Returns how many were closed.
	CancelPendingApprovalsByResource(ctx context.Context, workspaceID uuid.UUID, resourceType domain.ApprovalResourceType, resourceID uuid.UUID, status domain.ApprovalStatus, note string) (int, error)
}

// ToolPolicyRepository persists MCP servers, tools, per-version bindings,
// and tool invocation records (S502/S503).
type ToolPolicyRepository interface {
	CreateMCPServer(ctx context.Context, s *domain.MCPServer) error
	GetMCPServer(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPServer, error)
	GetMCPServerByName(ctx context.Context, workspaceID uuid.UUID, name string) (*domain.MCPServer, error)
	ListMCPServers(ctx context.Context, workspaceID uuid.UUID) ([]domain.MCPServer, error)
	ListMCPServersPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.MCPServer], error)
	UpdateMCPServer(ctx context.Context, workspaceID, id uuid.UUID, name, transport, endpoint, status *string, timeoutMs *int, egressPolicy map[string]any) error
	ArchiveMCPServer(ctx context.Context, workspaceID, id uuid.UUID) error
	SetMCPServerSecretRef(ctx context.Context, workspaceID, id uuid.UUID, secretRefID *uuid.UUID) error
	RecordMCPServerProbe(ctx context.Context, workspaceID, id uuid.UUID, status string, at time.Time, errMsg *string) error

	CreateMCPTool(ctx context.Context, t *domain.MCPTool) error
	GetMCPTool(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPTool, error)
	ListMCPTools(ctx context.Context, workspaceID, serverID uuid.UUID) ([]domain.MCPTool, error)
	ListMCPToolsPaged(ctx context.Context, workspaceID, serverID uuid.UUID, enabled *bool, page domain.PageRequest) (domain.PageResult[domain.MCPTool], error)
	ListMCPToolsByName(ctx context.Context, workspaceID uuid.UUID, toolName string) ([]domain.MCPTool, error)
	UpdateMCPTool(ctx context.Context, workspaceID, id uuid.UUID, enabled *bool, riskLevel, description *string) error
	UpdateMCPToolSchemas(ctx context.Context, workspaceID, id uuid.UUID, description *string, inputSchema, outputSchema map[string]any) error
	ListToolBindings(ctx context.Context, workspaceID, toolID uuid.UUID) ([]domain.ToolBindingInfo, error)

	SetVersionTools(ctx context.Context, workspaceID, versionID uuid.UUID, bindings []domain.AgentToolBinding) error
	ListVersionTools(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.AgentToolBinding, error)
	ListVersionToolsPaged(ctx context.Context, workspaceID, versionID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AgentToolBinding], error)

	CreateToolInvocation(ctx context.Context, inv *domain.ToolInvocation) error
	GetToolInvocation(ctx context.Context, workspaceID, id uuid.UUID) (*domain.ToolInvocation, error)
	GetInvocationByToolCall(ctx context.Context, workspaceID, runID uuid.UUID, toolCallID string) (*domain.ToolInvocation, error)
	UpdateInvocation(ctx context.Context, workspaceID, id uuid.UUID, status domain.ToolInvocationStatus, outputRedacted map[string]any, errorCode *string, violation *bool, approvalID *uuid.UUID, durationMs *int64) error
	CountInvocationsForRun(ctx context.Context, workspaceID, runID uuid.UUID) (int, error)
	CountInvocationsForRunTool(ctx context.Context, workspaceID, runID, toolID uuid.UUID) (int, error)
	ListInvocations(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID) ([]domain.ToolInvocation, error)
	ListInvocationsPaged(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.ToolInvocation], error)
}
