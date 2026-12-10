package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- WorkspaceRepository ---

func (s *Store) CreateWorkspace(ctx context.Context, w *domain.Workspace) error {
	settings, err := json.Marshal(w.Settings)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO workspaces (id, name, slug, timezone, locale, settings, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		w.ID, w.Name, w.Slug, w.Timezone, w.Locale, settings, w.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetWorkspaceByID(ctx context.Context, id uuid.UUID) (*domain.Workspace, error) {
	row := s.pool.QueryRow(ctx, workspaceSelect+` WHERE id = $1`, id)
	return scanWorkspace(row)
}

func (s *Store) GetWorkspaceBySlug(ctx context.Context, slug string) (*domain.Workspace, error) {
	row := s.pool.QueryRow(ctx, workspaceSelect+` WHERE slug = $1`, slug)
	return scanWorkspace(row)
}

func (s *Store) ListWorkspacesForUser(ctx context.Context, userID uuid.UUID) ([]domain.Workspace, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT w.id, w.name, w.slug, w.timezone, w.locale, w.settings, w.created_by, w.archived_at, w.created_at, w.updated_at
		FROM workspaces w
		JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = $1 AND m.status = 'active' AND w.archived_at IS NULL
		ORDER BY w.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Workspace
	for rows.Next() {
		w, err := scanWorkspaceRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

func (s *Store) ListWorkspacesForUserPaged(ctx context.Context, userID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Workspace], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM workspaces w
		JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = $1 AND m.status = 'active' AND w.archived_at IS NULL`, userID).Scan(&total); err != nil {
		return domain.PageResult[domain.Workspace]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT w.id, w.name, w.slug, w.timezone, w.locale, w.settings, w.created_by, w.archived_at, w.created_at, w.updated_at
		FROM workspaces w
		JOIN workspace_members m ON m.workspace_id = w.id
		WHERE m.user_id = $1 AND m.status = 'active' AND w.archived_at IS NULL
		ORDER BY w.created_at DESC LIMIT $2 OFFSET $3`, userID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Workspace]{}, err
	}
	defer rows.Close()
	var out []domain.Workspace
	for rows.Next() {
		w, err := scanWorkspaceRow(rows)
		if err != nil {
			return domain.PageResult[domain.Workspace]{}, err
		}
		out = append(out, *w)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Workspace]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) CreateMembership(ctx context.Context, m *domain.Membership) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO workspace_members (workspace_id, user_id, role, status)
		VALUES ($1, $2, $3, 'active')`,
		m.WorkspaceID, m.UserID, string(m.Role))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetMembership(ctx context.Context, workspaceID, userID uuid.UUID) (*domain.Membership, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT workspace_id, user_id, role, status, joined_at
		FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, workspaceID, userID)
	var m domain.Membership
	var role, status string
	if err := row.Scan(&m.WorkspaceID, &m.UserID, &role, &status, &m.JoinedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	m.Role = domain.Role(role)
	m.Status = status
	return &m, nil
}

const workspaceSelect = `
	SELECT id, name, slug, timezone, locale, settings, created_by, archived_at, created_at, updated_at
	FROM workspaces`

func scanWorkspace(row rowScanner) (*domain.Workspace, error) {
	w, err := scanWorkspaceRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return w, err
}

func scanWorkspaceRow(row rowScanner) (*domain.Workspace, error) {
	var w domain.Workspace
	var settings []byte
	var archived *time.Time
	err := row.Scan(&w.ID, &w.Name, &w.Slug, &w.Timezone, &w.Locale, &settings,
		&w.CreatedBy, &archived, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return nil, err
	}
	w.ArchivedAt = archived
	if len(settings) > 0 {
		_ = json.Unmarshal(settings, &w.Settings)
	}
	if w.Settings == nil {
		w.Settings = map[string]any{}
	}
	return &w, nil
}

var _ ports.WorkspaceRepository = (*Store)(nil)
