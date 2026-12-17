package application

import (
	"bytes"
	"errors"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestBackupCryptoRoundTrip(t *testing.T) {
	plain := []byte(`{"hello":"workspace"}`)
	env, err := encryptBackup(plain, "password-uji-123")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if bytes.Contains(env, plain) {
		t.Fatalf("envelope leaks plaintext")
	}
	got, err := decryptBackup(env, "password-uji-123")
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip = %s", got)
	}
	if _, err := decryptBackup(env, "password-salah-123"); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("wrong password err = %v, want ErrUnauthenticated", err)
	}
	if _, err := encryptBackup(plain, "short"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("short password err = %v", err)
	}
	tampered := bytes.Replace(env, []byte("argon2id"), []byte("argon2ix"), 1)
	if _, err := decryptBackup(tampered, "password-uji-123"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("tampered envelope err = %v", err)
	}
}
