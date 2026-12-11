package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- SecretRepository ---

func (s *Store) CreateSecretRef(ctx context.Context, r *domain.SecretRef) error {
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO secret_references
			(id, workspace_id, provider, vault_key, secret_type, encrypted_ciphertext,
			 wrapped_data_key, kek_fingerprint, masked_hint, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		r.ID, r.WorkspaceID, r.Provider, r.VaultKey, r.SecretType,
		r.EncryptedCiphertext, r.WrappedDataKey, r.KekFingerprint, r.MaskedHint, r.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetSecretRef(ctx context.Context, id uuid.UUID) (*domain.SecretRef, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, provider, vault_key, secret_type, encrypted_ciphertext,
		       wrapped_data_key, kek_fingerprint, masked_hint, created_by, revoked_at, created_at, updated_at
		FROM secret_references WHERE id = $1`, id)
	var r domain.SecretRef
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.Provider, &r.VaultKey, &r.SecretType,
		&r.EncryptedCiphertext, &r.WrappedDataKey, &r.KekFingerprint, &r.MaskedHint,
		&r.CreatedBy, &r.RevokedAt, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) UpdateSecretValue(ctx context.Context, id uuid.UUID, ciphertext, wrappedKey []byte, kekFingerprint, maskedHint string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE secret_references
		SET encrypted_ciphertext = $2, wrapped_data_key = $3, kek_fingerprint = $4,
		    masked_hint = $5, revoked_at = NULL, updated_at = now()
		WHERE id = $1`, id, ciphertext, wrappedKey, kekFingerprint, maskedHint)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RevokeSecretRef marks the secret revoked and wipes the ciphertext, keeping a
// tombstone (metadata only) per the retention policy.
func (s *Store) RevokeSecretRef(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE secret_references
		SET revoked_at = now(), encrypted_ciphertext = ''::bytea, wrapped_data_key = ''::bytea, updated_at = now()
		WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

var _ ports.SecretRepository = (*Store)(nil)
