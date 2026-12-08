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
}

// TokenManager issues and verifies short-lived access tokens and rotating
// refresh tokens.
type TokenManager interface {
	IssueAccessToken(ctx context.Context, userID uuid.UUID) (token string, exp time.Time, err error)
	IssueRefreshToken(ctx context.Context, userID uuid.UUID) (token string, exp time.Time, err error)
	Verify(ctx context.Context, token string) (*TokenClaims, error)
	VerifyRefresh(ctx context.Context, token string) (*TokenClaims, error)
}
