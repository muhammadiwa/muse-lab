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

// --- AccountRepository ---

func (s *Store) CreateAccount(ctx context.Context, a *domain.MuseAccount) error {
	a.CreatedAt = time.Now()
	a.UpdatedAt = a.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO muse_accounts
			(id, workspace_id, provider_key, label, external_subject_hash, display_identity,
			 secret_ref_id, connection_status, created_by, avatar_url, email)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		a.ID, a.WorkspaceID, a.ProviderKey, a.Label, a.ExternalSubjectHash, a.DisplayIdentity,
		a.SecretRefID, string(a.ConnectionStatus), a.CreatedBy, a.AvatarURL, a.Email)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetAccount(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	row := s.pool.QueryRow(ctx, accountSelect+` WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	return scanAccount(row)
}

func (s *Store) ListAccounts(ctx context.Context, workspaceID uuid.UUID) ([]domain.MuseAccount, error) {
	rows, err := s.pool.Query(ctx, accountSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL
		ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MuseAccount
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAccountStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.ConnectionStatus, errorCode *string, quota map[string]any) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = $3,
		    last_error_code = $4::text,
		    last_error_at = CASE WHEN $4::text IS NULL THEN last_error_at ELSE now() END,
		    quota_snapshot = COALESCE($5, quota_snapshot),
		    health_checked_at = now(),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, string(status), errorCode, quota)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateAccountConnection(ctx context.Context, workspaceID, id uuid.UUID, subjectHash, displayIdentity *string, secretRefID *uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET external_subject_hash = COALESCE($3, external_subject_hash),
		    display_identity = COALESCE($4, display_identity),
		    secret_ref_id = COALESCE($5, secret_ref_id),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, subjectHash, displayIdentity, secretRefID)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateAccountProfile(ctx context.Context, workspaceID, id uuid.UUID, label, avatarURL, email *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET label = COALESCE($3, label),
		    avatar_url = COALESCE($4, avatar_url),
		    email = COALESCE($5, email),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, label, avatarURL, email)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveAccount(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = 'archived',
		    archived_at = now(),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const accountSelect = `
	SELECT id, workspace_id, provider_key, label, external_subject_hash, display_identity,
	       secret_ref_id, connection_status, health_checked_at, last_error_code, last_error_at,
	       quota_snapshot, created_by, archived_at, created_at, updated_at, avatar_url, email
	FROM muse_accounts`

func scanAccount(row rowScanner) (*domain.MuseAccount, error) {
	var a domain.MuseAccount
	var status string
	var quota []byte
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.ProviderKey, &a.Label, &a.ExternalSubjectHash,
		&a.DisplayIdentity, &a.SecretRefID, &status, &a.HealthCheckedAt, &a.LastErrorCode,
		&a.LastErrorAt, &quota, &a.CreatedBy, &a.ArchivedAt, &a.CreatedAt, &a.UpdatedAt, &a.AvatarURL, &a.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.ConnectionStatus = domain.ConnectionStatus(status)
	if len(quota) > 0 && string(quota) != "null" {
		_ = json.Unmarshal(quota, &a.QuotaSnapshot)
	}
	return &a, nil
}

var _ ports.AccountRepository = (*Store)(nil)
