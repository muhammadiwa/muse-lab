package application

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// WorkspaceService implements workspace management use cases.
type WorkspaceService struct {
	store ports.Store
	audit *AuditService
}

func NewWorkspaceService(store ports.Store, audit *AuditService) *WorkspaceService {
	return &WorkspaceService{store: store, audit: audit}
}

type CreateWorkspaceInput struct {
	UserID   uuid.UUID
	Name     string
	Slug     string
	Timezone string
	Locale   string
}

func (s *WorkspaceService) CreateWorkspace(ctx context.Context, in CreateWorkspaceInput) (*domain.Workspace, error) {
	name := strings.TrimSpace(in.Name)
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if name == "" {
		return nil, domain.ErrInvalidInput
	}
	if slug == "" || len(slug) > 64 || !slugRe.MatchString(slug) {
		return nil, domain.ErrInvalidInput
	}

	ws := &domain.Workspace{
		ID:        uuid.New(),
		Name:      name,
		Slug:      slug,
		Timezone:  firstNonEmpty(in.Timezone, "UTC"),
		Locale:    firstNonEmpty(in.Locale, "id-ID"),
		Settings:  map[string]any{},
		CreatedBy: in.UserID,
	}
	if err := s.store.CreateWorkspace(ctx, ws); err != nil {
		return nil, err
	}

	if err := s.store.CreateMembership(ctx, &domain.Membership{
		WorkspaceID: ws.ID,
		UserID:      in.UserID,
		Role:        domain.RoleOwner,
	}); err != nil {
		return nil, err
	}

	s.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &ws.ID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "workspace.created",
		ResourceType: "workspace", ResourceID: ws.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"slug": slug},
	})

	return ws, nil
}

// ListWorkspaces returns all workspaces the user is an active member of.
func (s *WorkspaceService) ListWorkspaces(ctx context.Context, userID uuid.UUID) ([]domain.Workspace, error) {
	return s.store.ListWorkspacesForUser(ctx, userID)
}

// GetWorkspace returns a workspace only if the user is an active member.
// This enforces tenant isolation at the application layer.
func (s *WorkspaceService) GetWorkspace(ctx context.Context, userID, workspaceID uuid.UUID) (*domain.Workspace, error) {
	membership, err := s.store.GetMembership(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrForbidden
		}
		return nil, err
	}
	if membership.Status != "active" {
		return nil, domain.ErrForbidden
	}
	ws, err := s.store.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return ws, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
