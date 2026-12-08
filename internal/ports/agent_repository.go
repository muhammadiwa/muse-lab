package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AgentRepository persists agents, immutable versions, and account bindings.
type AgentRepository interface {
	CreateAgent(ctx context.Context, a *domain.Agent) error
	GetAgent(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Agent, error)
	ListAgents(ctx context.Context, workspaceID uuid.UUID) ([]domain.Agent, error)

	CreateAgentVersion(ctx context.Context, v *domain.AgentVersion) error
	GetAgentVersion(ctx context.Context, workspaceID, id uuid.UUID) (*domain.AgentVersion, error)
	ListAgentVersions(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AgentVersion, error)
	PublishAgentVersion(ctx context.Context, workspaceID, agentID, versionID uuid.UUID) error

	ReplaceBindings(ctx context.Context, workspaceID, agentID uuid.UUID, bindings []domain.AccountBinding) error
	ListBindings(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AccountBinding, error)
	ListBindingsForWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]domain.AccountBinding, error)
	ListBindingsForAccount(ctx context.Context, workspaceID, accountID uuid.UUID) ([]domain.AccountBinding, error)
}
