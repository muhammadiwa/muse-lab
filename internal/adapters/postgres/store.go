package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Store implements ports.Store on PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// --- Users ---

func (s *Store) CreateUser(ctx context.Context, u *domain.User) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (id, email, display_name, password_hash, status)
		VALUES ($1, $2, $3, $4, $5)`,
		u.ID, u.Email, u.DisplayName, u.PasswordHash, string(u.Status))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, email, display_name, password_hash, mfa_enabled, status,
		       last_login_at, created_at, updated_at
		FROM users WHERE email = $1`, email)
	return scanUser(row)
}

func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, email, display_name, password_hash, mfa_enabled, status,
		       last_login_at, created_at, updated_at
		FROM users WHERE id = $1`, id)
	return scanUser(row)
}

func (s *Store) UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = $2, updated_at = now() WHERE id = $1`, id, at)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (*domain.User, error) {
	var u domain.User
	var status string
	var lastLogin *time.Time
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &u.MFAEnabled,
		&status, &lastLogin, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Status = domain.UserStatus(status)
	u.LastLoginAt = lastLogin
	return &u, nil
}

// --- Workspaces ---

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
	row := s.pool.QueryRow(ctx, `
		SELECT id, name, slug, timezone, locale, settings, created_by, archived_at, created_at, updated_at
		FROM workspaces WHERE id = $1`, id)
	return scanWorkspace(row)
}

func (s *Store) GetWorkspaceBySlug(ctx context.Context, slug string) (*domain.Workspace, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, name, slug, timezone, locale, settings, created_by, archived_at, created_at, updated_at
		FROM workspaces WHERE slug = $1`, slug)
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

// --- Membership ---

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

// --- Audit ---

func (s *Store) WriteAudit(ctx context.Context, e ports.AuditEvent) error {
	var workspaceID *uuid.UUID = e.WorkspaceID
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		meta = []byte("{}")
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_logs (workspace_id, actor_type, actor_id, action, resource_type, resource_id, result, trace_id, metadata_redacted)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		workspaceID, e.ActorType, e.ActorID, e.Action, e.ResourceType, e.ResourceID, e.Result, stringOrNil(e.TraceID), meta)
	return err
}

func stringOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

var _ ports.Store = (*Store)(nil)
