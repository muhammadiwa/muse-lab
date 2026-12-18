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
	// UpdatePasswordHash also bumps token_version (other sessions die).
	UpdatePasswordHash(ctx context.Context, id uuid.UUID, hash string) error
}
