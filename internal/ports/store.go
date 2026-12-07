package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Store is the transactional data access boundary. All tenant-scoped methods
// receive a workspaceID; callers MUST enforce tenant scope at the application
// layer before invoking these methods.
type Store interface {
	// --- Users ---
	CreateUser(ctx context.Context, u *domain.User) error
	GetUserByEmail(ctx context.Context, email string) (*domain.User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error

	// --- Workspaces ---
	CreateWorkspace(ctx context.Context, w *domain.Workspace) error
	GetWorkspaceByID(ctx context.Context, id uuid.UUID) (*domain.Workspace, error)
	GetWorkspaceBySlug(ctx context.Context, slug string) (*domain.Workspace, error)
	ListWorkspacesForUser(ctx context.Context, userID uuid.UUID) ([]domain.Workspace, error)

	// --- Membership ---
	CreateMembership(ctx context.Context, m *domain.Membership) error
	GetMembership(ctx context.Context, workspaceID, userID uuid.UUID) (*domain.Membership, error)

	// --- Audit ---
	WriteAudit(ctx context.Context, e AuditEvent) error
}

// AuditEvent is a redacted, append-only record of a sensitive mutation.
type AuditEvent struct {
	WorkspaceID  *uuid.UUID
	ActorType    string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	Result       string
	TraceID      string
	Metadata     map[string]any
}
