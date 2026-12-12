package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- MCP server catalog (S502) ---

type CreateMCPServerInput struct {
	WorkspaceID  uuid.UUID
	UserID       uuid.UUID
	Name         string
	Transport    string
	Endpoint     string
	TimeoutMs    int
	EgressPolicy map[string]any
	// Secret is write-only credential material encrypted into the vault.
	Secret     string
	AuthMode   string
	AuthHeader string
}

func (u *RuntimeUseCase) CreateMCPServer(ctx context.Context, in CreateMCPServerInput) (*domain.MCPServer, error) {
	name := strings.TrimSpace(in.Name)
	transport := domain.MCPTransport(strings.TrimSpace(in.Transport))
	if transport == "" {
		transport = domain.MCPTransportHTTP
	}
	if name == "" || !transport.IsValid() {
		return nil, domain.ErrInvalidInput
	}
	if err := validateEndpoint(in.Endpoint); err != nil {
		return nil, err
	}
	if err := validateTimeoutMs(in.TimeoutMs); err != nil {
		return nil, err
	}
	if err := validateAuthSettings(in.AuthMode, in.AuthHeader); err != nil {
		return nil, err
	}
	egress := in.EgressPolicy
	if egress == nil {
		egress = map[string]any{}
	}
	applyAuthEgress(egress, in.AuthMode, in.AuthHeader)
	clean, serr := sanitizeEgressPolicy(egress)
	if serr != nil {
		return nil, serr
	}
	egress = clean
	srv := &domain.MCPServer{
		ID:           uuid.New(),
		WorkspaceID:  in.WorkspaceID,
		Name:         name,
		Transport:    transport,
		Endpoint:     nilIfEmpty(in.Endpoint),
		Status:       domain.MCPServerDraft,
		TimeoutMs:    in.TimeoutMs,
		EgressPolicy: egress,
		CreatedBy:    &in.UserID,
	}
	if strings.TrimSpace(in.Secret) != "" {
		if u.vault == nil || u.secrets == nil {
			return nil, domain.ErrInvalidInput
		}
		refID, serr := u.createMCPServerSecret(ctx, in.WorkspaceID, in.UserID, srv.ID, in.Secret)
		if serr != nil {
			return nil, serr
		}
		srv.SecretRefID = &refID
	}
	if err := u.tools.CreateMCPServer(ctx, srv); err != nil {
		if srv.SecretRefID != nil && u.secrets != nil {
			_ = u.secrets.RevokeSecretRef(ctx, *srv.SecretRefID)
		}
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "mcp_server.created",
		ResourceType: "mcp_server", ResourceID: srv.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"name": name},
	})
	return srv, nil
}

func (u *RuntimeUseCase) GetMCPServer(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPServer, error) {
	return u.tools.GetMCPServer(ctx, workspaceID, id)
}

func (u *RuntimeUseCase) ListMCPServers(ctx context.Context, workspaceID uuid.UUID) ([]domain.MCPServer, error) {
	return u.tools.ListMCPServers(ctx, workspaceID)
}

func (u *RuntimeUseCase) ListMCPServersPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.MCPServer], error) {
	return u.tools.ListMCPServersPaged(ctx, workspaceID, status, page)
}

type UpdateMCPServerInput struct {
	WorkspaceID  uuid.UUID
	UserID       uuid.UUID
	ServerID     uuid.UUID
	Name         *string
	Transport    *string
	Endpoint     *string
	Status       *string
	TimeoutMs    *int
	EgressPolicy map[string]any
	// Secret, when non-nil and non-empty, rotates the server credential.
	Secret     *string
	AuthMode   *string
	AuthHeader *string
}

func (u *RuntimeUseCase) UpdateMCPServer(ctx context.Context, in UpdateMCPServerInput) (*domain.MCPServer, error) {
	if in.Transport != nil {
		t := domain.MCPTransport(strings.TrimSpace(*in.Transport))
		if !t.IsValid() {
			return nil, domain.ErrInvalidInput
		}
		s := string(t)
		in.Transport = &s
	}
	if in.Status != nil {
		// Probe owns connected/error; operators may only move a
		// server back to draft or disable it manually.
		switch domain.MCPServerStatus(*in.Status) {
		case domain.MCPServerDraft, domain.MCPServerDisabled:
		default:
			return nil, domain.ErrInvalidInput
		}
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, domain.ErrInvalidInput
		}
		in.Name = &name
	}
	current, cerr := u.tools.GetMCPServer(ctx, in.WorkspaceID, in.ServerID)
	if cerr != nil {
		return nil, cerr
	}
	egress := in.EgressPolicy
	if egress == nil && (in.AuthMode != nil || in.AuthHeader != nil) {
		egress = map[string]any{}
		for k, v := range current.EgressPolicy {
			egress[k] = v
		}
	}
	if egress != nil {
		if in.AuthMode == nil {
			if v, ok := current.EgressPolicy["auth_mode"]; ok {
				egress["auth_mode"] = v
			}
		}
		if in.AuthHeader == nil {
			if v, ok := current.EgressPolicy["auth_header"]; ok {
				egress["auth_header"] = v
			}
		}
		mode := ""
		if in.AuthMode != nil {
			mode = *in.AuthMode
		}
		header := ""
		if in.AuthHeader != nil {
			header = *in.AuthHeader
		}
		applyAuthEgress(egress, mode, header)
	}
	if in.Endpoint != nil {
		if err := validateEndpoint(*in.Endpoint); err != nil {
			return nil, err
		}
	}
	if in.TimeoutMs != nil {
		if err := validateTimeoutMs(*in.TimeoutMs); err != nil {
			return nil, err
		}
	}
	{
		modeStr, headerStr := "", ""
		if in.AuthMode != nil {
			modeStr = *in.AuthMode
		}
		if in.AuthHeader != nil {
			headerStr = *in.AuthHeader
		}
		if err := validateAuthSettings(modeStr, headerStr); err != nil {
			return nil, err
		}
	}
	if egress != nil {
		clean, serr := sanitizeEgressPolicy(egress)
		if serr != nil {
			return nil, serr
		}
		egress = clean
	}
	// Rotate the credential before the field update: the secret is
	// the security-sensitive half, and a later field failure leaves
	// a rotated secret the operator can simply retry against.
	if in.Secret != nil && strings.TrimSpace(*in.Secret) != "" {
		if u.vault == nil || u.secrets == nil {
			return nil, domain.ErrInvalidInput
		}
		if serr := u.rotateMCPServerSecret(ctx, current, *in.Secret); serr != nil {
			return nil, serr
		}
	}
	if err := u.tools.UpdateMCPServer(ctx, in.WorkspaceID, in.ServerID, in.Name, in.Transport, in.Endpoint, in.Status, in.TimeoutMs, egress); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "mcp_server.updated",
		ResourceType: "mcp_server", ResourceID: in.ServerID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return u.tools.GetMCPServer(ctx, in.WorkspaceID, in.ServerID)
}

func (u *RuntimeUseCase) ArchiveMCPServer(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	if err := u.tools.ArchiveMCPServer(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "mcp_server.archived",
		ResourceType: "mcp_server", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

// --- MCP tool catalog (S502) ---

type CreateMCPToolInput struct {
	WorkspaceID  uuid.UUID
	UserID       uuid.UUID
	ServerID     uuid.UUID
	ToolName     string
	Description  string
	InputSchema  map[string]any
	OutputSchema map[string]any
	RiskLevel    string
}

// CreateMCPTool registers a tool manually. Tools always start disabled
// (deny-by-default): enabling happens explicitly via UpdateMCPTool.
func (u *RuntimeUseCase) CreateMCPTool(ctx context.Context, in CreateMCPToolInput) (*domain.MCPTool, error) {
	name := strings.TrimSpace(in.ToolName)
	if name == "" {
		return nil, domain.ErrInvalidInput
	}
	server, err := u.tools.GetMCPServer(ctx, in.WorkspaceID, in.ServerID)
	if err != nil {
		return nil, err
	}
	if server.ArchivedAt != nil {
		return nil, domain.ErrConflict
	}
	risk := domain.RiskLevel(strings.TrimSpace(in.RiskLevel))
	if risk == "" {
		risk = domain.RiskMedium
	}
	if !risk.IsValid() {
		return nil, domain.ErrInvalidInput
	}
	tool := &domain.MCPTool{
		ID:           uuid.New(),
		WorkspaceID:  in.WorkspaceID,
		ServerID:     in.ServerID,
		ToolName:     name,
		Description:  nilIfEmpty(in.Description),
		InputSchema:  in.InputSchema,
		OutputSchema: in.OutputSchema,
		Enabled:      false,
		RiskLevel:    risk,
	}
	if err := u.tools.CreateMCPTool(ctx, tool); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "mcp_tool.created",
		ResourceType: "mcp_tool", ResourceID: tool.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"tool_name": name},
	})
	return tool, nil
}

func (u *RuntimeUseCase) GetMCPTool(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPTool, error) {
	return u.tools.GetMCPTool(ctx, workspaceID, id)
}

func (u *RuntimeUseCase) ListMCPTools(ctx context.Context, workspaceID, serverID uuid.UUID) ([]domain.MCPTool, error) {
	if _, err := u.tools.GetMCPServer(ctx, workspaceID, serverID); err != nil {
		return nil, err
	}
	return u.tools.ListMCPTools(ctx, workspaceID, serverID)
}

func (u *RuntimeUseCase) ListMCPToolsPaged(ctx context.Context, workspaceID, serverID uuid.UUID, enabled *bool, page domain.PageRequest) (domain.PageResult[domain.MCPTool], error) {
	if _, err := u.tools.GetMCPServer(ctx, workspaceID, serverID); err != nil {
		return domain.PageResult[domain.MCPTool]{}, err
	}
	return u.tools.ListMCPToolsPaged(ctx, workspaceID, serverID, enabled, page)
}

type UpdateMCPToolInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	ToolID      uuid.UUID
	Enabled     *bool
	RiskLevel   *string
	Description *string
}

func (u *RuntimeUseCase) UpdateMCPTool(ctx context.Context, in UpdateMCPToolInput) (*domain.MCPTool, error) {
	if in.RiskLevel != nil {
		risk := domain.RiskLevel(strings.TrimSpace(*in.RiskLevel))
		if !risk.IsValid() {
			return nil, domain.ErrInvalidInput
		}
		s := string(risk)
		in.RiskLevel = &s
		current, cerr := u.tools.GetMCPTool(ctx, in.WorkspaceID, in.ToolID)
		if cerr != nil {
			return nil, cerr
		}
		if current.RiskLevel == domain.RiskCritical && risk != domain.RiskCritical {
			return nil, domain.ErrConflict
		}
	}
	if err := u.tools.UpdateMCPTool(ctx, in.WorkspaceID, in.ToolID, in.Enabled, in.RiskLevel, in.Description); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "mcp_tool.updated",
		ResourceType: "mcp_tool", ResourceID: in.ToolID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return u.tools.GetMCPTool(ctx, in.WorkspaceID, in.ToolID)
}

// --- Version tool bindings (S502) ---

type VersionToolInput struct {
	ToolID       uuid.UUID
	ApprovalMode string
	Enabled      *bool
	Limits       map[string]any
}

// SetVersionTools replaces the tool bindings of one version. Published
// (active) versions are immutable, mirroring skill bindings (S102).
func (u *RuntimeUseCase) SetVersionTools(ctx context.Context, workspaceID, userID, agentID, versionID uuid.UUID, inputs []VersionToolInput) ([]domain.AgentToolBinding, error) {
	agent, err := u.agents.Get(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	ver, err := u.agents.Version(ctx, workspaceID, versionID)
	if err != nil {
		return nil, err
	}
	if ver.AgentID != agentID {
		return nil, domain.ErrInvalidInput
	}
	if agent.ActiveVersionID != nil && *agent.ActiveVersionID == versionID {
		return nil, domain.ErrConflict
	}
	bindings := make([]domain.AgentToolBinding, 0, len(inputs))
	for _, in := range inputs {
		if _, err := u.tools.GetMCPTool(ctx, workspaceID, in.ToolID); err != nil {
			return nil, err
		}
		mode := domain.ApprovalMode(strings.TrimSpace(in.ApprovalMode))
		if mode == "" {
			mode = domain.ApprovalModeNever
		}
		if !mode.IsValid() {
			return nil, domain.ErrInvalidInput
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		limits := in.Limits
		if limits == nil {
			limits = map[string]any{}
		}
		bindings = append(bindings, domain.AgentToolBinding{
			WorkspaceID:    workspaceID,
			AgentVersionID: versionID,
			ToolID:         in.ToolID,
			Enabled:        enabled,
			ApprovalMode:   mode,
			Limits:         limits,
		})
	}
	if err := u.tools.SetVersionTools(ctx, workspaceID, versionID, bindings); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "tool.bound",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"version_id": versionID.String(), "count": len(bindings)},
	})
	return u.tools.ListVersionTools(ctx, workspaceID, versionID)
}

func (u *RuntimeUseCase) ListVersionTools(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.AgentToolBinding, error) {
	return u.tools.ListVersionTools(ctx, workspaceID, versionID)
}

func (u *RuntimeUseCase) ListVersionToolsPaged(ctx context.Context, workspaceID, versionID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AgentToolBinding], error) {
	return u.tools.ListVersionToolsPaged(ctx, workspaceID, versionID, page)
}

// --- Approvals (S501) ---

func approvalOverdue(a *domain.Approval) bool {
	return a.Status == domain.ApprovalPending && a.ExpiresAt != nil && time.Now().After(*a.ExpiresAt)
}

// expireApprovalIfNeeded lazily expires an overdue pending approval and
// cancels the execution waiting on it.
func (u *RuntimeUseCase) expireApprovalIfNeeded(ctx context.Context, appr *domain.Approval) (*domain.Approval, error) {
	if !approvalOverdue(appr) {
		return appr, nil
	}
	updated, err := u.approvals.ExpireApproval(ctx, appr.WorkspaceID, appr.ID)
	if errors.Is(err, domain.ErrConflict) {
		return u.approvals.GetApproval(ctx, appr.WorkspaceID, appr.ID)
	}
	if err != nil {
		return nil, err
	}
	if err := u.approvalEffects(ctx, updated, false); err != nil {
		return nil, err
	}
	return updated, nil
}

// approvalEffects resumes or cancels the waiting execution after a
// decision. Conflict errors (run no longer waiting) are tolerated.
func (u *RuntimeUseCase) approvalEffects(ctx context.Context, appr *domain.Approval, approved bool) error {
	ws := appr.WorkspaceID
	switch appr.ResourceType {
	case domain.ApprovalResourceRun:
		if approved {
			err := u.runtime.ResumeRunFromApproval(ctx, ws, appr.ResourceID)
			if err != nil && !errors.Is(err, domain.ErrConflict) {
				return err
			}
			return nil
		}
		err := u.runtime.CancelWaitingRun(ctx, ws, appr.ResourceID)
		if err != nil && !errors.Is(err, domain.ErrConflict) {
			return err
		}
		return nil
	case domain.ApprovalResourceToolInvocation:
		inv, err := u.tools.GetToolInvocation(ctx, ws, appr.ResourceID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if approved {
			if uerr := u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationApproved, nil, nil, nil, &appr.ID, nil); uerr != nil {
				return uerr
			}
		} else {
			code := "approval_rejected"
			if appr.Status == domain.ApprovalExpired {
				code = "approval_expired"
			}
			if uerr := u.tools.UpdateInvocation(ctx, ws, inv.ID, domain.InvocationDenied, nil, &code, nil, &appr.ID, nil); uerr != nil {
				return uerr
			}
		}
		if inv.ToolName == "muse.approval" {
			u.decideSentinelApprovalBestEffort(ctx, ws, inv, approved)
		}
		if inv.RunID == nil {
			return nil
		}
		if approved {
			err := u.runtime.ResumeRunFromApproval(ctx, ws, *inv.RunID)
			if err != nil && !errors.Is(err, domain.ErrConflict) {
				return err
			}
			return nil
		}
		err = u.runtime.CancelWaitingRun(ctx, ws, *inv.RunID)
		if err != nil && !errors.Is(err, domain.ErrConflict) {
			return err
		}
		return nil
	case domain.ApprovalResourceWorkflowRun:
		// The workflow engine (M6-03) parks workflow runs at approval
		// nodes. Approval requeues the run so the engine resumes at
		// the approval node; rejection/expired cancels it.
		repo, werr := u.wfRepo()
		if werr != nil {
			// Never report a successful decision while the workflow
			// run stays parked: surface the wiring failure.
			return werr
		}
		if approved {
			if rerr := repo.ResumeWorkflowRunAfterApproval(ctx, ws, appr.ResourceID); rerr != nil && !errors.Is(rerr, domain.ErrConflict) {
				return rerr
			}
			return nil
		}
		if cerr := repo.CancelWorkflowRun(ctx, ws, appr.ResourceID); cerr != nil && !errors.Is(cerr, domain.ErrConflict) {
			return cerr
		}
		return nil
	default:
		return nil
	}
}

func (u *RuntimeUseCase) ListApprovals(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string) ([]domain.Approval, error) {
	list, err := u.approvals.ListApprovals(ctx, workspaceID, status, riskLevel, resourceType)
	if err != nil {
		return nil, err
	}
	expiredAny := false
	for i := range list {
		if approvalOverdue(&list[i]) {
			if _, eerr := u.expireApprovalIfNeeded(ctx, &list[i]); eerr == nil {
				expiredAny = true
			}
		}
	}
	if expiredAny {
		return u.approvals.ListApprovals(ctx, workspaceID, status, riskLevel, resourceType)
	}
	return list, nil
}

// ListApprovalsPaged lazily expires overdue approvals on the returned
// page only; expiry of other pages happens when they are read.
func (u *RuntimeUseCase) ListApprovalsPaged(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string, page domain.PageRequest) (domain.PageResult[domain.Approval], error) {
	res, err := u.approvals.ListApprovalsPaged(ctx, workspaceID, status, riskLevel, resourceType, page)
	if err != nil {
		return domain.PageResult[domain.Approval]{}, err
	}
	for i := range res.Items {
		if approvalOverdue(&res.Items[i]) {
			_, _ = u.expireApprovalIfNeeded(ctx, &res.Items[i])
		}
	}
	return res, nil
}

func (u *RuntimeUseCase) GetApproval(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Approval, error) {
	appr, err := u.approvals.GetApproval(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return u.expireApprovalIfNeeded(ctx, appr)
}

// DecideApproval applies an approve/reject decision and resumes or
// cancels the waiting execution accordingly (S501).
func (u *RuntimeUseCase) DecideApproval(ctx context.Context, workspaceID, userID, id uuid.UUID, decision string, note *string) (*domain.Approval, error) {
	var status domain.ApprovalStatus
	switch strings.TrimSpace(decision) {
	case "approved":
		status = domain.ApprovalApproved
	case "rejected":
		status = domain.ApprovalRejected
	default:
		return nil, domain.ErrInvalidInput
	}
	appr, err := u.approvals.GetApproval(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if approvalOverdue(appr) {
		return u.expireApprovalIfNeeded(ctx, appr)
	}
	if appr.Status != domain.ApprovalPending {
		return nil, domain.ErrConflict
	}
	updated, err := u.approvals.DecideApproval(ctx, workspaceID, id, userID, status, note)
	if err != nil {
		return nil, err
	}
	if err := u.approvalEffects(ctx, updated, status == domain.ApprovalApproved); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "approval.decided",
		ResourceType: "approval", ResourceID: id.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"decision": string(status), "resource_type": string(updated.ResourceType)},
	})
	return updated, nil
}

// museApprovalDecider is implemented by provider adapters that can
// push an approval decision back to their runtime (EP-07 S704).
type museApprovalDecider interface {
	DecideMuseApproval(ctx context.Context, credential, approvalID, decision string) error
}

// decideSentinelApprovalBestEffort pushes the EP-05 decision to the
// Muse sentinel before the run resumes. Best-effort by design: the
// local decision is already durable, so a sentinel failure is
// audited but never blocks resume.
func (u *RuntimeUseCase) decideSentinelApprovalBestEffort(ctx context.Context, ws uuid.UUID, inv *domain.ToolInvocation, approved bool) {
	if inv.RunID == nil {
		return
	}
	run, err := u.runtime.GetRun(ctx, ws, *inv.RunID)
	if err != nil {
		return
	}
	_, acc, err := u.agents.ResolveBinding(ctx, ws, run.AgentID)
	if err != nil || acc == nil {
		return
	}
	cred, err := u.agents.CredentialForAccount(ctx, ws, acc.ID)
	if err != nil {
		return
	}
	provider, err := u.agents.providerFor("muse")
	if err != nil {
		return
	}
	decider, ok := provider.(museApprovalDecider)
	if !ok {
		return
	}
	decision := "deny"
	if approved {
		decision = "allow_once"
	}
	sentinelID := strings.TrimPrefix(inv.ToolCallID, "muse-appr:")
	if err := decider.DecideMuseApproval(ctx, cred, sentinelID, decision); err != nil {
		errText := err.Error()
		if len(errText) > 200 {
			errText = errText[:200]
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &ws,
			ActorType:   "service", ActorID: "approval-effects", Action: "approval.sentinel_decide_failed",
			ResourceType: "tool_invocation", ResourceID: inv.ID.String(), Result: "failed",
			TraceID:  TraceIDFrom(ctx),
			Metadata: map[string]any{"sentinel_approval_id": sentinelID, "decision": decision, "error": errText},
		})
	}
}

// ListInvocations returns recent invocations, optionally for one run.
func (u *RuntimeUseCase) ListInvocations(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID) ([]domain.ToolInvocation, error) {
	return u.tools.ListInvocations(ctx, workspaceID, runID)
}

func (u *RuntimeUseCase) ListInvocationsPaged(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.ToolInvocation], error) {
	return u.tools.ListInvocationsPaged(ctx, workspaceID, runID, status, page)
}
