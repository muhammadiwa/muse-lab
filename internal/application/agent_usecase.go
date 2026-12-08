package application

import (
	"context"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var agentSlugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// AgentUseCase manages agents, immutable versions, and account bindings.
type AgentUseCase struct {
	agents   ports.AgentRepository
	accounts ports.AccountRepository
	audit    *AuditService
}

func NewAgentUseCase(agents ports.AgentRepository, accounts ports.AccountRepository, audit *AuditService) *AgentUseCase {
	return &AgentUseCase{agents: agents, accounts: accounts, audit: audit}
}

type CreateAgentInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Slug        string
	DisplayName string
	Description string
	RoleKey     string
}

func (u *AgentUseCase) Create(ctx context.Context, in CreateAgentInput) (*domain.Agent, error) {
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
		return nil, domain.ErrInvalidInput
	}
	a := &domain.Agent{
		ID:          uuid.New(),
		WorkspaceID: in.WorkspaceID,
		Slug:        slug,
		DisplayName: name,
		RoleKey:     nilIfEmpty(in.RoleKey),
		Description: nilIfEmpty(in.Description),
		Status:      domain.AgentDraft,
		CreatedBy:   &in.UserID,
	}
	if err := u.agents.CreateAgent(ctx, a); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "agent.created",
		ResourceType: "agent", ResourceID: a.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"slug": slug},
	})
	return a, nil
}

func (u *AgentUseCase) List(ctx context.Context, workspaceID uuid.UUID) ([]domain.Agent, error) {
	return u.agents.ListAgents(ctx, workspaceID)
}

func (u *AgentUseCase) Get(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Agent, error) {
	return u.agents.GetAgent(ctx, workspaceID, id)
}

type CreateVersionInput struct {
	WorkspaceID        uuid.UUID
	UserID             uuid.UUID
	AgentID            uuid.UUID
	PersonaName        string
	PersonaDescription string
	SystemInstruction  string
	ProviderKey        string
	ModelKey           string
	TimeoutSeconds     int
	MaxConcurrency     int
}

// CreateVersion appends a new immutable version for the agent.
func (u *AgentUseCase) CreateVersion(ctx context.Context, in CreateVersionInput) (*domain.AgentVersion, error) {
	if strings.TrimSpace(in.PersonaName) == "" || strings.TrimSpace(in.SystemInstruction) == "" {
		return nil, domain.ErrInvalidInput
	}
	if _, err := u.agents.GetAgent(ctx, in.WorkspaceID, in.AgentID); err != nil {
		return nil, err
	}
	existing, err := u.agents.ListAgentVersions(ctx, in.WorkspaceID, in.AgentID)
	if err != nil {
		return nil, err
	}
	v := &domain.AgentVersion{
		ID:                 uuid.New(),
		WorkspaceID:        in.WorkspaceID,
		AgentID:            in.AgentID,
		VersionNo:          len(existing) + 1,
		PersonaName:        strings.TrimSpace(in.PersonaName),
		PersonaDescription: nilIfEmpty(in.PersonaDescription),
		SystemInstruction:  in.SystemInstruction,
		ProviderKey:        orDefault(in.ProviderKey, "mock"),
		ModelKey:           orDefault(in.ModelKey, "mock-default"),
		TimeoutSeconds:     orInt(in.TimeoutSeconds, 900),
		MaxConcurrency:     orInt(in.MaxConcurrency, 1),
		FallbackPolicy:     map[string]any{},
		ToolPolicy:         map[string]any{},
		ContextPolicy:      map[string]any{"max_messages": 30},
		CreatedBy:          &in.UserID,
	}
	v.ConfigHash = v.ComputeConfigHash()
	if err := u.agents.CreateAgentVersion(ctx, v); err != nil {
		return nil, err
	}
	return v, nil
}

func (u *AgentUseCase) Versions(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AgentVersion, error) {
	return u.agents.ListAgentVersions(ctx, workspaceID, agentID)
}

// Publish freezes a version as the agent's active configuration.
func (u *AgentUseCase) Publish(ctx context.Context, workspaceID, userID, agentID, versionID uuid.UUID) error {
	if err := u.agents.PublishAgentVersion(ctx, workspaceID, agentID, versionID); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.version_published",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"version_id": versionID.String()},
	})
	return nil
}

type BindingInput struct {
	AccountID uuid.UUID
	Role      domain.BindingRole
	Priority  int
}

// SetBindings replaces an agent's account bindings, enforcing at most one
// enabled primary binding and workspace-scoped accounts.
func (u *AgentUseCase) SetBindings(ctx context.Context, workspaceID, agentID uuid.UUID, inputs []BindingInput) error {
	primaries := 0
	bindings := make([]domain.AccountBinding, 0, len(inputs))
	for _, in := range inputs {
		if _, err := u.accounts.GetAccount(ctx, workspaceID, in.AccountID); err != nil {
			return err
		}
		role := in.Role
		if role == "" {
			role = domain.BindingFallback
		}
		if role == domain.BindingPrimary {
			primaries++
		}
		bindings = append(bindings, domain.AccountBinding{
			AccountID: in.AccountID, Role: role, Priority: in.Priority, Enabled: true,
		})
	}
	if primaries > 1 {
		return domain.ErrConflict
	}
	return u.agents.ReplaceBindings(ctx, workspaceID, agentID, bindings)
}

func (u *AgentUseCase) Bindings(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AccountBinding, error) {
	return u.agents.ListBindings(ctx, workspaceID, agentID)
}

// AllBindings returns every binding in the workspace (for list enrichment).
func (u *AgentUseCase) AllBindings(ctx context.Context, workspaceID uuid.UUID) ([]domain.AccountBinding, error) {
	return u.agents.ListBindingsForWorkspace(ctx, workspaceID)
}

func nilIfEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func orInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}
