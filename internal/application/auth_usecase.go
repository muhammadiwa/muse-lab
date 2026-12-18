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
	vault  ports.Vault // TOTP secret envelope; nil disables MFA enrollment
}

// SetVault wires the secret vault used to envelope-encrypt TOTP secrets.
func (u *AuthUseCase) SetVault(v ports.Vault) { u.vault = v }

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
	// TOTPCode / RecoveryCode are required when MFA is enabled.
	TOTPCode     string
	RecoveryCode string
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
	if user.MFAEnabled {
		if err := u.verifyMFA(ctx, user, in.TOTPCode, in.RecoveryCode); err != nil {
			return nil, err
		}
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

// Refresh validates a refresh token and issues a rotated access+refresh
// pair. The presented refresh token is denylisted (rotation); presenting
// an already-rotated token again is treated as theft and revokes every
// session for the user.
func (u *AuthUseCase) Refresh(ctx context.Context, refreshToken string) (*RefreshResult, error) {
	claims, err := u.tokens.VerifyRefresh(ctx, refreshToken)
	if err != nil {
		return nil, domain.ErrUnauthenticated
	}
	if reason, rerr := u.users.RevokedTokenReason(ctx, claims.TokenID); rerr == nil && reason != "" {
		if reason == "rotated" {
			_, _ = u.users.BumpTokenVersion(ctx, claims.UserID)
			u.audit.Record(ctx, &ports.AuditEvent{
				ActorType: "user", ActorID: claims.UserID.String(), Action: "user.refresh_token_reuse",
				ResourceType: "user", ResourceID: claims.UserID.String(), Result: "denied",
				TraceID: TraceIDFrom(ctx),
			})
		}
		return nil, domain.ErrUnauthenticated
	}
	user, err := u.users.GetUserByID(ctx, claims.UserID)
	if err != nil || user.Status != domain.UserStatusActive || claims.Version != user.TokenVersion {
		return nil, domain.ErrUnauthenticated
	}
	_ = u.users.RevokeToken(ctx, user.ID, claims.TokenID, "rotated", claims.ExpiresAt)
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

// CheckSession reports whether an access token is still valid: the
// stored token_version must match (revoke-all / password change bump it)
// and the token id must not be denylisted (server-side logout).
func (u *AuthUseCase) CheckSession(ctx context.Context, userID uuid.UUID, version int, tokenID string) bool {
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil || user.Status != domain.UserStatusActive || user.TokenVersion != version {
		return false
	}
	reason, err := u.users.RevokedTokenReason(ctx, tokenID)
	return err == nil && reason == ""
}

// Logout revokes the presented access and refresh tokens server-side so
// they stop working immediately, not just in the browser tab. Either
// token may be empty/invalid; logout is idempotent and always succeeds
// for a well-formed request.
func (u *AuthUseCase) Logout(ctx context.Context, accessToken, refreshToken string) {
	var userID uuid.UUID
	if claims, err := u.tokens.Verify(ctx, accessToken); err == nil {
		userID = claims.UserID
		_ = u.users.RevokeToken(ctx, claims.UserID, claims.TokenID, "logout", claims.ExpiresAt)
	}
	if claims, err := u.tokens.VerifyRefresh(ctx, refreshToken); err == nil {
		userID = claims.UserID
		_ = u.users.RevokeToken(ctx, claims.UserID, claims.TokenID, "logout", claims.ExpiresAt)
	}
	if userID != uuid.Nil {
		u.audit.Record(ctx, &ports.AuditEvent{
			ActorType: "user", ActorID: userID.String(), Action: "user.logged_out",
			ResourceType: "user", ResourceID: userID.String(), Result: "success",
			TraceID: TraceIDFrom(ctx),
		})
	}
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
// bumps token_version so every OTHER session is revoked. The current
// session is re-issued a fresh token pair at the new version so the
// user is not logged out of the tab they just secured.
func (u *AuthUseCase) ChangePassword(ctx context.Context, userID uuid.UUID, current, next string) (*AuthSession, error) {
	if len(next) < 8 {
		return nil, domain.ErrInvalidInput
	}
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	ok, err := u.hasher.Verify(ctx, current, user.PasswordHash)
	if err != nil || !ok {
		return nil, domain.ErrUnauthenticated
	}
	hash, err := u.hasher.Hash(ctx, next)
	if err != nil {
		return nil, err
	}
	version, err := u.users.UpdatePasswordHash(ctx, userID, hash)
	if err != nil {
		return nil, err
	}
	access, accessExp, err := u.tokens.IssueAccessToken(ctx, userID, version)
	if err != nil {
		return nil, err
	}
	refresh, _, err := u.tokens.IssueRefreshToken(ctx, userID, version)
	if err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: userID.String(), Action: "user.password_changed",
		ResourceType: "user", ResourceID: userID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return &AuthSession{UserID: userID, AccessToken: access, AccessExpiry: accessExp, RefreshToken: refresh}, nil
}

// --- MFA (TOTP) ---

// MFAStatus is the enrollment state shown in Settings.
type MFAStatus struct {
	Enabled           bool
	Pending           bool
	RecoveryCodesLeft int
}

func (u *AuthUseCase) MFAStatus(ctx context.Context, userID uuid.UUID) (*MFAStatus, error) {
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	left, err := u.users.CountRecoveryCodes(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &MFAStatus{
		Enabled:           user.MFAEnabled,
		Pending:           len(user.MFAPendingCiphertext) > 0,
		RecoveryCodesLeft: left,
	}, nil
}

// MFASetupResult carries the one-time enrollment secret.
type MFASetupResult struct {
	Secret     string // base32, shown once for manual entry
	OTPAuthURI string
}

// SetupMFA starts enrollment: password confirmation required, the new
// secret is stored envelope-encrypted as pending until EnableMFA
// verifies a code from the authenticator.
func (u *AuthUseCase) SetupMFA(ctx context.Context, userID uuid.UUID, password string) (*MFASetupResult, error) {
	if u.vault == nil {
		return nil, domain.ErrConflict
	}
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	ok, err := u.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil || !ok {
		return nil, domain.ErrUnauthenticated
	}
	if user.MFAEnabled {
		return nil, domain.ErrConflict
	}
	secret, encoded, err := generateTOTPSecret()
	if err != nil {
		return nil, err
	}
	ciphertext, wrapped, err := u.vault.Encrypt(secret)
	if err != nil {
		return nil, err
	}
	if err := u.users.SetMFAPending(ctx, userID, ciphertext, wrapped); err != nil {
		return nil, err
	}
	uri := "otpauth://totp/Muse%20Lab:" + user.Email +
		"?secret=" + encoded + "&issuer=Muse%20Lab&algorithm=SHA1&digits=6&period=30"
	return &MFASetupResult{Secret: encoded, OTPAuthURI: uri}, nil
}

// EnableMFA verifies a code against the pending secret, activates MFA,
// and returns single-use recovery codes (shown exactly once).
func (u *AuthUseCase) EnableMFA(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	if u.vault == nil {
		return nil, domain.ErrConflict
	}
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(user.MFAPendingCiphertext) == 0 {
		return nil, domain.ErrConflict
	}
	secret, err := u.vault.Decrypt(user.MFAPendingCiphertext, user.MFAPendingWrappedKey)
	if err != nil {
		return nil, err
	}
	if !verifyTOTP(secret, code, time.Now()) {
		return nil, domain.ErrUnauthenticated
	}
	plain, hashes, err := generateRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := u.users.EnableMFA(ctx, userID, hashes); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: userID.String(), Action: "user.mfa_enabled",
		ResourceType: "user", ResourceID: userID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return plain, nil
}

// DisableMFA requires the password and a valid TOTP/recovery code.
func (u *AuthUseCase) DisableMFA(ctx context.Context, userID uuid.UUID, password, code, recoveryCode string) error {
	user, err := u.users.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	ok, err := u.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthenticated
	}
	if user.MFAEnabled {
		if err := u.verifyMFA(ctx, user, code, recoveryCode); err != nil {
			return err
		}
	}
	if err := u.users.DisableMFA(ctx, userID); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		ActorType: "user", ActorID: userID.String(), Action: "user.mfa_disabled",
		ResourceType: "user", ResourceID: userID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

// verifyMFA checks a TOTP code, or consumes a recovery code.
// ErrMFARequired means no code was presented at all.
func (u *AuthUseCase) verifyMFA(ctx context.Context, user *domain.User, code, recoveryCode string) error {
	if strings.TrimSpace(code) == "" && strings.TrimSpace(recoveryCode) == "" {
		return domain.ErrMFARequired
	}
	if strings.TrimSpace(recoveryCode) != "" {
		consumed, err := u.users.ConsumeRecoveryCode(ctx, user.ID, hashRecoveryCode(recoveryCode))
		if err != nil {
			return err
		}
		if !consumed {
			return domain.ErrUnauthenticated
		}
		return nil
	}
	if u.vault == nil || len(user.MFASecretCiphertext) == 0 {
		return domain.ErrUnauthenticated
	}
	secret, err := u.vault.Decrypt(user.MFASecretCiphertext, user.MFASecretWrappedKey)
	if err != nil {
		return err
	}
	if !verifyTOTP(secret, code, time.Now()) {
		return domain.ErrUnauthenticated
	}
	return nil
}
