package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// WorkspaceRepository persists workspaces and their membership.
// All workspace-scoped queries receive a workspaceID; callers MUST enforce
// tenant scope at the use-case layer before calling.
type WorkspaceRepository interface {
	CreateWorkspace(ctx context.Context, w *domain.Workspace) error
	GetWorkspaceByID(ctx context.Context, id uuid.UUID) (*domain.Workspace, error)
	GetWorkspaceBySlug(ctx context.Context, slug string) (*domain.Workspace, error)
	ListWorkspacesForUser(ctx context.Context, userID uuid.UUID) ([]domain.Workspace, error)
	ListWorkspacesForUserPaged(ctx context.Context, userID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Workspace], error)

	CreateMembership(ctx context.Context, m *domain.Membership) error
	GetMembership(ctx context.Context, workspaceID, userID uuid.UUID) (*domain.Membership, error)
}
