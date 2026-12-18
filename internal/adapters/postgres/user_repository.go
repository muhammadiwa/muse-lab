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

// --- UserRepository ---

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
	row := s.pool.QueryRow(ctx, userSelect+` WHERE email = $1`, email)
	return scanUser(row)
}

func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	row := s.pool.QueryRow(ctx, userSelect+` WHERE id = $1`, id)
	return scanUser(row)
}

func (s *Store) UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = $2, updated_at = now() WHERE id = $1`, id, at)
	return err
}

const userSelect = `
	SELECT id, email, display_name, password_hash, mfa_enabled, status,
	       last_login_at, created_at, updated_at, token_version,
	       mfa_secret_ciphertext, mfa_secret_wrapped_key,
	       mfa_pending_ciphertext, mfa_pending_wrapped_key
	FROM users`

func scanUser(row rowScanner) (*domain.User, error) {
	var u domain.User
	var status string
	var pwHash *string
	var lastLogin *time.Time
	err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &pwHash, &u.MFAEnabled,
		&status, &lastLogin, &u.CreatedAt, &u.UpdatedAt, &u.TokenVersion,
		&u.MFASecretCiphertext, &u.MFASecretWrappedKey,
		&u.MFAPendingCiphertext, &u.MFAPendingWrappedKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if pwHash != nil {
		u.PasswordHash = *pwHash
	}
	u.Status = domain.UserStatus(status)
	u.LastLoginAt = lastLogin
	return &u, nil
}

func (s *Store) UpdateDisplayName(ctx context.Context, id uuid.UUID, name string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE users SET display_name=$2, updated_at=now() WHERE id=$1`, id, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdatePasswordHash(ctx context.Context, id uuid.UUID, hash string) (int, error) {
	var version int
	err := s.pool.QueryRow(ctx, `
		UPDATE users SET password_hash=$2, token_version=token_version+1, updated_at=now()
		WHERE id=$1 RETURNING token_version`, id, hash).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return version, err
}

func (s *Store) BumpTokenVersion(ctx context.Context, id uuid.UUID) (int, error) {
	var version int
	err := s.pool.QueryRow(ctx, `
		UPDATE users SET token_version=token_version+1, updated_at=now()
		WHERE id=$1 RETURNING token_version`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return version, err
}

// RevokeToken denylists a token id until its natural expiry.
func (s *Store) RevokeToken(ctx context.Context, userID uuid.UUID, jti, reason string, expiresAt time.Time) error {
	if jti == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO revoked_tokens (jti, user_id, reason, expires_at)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (jti) DO NOTHING`, jti, userID, reason, expiresAt)
	return err
}

func (s *Store) RevokedTokenReason(ctx context.Context, jti string) (string, error) {
	if jti == "" {
		return "", nil
	}
	// Lazy prune: expired denylist rows are useless (the token itself
	// is expired too).
	_, _ = s.pool.Exec(ctx, `DELETE FROM revoked_tokens WHERE expires_at < now()`)
	var reason string
	err := s.pool.QueryRow(ctx,
		`SELECT reason FROM revoked_tokens WHERE jti=$1`, jti).Scan(&reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return reason, err
}

func (s *Store) SetMFAPending(ctx context.Context, userID uuid.UUID, ciphertext, wrappedKey []byte) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET mfa_pending_ciphertext=$2, mfa_pending_wrapped_key=$3, updated_at=now()
		WHERE id=$1`, userID, ciphertext, wrappedKey)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// EnableMFA promotes the pending secret to active and replaces the
// recovery-code set atomically.
func (s *Store) EnableMFA(ctx context.Context, userID uuid.UUID, recoveryCodeHashes []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE users SET mfa_enabled=true,
		    mfa_secret_ciphertext=mfa_pending_ciphertext,
		    mfa_secret_wrapped_key=mfa_pending_wrapped_key,
		    mfa_pending_ciphertext=NULL, mfa_pending_wrapped_key=NULL,
		    updated_at=now()
		WHERE id=$1 AND mfa_pending_ciphertext IS NOT NULL`, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, userID); err != nil {
		return err
	}
	for _, hash := range recoveryCodeHashes {
		if _, err := tx.Exec(ctx,
			`INSERT INTO mfa_recovery_codes (user_id, code_hash) VALUES ($1,$2)`,
			userID, hash); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) DisableMFA(ctx context.Context, userID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		UPDATE users SET mfa_enabled=false, mfa_secret_ciphertext=NULL,
		    mfa_secret_wrapped_key=NULL, mfa_pending_ciphertext=NULL,
		    mfa_pending_wrapped_key=NULL, updated_at=now()
		WHERE id=$1`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id=$1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ConsumeRecoveryCode(ctx context.Context, userID uuid.UUID, codeHash string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE mfa_recovery_codes SET used_at=now()
		WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, userID, codeHash)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) CountRecoveryCodes(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM mfa_recovery_codes WHERE user_id=$1 AND used_at IS NULL`,
		userID).Scan(&n)
	return n, err
}

var _ ports.UserRepository = (*Store)(nil)
