package application

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// AuthUseCase handles registration and authentication flows.
type AuthUseCase struct {
	users  ports.UserRepository
	hasher ports.PasswordHasher
	tokens ports.TokenManager
	audit  *AuditService
}

func NewAuthUseCase(users ports.UserRepository, hasher ports.PasswordHasher, tokens ports.TokenManager, audit *AuditService) *AuthUseCase {
	return &AuthUseCase{users: users, hasher: hasher, tokens: tokens, audit: audit}
}

type RegisterInput struct {
	Email       string
	DisplayName string
	Password    string
}

type RegisterResult struct {
	UserID uuid.UUID
}

func (u *AuthUseCase) Register(ctx context.Context, in RegisterInput) (*RegisterResult, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	name := strings.TrimSpace(in.DisplayName)

	if _, err := mail.ParseAddress(email); err != nil {
		return nil, domain.ErrInvalidInput
	}
	if name == "" || len(in.Password) < 8 {
		return nil, domain.ErrInvalidInput
	}

	hash, err := u.hasher.Hash(ctx, in.Password)
	if err != nil {
		return nil, err
	}

	user := &domain.User{
		ID:           uuid.New(),
		Email:        email,
		DisplayName:  name,
		PasswordHash: hash,
		Status:       domain.UserStatusActive,
	}
	if err := u.users.CreateUser(ctx, user); err != nil {
		return nil, err
	}

	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: user.ID.String(), Action: "user.registered",
		ResourceType: "user", ResourceID: user.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})

	return &RegisterResult{UserID: user.ID}, nil
}

type LoginInput struct {
	Email    string
	Password string
}

type AuthSession struct {
	UserID       uuid.UUID
	AccessToken  string
	AccessExpiry time.Time
	RefreshToken string
}

func (u *AuthUseCase) Login(ctx context.Context, in LoginInput) (*AuthSession, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	user, err := u.users.GetUserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if user.Status != domain.UserStatusActive {
		return nil, domain.ErrUnauthenticated
	}

	ok, err := u.hasher.Verify(ctx, in.Password, user.PasswordHash)
	if err != nil || !ok {
		return nil, domain.ErrUnauthenticated
	}

	access, accessExp, err := u.tokens.IssueAccessToken(ctx, user.ID, user.TokenVersion)
	if err != nil {
		return nil, err
	}
	refresh, _, err := u.tokens.IssueRefreshToken(ctx, user.ID, user.TokenVersion)
	if err != nil {
		return nil, err
	}

	if err := u.users.UpdateLastLogin(ctx, user.ID, time.Now()); err != nil {
		return nil, err
	}

	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: user.ID.String(), Action: "user.logged_in",
		ResourceType: "user", ResourceID: user.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})

	return &AuthSession{UserID: user.ID, AccessToken: access, AccessExpiry: accessExp, RefreshToken: refresh}, nil
}

// UserByID returns a user by ID (for /me and the login response).
func (u *AuthUseCase) UserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return u.users.GetUserByID(ctx, id)
}

// RefreshResult carries a rotated token pair.
type RefreshResult struct {
	UserID       uuid.UUID
	AccessToken  string
	AccessExpiry time.Time
	RefreshToken string
}

// Refresh validates a refresh token and issues a rotated access+refresh pair.
func (u *AuthUseCase) Refresh(ctx context.Context, refreshToken string) (*RefreshResult, error) {
	claims, err := u.tokens.VerifyRefresh(ctx, refreshToken)
	if err != nil {
		return nil, domain.ErrUnauthenticated
	}
	user, err := u.users.GetUserByID(ctx, claims.UserID)
	if err != nil || user.Status != domain.UserStatusActive || claims.Version != user.TokenVersion {
		return nil, domain.ErrUnauthenticated
	}
	access, accessExp, err := u.tokens.IssueAccessToken(ctx, user.ID, user.TokenVersion)
	if err != nil {
		return nil, err
	}
	refresh, _, err := u.tokens.IssueRefreshToken(ctx, user.ID, user.TokenVersion)
	if err != nil {
		return nil, err
	}
	return &RefreshResult{UserID: user.ID, AccessToken: access, AccessExpiry: accessExp, RefreshToken: refresh}, nil
}

// CheckSession reports whether an access token is still valid against the
// stored token_version (revoke-all-sessions / password change bump it).
func (u *AuthUseCase) CheckSession(ctx context.Context, userID uuid.UUID, version int) bool {
	user, err := u.users.GetUserByID(ctx, userID)
	return err == nil && user.Status == domain.UserStatusActive && user.TokenVersion == version
}

// UpdateProfile changes the display name (Settings > Keamanan/profil).
func (u *AuthUseCase) UpdateProfile(ctx context.Context, userID uuid.UUID, displayName string) (*domain.User, error) {
	name := strings.TrimSpace(displayName)
	if name == "" || len(name) > 120 {
		return nil, domain.ErrInvalidInput
	}
	if err := u.users.UpdateDisplayName(ctx, userID, name); err != nil {
		return nil, err
	}
	return u.users.GetUserByID(ctx, userID)
}

// ChangePassword verifies the current password, stores the new hash and
// bumps token_version so every other session is revoked.
func (u *AuthUseCase) ChangePassword(ctx context.Context, userID uuid.UUID, current, next string) error {
	if len(next) < 8 {
		return domain.ErrInvalidInput
	}
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	ok, err := u.hasher.Verify(ctx, current, user.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthenticated
	}
	hash, err := u.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	if err := u.users.UpdatePasswordHash(ctx, userID, hash); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: userID.String(), Action: "user.password_changed",
		ResourceType: "user", ResourceID: userID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}
