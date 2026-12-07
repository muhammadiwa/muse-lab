// Package vault implements envelope encryption for secrets stored in the
// database. Plaintext never leaves this package: callers receive ciphertext
// plus a wrapped data key, and the KEK fingerprint for rotation tracking.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

var ErrDecrypt = errors.New("vault: decrypt failed")

// Envelope is an AES-256-GCM envelope encryptor keyed by a KEK.
type Envelope struct {
	kek         []byte
	fingerprint string
}

func NewEnvelope(kek []byte) (*Envelope, error) {
	if len(kek) != 32 {
		return nil, fmt.Errorf("vault: KEK must be 32 bytes, got %d", len(kek))
	}
	sum := sha256.Sum256(kek)
	return &Envelope{kek: kek, fingerprint: hex.EncodeToString(sum[:8])}, nil
}

// Fingerprint identifies the KEK version without exposing it.
func (e *Envelope) Fingerprint() string { return e.fingerprint }

// Encrypt seals plaintext with a fresh random data key, then wraps the data
// key with the KEK. Returns (nonce||sealed, nonce2||wrappedDataKey).
func (e *Envelope) Encrypt(plaintext []byte) (ciphertext []byte, wrappedKey []byte, err error) {
	dk := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dk); err != nil {
		return nil, nil, err
	}

	ciphertext, err = seal(dk, plaintext)
	if err != nil {
		return nil, nil, err
	}
	wrappedKey, err = seal(e.kek, dk)
	if err != nil {
		return nil, nil, err
	}
	return ciphertext, wrappedKey, nil
}

// Decrypt unwraps the data key with the KEK and opens the ciphertext.
func (e *Envelope) Decrypt(ciphertext, wrappedKey []byte) ([]byte, error) {
	dk, err := open(e.kek, wrappedKey)
	if err != nil {
		return nil, fmt.Errorf("%w: unwrap data key", ErrDecrypt)
	}
	plain, err := open(dk, ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: open ciphertext", ErrDecrypt)
	}
	return plain, nil
}

func seal(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return append(nonce, g.Seal(nil, nonce, plaintext, nil)...), nil
}

func open(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < g.NonceSize() {
		return nil, ErrDecrypt
	}
	nonce, body := sealed[:g.NonceSize()], sealed[g.NonceSize():]
	return g.Open(nil, nonce, body, nil)
}
