package vault

import (
	"bytes"
	"testing"
)

func TestEnvelopeRoundtrip(t *testing.T) {
	kek := bytes.Repeat([]byte{0x42}, 32)
	e, err := NewEnvelope(kek)
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	plain := []byte("session-cookie=abc123; token=xyz")
	ct, wk, err := e.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if bytes.Contains(ct, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}

	got, err := e.Decrypt(ct, wk)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("roundtrip mismatch: %q", got)
	}
}

func TestEnvelopeRejectsTamperedCiphertext(t *testing.T) {
	kek := bytes.Repeat([]byte{0x07}, 32)
	e, _ := NewEnvelope(kek)
	ct, wk, err := e.Encrypt([]byte("secret"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	ct[len(ct)-1] ^= 0xFF
	if _, err := e.Decrypt(ct, wk); err == nil {
		t.Fatal("expected tampered ciphertext to fail authentication")
	}
}

func TestEnvelopeRejectsWrongKEK(t *testing.T) {
	e1, _ := NewEnvelope(bytes.Repeat([]byte{0x01}, 32))
	e2, _ := NewEnvelope(bytes.Repeat([]byte{0x02}, 32))
	ct, wk, _ := e1.Encrypt([]byte("secret"))
	if _, err := e2.Decrypt(ct, wk); err == nil {
		t.Fatal("expected decrypt with wrong KEK to fail")
	}
	if e1.Fingerprint() == e2.Fingerprint() {
		t.Fatal("fingerprints must differ per KEK")
	}
}

func TestEnvelopeRequires32ByteKEK(t *testing.T) {
	if _, err := NewEnvelope([]byte("short")); err == nil {
		t.Fatal("expected error for short KEK")
	}
}
