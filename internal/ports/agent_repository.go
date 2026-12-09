package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AgentRepository persists agents, immutable versions, skills, and bindings.
type AgentRepository interface {
	CreateAgent(ctx context.Context, a *domain.Agent) error
	GetAgent(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Agent, error)
	ListAgents(ctx context.Context, workspaceID uuid.UUID) ([]domain.Agent, error)
	UpdateAgent(ctx context.Context, workspaceID, id uuid.UUID, slug, displayName, description, roleKey *string) error
	UpdateAgentStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.AgentStatus) error
	TouchAgentHeartbeat(ctx context.Context, workspaceID, id uuid.UUID) error
	ArchiveAgent(ctx context.Context, workspaceID, id uuid.UUID) error

	CreateSkill(ctx context.Context, s *domain.Skill) error
	GetSkill(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Skill, error)
	ListSkills(ctx context.Context, workspaceID uuid.UUID) ([]domain.Skill, error)
	UpdateSkill(ctx context.Context, workspaceID, id uuid.UUID, name, description, contentRef, status *string, version *int) error
	ArchiveSkill(ctx context.Context, workspaceID, id uuid.UUID) error
	SetVersionSkills(ctx context.Context, workspaceID, versionID uuid.UUID, skills []domain.VersionSkill) error
	ListVersionSkills(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.VersionSkill, error)

	CreateAgentVersion(ctx context.Context, v *domain.AgentVersion) error
	GetAgentVersion(ctx context.Context, workspaceID, id uuid.UUID) (*domain.AgentVersion, error)
	ListAgentVersions(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AgentVersion, error)
	PublishAgentVersion(ctx context.Context, workspaceID, agentID, versionID uuid.UUID) error

	ReplaceBindings(ctx context.Context, workspaceID, agentID uuid.UUID, bindings []domain.AccountBinding) error
	ListBindings(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AccountBinding, error)
	ListBindingsForWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]domain.AccountBinding, error)
	ListBindingsForAccount(ctx context.Context, workspaceID, accountID uuid.UUID) ([]domain.AccountBinding, error)
}
