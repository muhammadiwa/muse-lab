package security

import (
	"context"
	"testing"
)

func TestArgon2HasherRoundtrip(t *testing.T) {
	h := NewArgon2Hasher()
	ctx := context.Background()

	hash, err := h.Hash(ctx, "correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}

	ok, err := h.Verify(ctx, "correct horse battery staple", hash)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !ok {
		t.Fatal("expected password to verify")
	}

	ok, err = h.Verify(ctx, "wrong password", hash)
	if err != nil {
		t.Fatalf("verify wrong: %v", err)
	}
	if ok {
		t.Fatal("expected wrong password to fail")
	}
}

func TestArgon2HasherRejectsMalformed(t *testing.T) {
	h := NewArgon2Hasher()
	if _, err := h.Verify(context.Background(), "x", "not-a-hash"); err == nil {
		t.Fatal("expected error for malformed hash")
	}
}
