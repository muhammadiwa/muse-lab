package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// UserRepository persists platform identities (not workspace-scoped).
type UserRepository interface {
	CreateUser(ctx context.Context, u *domain.User) error
	GetUserByEmail(ctx context.Context, email string) (*domain.User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error
	UpdateDisplayName(ctx context.Context, id uuid.UUID, name string) error
	// UpdatePasswordHash also bumps token_version (other sessions die)
	// and returns the new token_version so the current session can be
	// re-issued immediately.
	UpdatePasswordHash(ctx context.Context, id uuid.UUID, hash string) (int, error)
	// BumpTokenVersion revokes every outstanding token for the user.
	BumpTokenVersion(ctx context.Context, id uuid.UUID) (int, error)

	// RevokeToken denylists one token id (server-side logout, refresh
	// rotation). Reason: logout | rotated | password_change.
	RevokeToken(ctx context.Context, userID uuid.UUID, jti, reason string, expiresAt time.Time) error
	// RevokedTokenReason returns the revocation reason for a token id,
	// or "" when it is not revoked. Expired rows are pruned lazily.
	RevokedTokenReason(ctx context.Context, jti string) (string, error)

	// MFA (TOTP): pending enrollment secret, activation, disable, and
	// single-use recovery codes (hashes only).
	SetMFAPending(ctx context.Context, userID uuid.UUID, ciphertext, wrappedKey []byte) error
	EnableMFA(ctx context.Context, userID uuid.UUID, recoveryCodeHashes []string) error
	DisableMFA(ctx context.Context, userID uuid.UUID) error
	// ConsumeRecoveryCode marks one unused recovery code used; reports
	// whether it matched.
	ConsumeRecoveryCode(ctx context.Context, userID uuid.UUID, codeHash string) (bool, error)
	CountRecoveryCodes(ctx context.Context, userID uuid.UUID) (int, error)
}
