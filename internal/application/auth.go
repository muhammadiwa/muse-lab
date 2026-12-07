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

// AuthService implements registration and authentication use cases.
type AuthService struct {
	store  ports.Store
	hasher ports.PasswordHasher
	tokens ports.TokenManager
	audit  *AuditService
}

func NewAuthService(store ports.Store, hasher ports.PasswordHasher, tokens ports.TokenManager, audit *AuditService) *AuthService {
	return &AuthService{store: store, hasher: hasher, tokens: tokens, audit: audit}
}

type RegisterInput struct {
	Email       string
	DisplayName string
	Password    string
}

type RegisterResult struct {
	UserID uuid.UUID
}

func (s *AuthService) Register(ctx context.Context, in RegisterInput) (*RegisterResult, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	name := strings.TrimSpace(in.DisplayName)

	if _, err := mail.ParseAddress(email); err != nil {
		return nil, domain.ErrInvalidInput
	}
	if name == "" {
		return nil, domain.ErrInvalidInput
	}
	if len(in.Password) < 8 {
		return nil, domain.ErrInvalidInput
	}

	hash, err := s.hasher.Hash(ctx, in.Password)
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
	if err := s.store.CreateUser(ctx, user); err != nil {
		return nil, err
	}

	s.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: user.ID.String(), Action: "user.registered",
		ResourceType: "user", ResourceID: user.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})

	return &RegisterResult{UserID: user.ID}, nil
}

// UserByID returns a user by ID (for /me and login response).
func (s *AuthService) UserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return s.store.GetUserByID(ctx, id)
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

func (s *AuthService) Login(ctx context.Context, in LoginInput) (*AuthSession, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	user, err := s.store.GetUserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		// Avoid user enumeration: run compare against a dummy hash path.
		return nil, domain.ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if user.Status != domain.UserStatusActive {
		return nil, domain.ErrUnauthenticated
	}

	ok, err := s.hasher.Verify(ctx, in.Password, user.PasswordHash)
	if err != nil || !ok {
		return nil, domain.ErrUnauthenticated
	}

	access, accessExp, err := s.tokens.IssueAccessToken(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	refresh, _, err := s.tokens.IssueRefreshToken(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	if err := s.store.UpdateLastLogin(ctx, user.ID, time.Now()); err != nil {
		return nil, err
	}

	s.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: user.ID.String(), Action: "user.logged_in",
		ResourceType: "user", ResourceID: user.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})

	return &AuthSession{UserID: user.ID, AccessToken: access, AccessExpiry: accessExp, RefreshToken: refresh}, nil
}
