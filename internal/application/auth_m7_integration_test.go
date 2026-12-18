package application

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/security"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M7 single-account security: server-side logout, refresh rotation with
// reuse detection, password change revoking other sessions, TOTP MFA.
func setupAuthM7(t *testing.T) (*AuthUseCase, string, string) {
	t.Helper()
	h := setupOps(t)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x6d}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	tokens := security.NewHMACTokenManager("m7-test-secret-0123456789abcdef0123", "muse-creative-lab", 15*time.Minute, 7*24*time.Hour)
	auth := NewAuthUseCase(h.store, security.NewArgon2Hasher(), tokens, NewAuditService(h.store, nil))
	auth.SetVault(v)
	email := "m7-" + uuid.NewString()[:8] + "@test.local"
	password := "password-awal-123"
	if _, err := auth.Register(h.ctx, RegisterInput{Email: email, DisplayName: "M7", Password: password}); err != nil {
		t.Fatalf("register: %v", err)
	}
	_ = h
	return auth, email, password
}

func TestAuthLogoutRevokesTokensIntegration(t *testing.T) {
	auth, email, password := setupAuthM7(t)
	ctx := context.Background()
	sess, err := auth.Login(ctx, LoginInput{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	claims, err := auth.tokens.Verify(ctx, sess.AccessToken)
	if err != nil {
		t.Fatalf("verify access: %v", err)
	}
	if !auth.CheckSession(ctx, sess.UserID, claims.Version, claims.TokenID) {
		t.Fatal("session should be valid before logout")
	}
	auth.Logout(ctx, sess.AccessToken, sess.RefreshToken)
	if auth.CheckSession(ctx, sess.UserID, claims.Version, claims.TokenID) {
		t.Fatal("access token still valid after server-side logout")
	}
	if _, err := auth.Refresh(ctx, sess.RefreshToken); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("refresh after logout err = %v, want unauthenticated", err)
	}
	// Logout is idempotent.
	auth.Logout(ctx, sess.AccessToken, sess.RefreshToken)
}

func TestAuthRefreshRotationReuseIntegration(t *testing.T) {
	auth, email, password := setupAuthM7(t)
	ctx := context.Background()
	sess, err := auth.Login(ctx, LoginInput{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	rotated, err := auth.Refresh(ctx, sess.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if rotated.RefreshToken == sess.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	// Reusing the rotated-out token = theft signal: all sessions die,
	// including the legitimately rotated pair.
	if _, err := auth.Refresh(ctx, sess.RefreshToken); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("reuse err = %v, want unauthenticated", err)
	}
	if _, err := auth.Refresh(ctx, rotated.RefreshToken); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("rotated token after reuse err = %v, want unauthenticated (all revoked)", err)
	}
	claims, err := auth.tokens.Verify(ctx, rotated.AccessToken)
	if err != nil {
		t.Fatalf("verify rotated access: %v", err)
	}
	if auth.CheckSession(ctx, rotated.UserID, claims.Version, claims.TokenID) {
		t.Fatal("access token survived refresh-reuse revocation")
	}
	// A fresh login still works.
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password}); err != nil {
		t.Fatalf("login after reuse revocation: %v", err)
	}
}

func TestAuthChangePasswordRevokesOtherSessionsIntegration(t *testing.T) {
	auth, email, password := setupAuthM7(t)
	ctx := context.Background()
	sessionA, err := auth.Login(ctx, LoginInput{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login A: %v", err)
	}
	sessionB, err := auth.Login(ctx, LoginInput{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login B: %v", err)
	}
	renewed, err := auth.ChangePassword(ctx, sessionA.UserID, password, "password-baru-456")
	if err != nil {
		t.Fatalf("change password: %v", err)
	}
	claimsB, _ := auth.tokens.Verify(ctx, sessionB.AccessToken)
	if auth.CheckSession(ctx, sessionB.UserID, claimsB.Version, claimsB.TokenID) {
		t.Fatal("other session survived password change")
	}
	if _, err := auth.Refresh(ctx, sessionB.RefreshToken); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("other refresh err = %v, want unauthenticated", err)
	}
	claimsNew, _ := auth.tokens.Verify(ctx, renewed.AccessToken)
	if !auth.CheckSession(ctx, renewed.UserID, claimsNew.Version, claimsNew.TokenID) {
		t.Fatal("renewed current session should stay valid")
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("old password login err = %v, want unauthenticated", err)
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: "password-baru-456"}); err != nil {
		t.Fatalf("new password login: %v", err)
	}
}

func TestAuthMFAIntegration(t *testing.T) {
	auth, email, password := setupAuthM7(t)
	ctx := context.Background()
	sess, err := auth.Login(ctx, LoginInput{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	setup, err := auth.SetupMFA(ctx, sess.UserID, password)
	if err != nil {
		t.Fatalf("setup mfa: %v", err)
	}
	secret, err := totpBase32.DecodeString(setup.Secret)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	if _, err := auth.EnableMFA(ctx, sess.UserID, "000000"); !errors.Is(err, domain.ErrUnauthenticated) {
		// 000000 could theoretically be the live code (1/1e6); accept success path check below.
		if totpCode(secret, time.Now()) != "000000" {
			t.Fatalf("enable with wrong code err = %v, want unauthenticated", err)
		}
	}
	codes, err := auth.EnableMFA(ctx, sess.UserID, totpCode(secret, time.Now()))
	if err != nil {
		t.Fatalf("enable mfa: %v", err)
	}
	if len(codes) != 8 {
		t.Fatalf("recovery codes = %d, want 8", len(codes))
	}
	// Login without code -> MFA_REQUIRED; wrong code -> unauthenticated.
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password}); !errors.Is(err, domain.ErrMFARequired) {
		t.Fatalf("login without MFA err = %v, want ErrMFARequired", err)
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password, TOTPCode: "999999"}); err == nil {
		if totpCode(secret, time.Now()) != "999999" {
			t.Fatal("login with wrong TOTP succeeded")
		}
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password, TOTPCode: totpCode(secret, time.Now())}); err != nil {
		t.Fatalf("login with TOTP: %v", err)
	}
	// Recovery code works exactly once.
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password, RecoveryCode: codes[0]}); err != nil {
		t.Fatalf("login with recovery code: %v", err)
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password, RecoveryCode: codes[0]}); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("recovery code reuse err = %v, want unauthenticated", err)
	}
	status, err := auth.MFAStatus(ctx, sess.UserID)
	if err != nil || !status.Enabled || status.RecoveryCodesLeft != 7 {
		t.Fatalf("mfa status = %+v err=%v, want enabled with 7 codes left", status, err)
	}
	// Disable requires password + code; afterwards plain login works.
	if err := auth.DisableMFA(ctx, sess.UserID, password, totpCode(secret, time.Now()), ""); err != nil {
		t.Fatalf("disable mfa: %v", err)
	}
	if _, err := auth.Login(ctx, LoginInput{Email: email, Password: password}); err != nil {
		t.Fatalf("login after MFA disable: %v", err)
	}
}

func TestTOTPVector(t *testing.T) {
	// RFC 6238 Appendix B: secret "12345678901234567890", T=59 -> 94287082 (8 digits) -> 287082 (6).
	secret := []byte("12345678901234567890")
	if got := totpCode(secret, time.Unix(59, 0)); got != "287082" {
		t.Fatalf("totpCode RFC vector = %s, want 287082", got)
	}
	if !verifyTOTP(secret, "287082", time.Unix(59, 0)) {
		t.Fatal("verifyTOTP rejected RFC vector")
	}
	if verifyTOTP(secret, "287083", time.Unix(59, 0)) {
		t.Fatal("verifyTOTP accepted wrong code")
	}
}
