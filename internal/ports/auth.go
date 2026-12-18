package ports

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// PasswordHasher hashes and verifies passwords using a memory-hard algorithm.
type PasswordHasher interface {
	Hash(ctx context.Context, password string) (string, error)
	Verify(ctx context.Context, password, hash string) (bool, error)
}

// TokenClaims represents the claims embedded in an access token.
type TokenClaims struct {
	UserID    uuid.UUID
	TokenID   string
	Issuer    string
	IssuedAt  time.Time
	ExpiresAt time.Time
	// Version is the user's token_version at issue time; a mismatch
	// against the stored version means the session was revoked.
	Version int
}

// TokenManager issues and verifies short-lived access tokens and rotating
// refresh tokens.
type TokenManager interface {
	IssueAccessToken(ctx context.Context, userID uuid.UUID, version int) (token string, exp time.Time, err error)
	IssueRefreshToken(ctx context.Context, userID uuid.UUID, version int) (token string, exp time.Time, err error)
	Verify(ctx context.Context, token string) (*TokenClaims, error)
	VerifyRefresh(ctx context.Context, token string) (*TokenClaims, error)
}
