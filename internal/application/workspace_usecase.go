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

// WorkspaceUseCase manages workspaces and membership.
type WorkspaceUseCase struct {
	workspaces ports.WorkspaceRepository
	audit      *AuditService
}

func NewWorkspaceUseCase(workspaces ports.WorkspaceRepository, audit *AuditService) *WorkspaceUseCase {
	return &WorkspaceUseCase{workspaces: workspaces, audit: audit}
}

type CreateWorkspaceInput struct {
	UserID   uuid.UUID
	Name     string
	Slug     string
	Timezone string
	Locale   string
}

func (u *WorkspaceUseCase) CreateWorkspace(ctx context.Context, in CreateWorkspaceInput) (*domain.Workspace, error) {
	name := strings.TrimSpace(in.Name)
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if name == "" || slug == "" || len(slug) > 64 || !slugRe.MatchString(slug) {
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
	if err := u.workspaces.CreateWorkspace(ctx, ws); err != nil {
		return nil, err
	}
	if err := u.workspaces.CreateMembership(ctx, &domain.Membership{
		WorkspaceID: ws.ID, UserID: in.UserID, Role: domain.RoleOwner,
	}); err != nil {
		return nil, err
	}

	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &ws.ID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "workspace.created",
		ResourceType: "workspace", ResourceID: ws.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"slug": slug},
	})

	return ws, nil
}

func (u *WorkspaceUseCase) ListWorkspaces(ctx context.Context, userID uuid.UUID) ([]domain.Workspace, error) {
	return u.workspaces.ListWorkspacesForUser(ctx, userID)
}

func (u *WorkspaceUseCase) ListWorkspacesPaged(ctx context.Context, userID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Workspace], error) {
	return u.workspaces.ListWorkspacesForUserPaged(ctx, userID, page)
}

// GetWorkspace returns a workspace only if the user is an active member,
// enforcing tenant isolation at the use-case layer.
func (u *WorkspaceUseCase) GetWorkspace(ctx context.Context, userID, workspaceID uuid.UUID) (*domain.Workspace, error) {
	membership, err := u.workspaces.GetMembership(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrForbidden
		}
		return nil, err
	}
	if membership.Status != "active" {
		return nil, domain.ErrForbidden
	}
	return u.workspaces.GetWorkspaceByID(ctx, workspaceID)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
