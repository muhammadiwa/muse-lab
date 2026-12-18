package security

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHMACTokenManagerIssueVerify(t *testing.T) {
	m := NewHMACTokenManager(
		"0123456789abcdef0123456789abcdef",
		"test-issuer",
		15*time.Minute,
		168*time.Hour,
	)
	ctx := context.Background()
	uid := uuid.New()

	token, exp, err := m.IssueAccessToken(ctx, uid, 0)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if exp.Before(time.Now()) {
		t.Fatal("expiry should be in the future")
	}

	claims, err := m.Verify(ctx, token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.UserID != uid {
		t.Fatalf("user id mismatch: got %s want %s", claims.UserID, uid)
	}
}

func TestHMACTokenManagerRejectsTamperedToken(t *testing.T) {
	m := NewHMACTokenManager(
		"0123456789abcdef0123456789abcdef",
		"test-issuer",
		15*time.Minute,
		168*time.Hour,
	)
	token, _, err := m.IssueAccessToken(context.Background(), uuid.New(), 0)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	// Flip the final signature character.
	tampered := token[:len(token)-1] + string(flip(token[len(token)-1]))
	if _, err := m.Verify(context.Background(), tampered); err == nil {
		t.Fatal("expected tampered token to be rejected")
	}
}

func TestHMACTokenManagerRejectsRefreshToken(t *testing.T) {
	m := NewHMACTokenManager(
		"0123456789abcdef0123456789abcdef",
		"test-issuer",
		15*time.Minute,
		168*time.Hour,
	)
	refresh, _, err := m.IssueRefreshToken(context.Background(), uuid.New(), 0)
	if err != nil {
		t.Fatalf("issue refresh: %v", err)
	}
	if _, err := m.Verify(context.Background(), refresh); err == nil {
		t.Fatal("refresh token must not pass as access token")
	}
}

func flip(b byte) byte {
	if b == 'A' {
		return 'B'
	}
	return 'A'
}
