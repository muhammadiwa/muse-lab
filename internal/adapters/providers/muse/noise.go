package muse

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
)

// Noise_XX_25519_AESGCM_SHA256 initiator + stateless transport,
// mirroring the reference handshake (snow Builder, empty prologue).
// Derived directly from the Noise Protocol Framework specification:
// symmetric state with MixHash/MixKey/EncryptAndHash/DecryptAndHash,
// XX pattern ( -> e ; <- ee, s, es ; -> se ), then Split into
// stateless transport keys with per-direction nonces starting at 0.

const noiseProtocolName = "Noise_XX_25519_AESGCM_SHA256"

var errNoiseHandshake = errors.New("muse: noise handshake failed")

type cipherState struct {
	k     []byte
	nonce uint64
}

func (c *cipherState) setKey(nonce uint64, key []byte) {
	c.k = append([]byte(nil), key...)
	c.nonce = nonce
}

func noiseNonce(n uint64) []byte {
	out := make([]byte, 12)
	for i := 0; i < 8; i++ {
		out[11-i] = byte(n >> (8 * i))
	}
	return out
}

func (c *cipherState) encrypt(nonce uint64, ad, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(c.k)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nil, noiseNonce(nonce), plaintext, ad), nil
}

func (c *cipherState) decrypt(nonce uint64, ad, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(c.k)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, noiseNonce(nonce), ciphertext, ad)
}

type symmetricState struct {
	h  [32]byte
	ck [32]byte
	cs cipherState
}

func newSymmetricState(protocolName string, prologue []byte) *symmetricState {
	s := &symmetricState{}
	if len(protocolName) <= 32 {
		copy(s.h[:], protocolName)
	} else {
		s.h = sha256.Sum256([]byte(protocolName))
	}
	s.ck = s.h
	s.mixHash(prologue)
	return s
}

func (s *symmetricState) mixHash(data []byte) {
	buf := make([]byte, 0, 32+len(data))
	buf = append(buf, s.h[:]...)
	buf = append(buf, data...)
	s.h = sha256.Sum256(buf)
}

// hkdf2 runs HKDF(salt=ck, ikm, info="") and returns the first two
// 32-byte outputs.
func (s *symmetricState) hkdf2(ikm []byte) (out1, out2 []byte, err error) {
	r := hkdf.New(sha256.New, ikm, s.ck[:], nil)
	out := make([]byte, 64)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, nil, err
	}
	return out[:32], out[32:], nil
}

func (s *symmetricState) mixKey(ikm []byte) error {
	ck, tempK, err := s.hkdf2(ikm)
	if err != nil {
		return err
	}
	copy(s.ck[:], ck)
	s.cs.setKey(0, tempK)
	return nil
}

func (s *symmetricState) encryptAndHash(plaintext []byte) ([]byte, error) {
	var ciphertext []byte
	if s.cs.k != nil {
		ct, err := s.cs.encrypt(s.cs.nonce, s.h[:], plaintext)
		if err != nil {
			return nil, err
		}
		ciphertext = ct
		s.cs.nonce++
	} else {
		ciphertext = append([]byte(nil), plaintext...)
	}
	s.mixHash(ciphertext)
	return ciphertext, nil
}

func (s *symmetricState) decryptAndHash(ciphertext []byte) ([]byte, error) {
	// Per spec: decrypt with the current h as AD first, then MixHash
	// the ciphertext (mirrors encryptAndHash order).
	if s.cs.k == nil {
		s.mixHash(ciphertext)
		return append([]byte(nil), ciphertext...), nil
	}
	pt, err := s.cs.decrypt(s.cs.nonce, s.h[:], ciphertext)
	if err != nil {
		return nil, err
	}
	s.cs.nonce++
	s.mixHash(ciphertext)
	return pt, nil
}

func (s *symmetricState) split() (sendKey, recvKey []byte, err error) {
	k1, k2, err := s.hkdf2(nil)
	if err != nil {
		return nil, nil, err
	}
	return append([]byte(nil), k1...), append([]byte(nil), k2...), nil
}

// noiseInitiator is a one-shot XX handshake initiator.
type noiseInitiator struct {
	ss        *symmetricState
	ePriv     []byte
	ePub      []byte
	sPriv     []byte
	sPub      []byte
	re        []byte
	rs        []byte
	sendState cipherState
	recvState cipherState
}

func newNoiseInitiator() (*noiseInitiator, error) {
	ePriv := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, ePriv); err != nil {
		return nil, err
	}
	ePub, err := curve25519.X25519(ePriv, curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	sPriv := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, sPriv); err != nil {
		return nil, err
	}
	sPub, err := curve25519.X25519(sPriv, curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	ni := &noiseInitiator{
		ss:    newSymmetricState(noiseProtocolName, nil),
		ePriv: ePriv,
		ePub:  ePub,
		sPriv: sPriv,
		sPub:  sPub,
	}
	return ni, nil
}

// writeMsg1 produces handshake message 1 (-> e) with empty payload.
func (n *noiseInitiator) writeMsg1() ([]byte, error) {
	n.ss.mixHash(n.ePub)
	payloadCT, err := n.ss.encryptAndHash(nil)
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), n.ePub...)
	out = append(out, payloadCT...)
	return out, nil
}

// readMsg2 processes handshake message 2 (<- ee, s, es). It returns
// the decrypted payload for the caller's confidential-marker check.
func (n *noiseInitiator) readMsg2(msg []byte) ([]byte, error) {
	if len(msg) < 32+48 {
		return nil, errNoiseHandshake
	}
	n.re = append([]byte(nil), msg[:32]...)
	n.ss.mixHash(n.re)
	ee, err := curve25519.X25519(n.ePriv, n.re)
	if err != nil {
		return nil, errNoiseHandshake
	}
	if err := n.ss.mixKey(ee); err != nil {
		return nil, err
	}
	rs, err := n.ss.decryptAndHash(msg[32:80])
	if err != nil {
		return nil, errNoiseHandshake
	}
	if len(rs) != 32 {
		return nil, errNoiseHandshake
	}
	n.rs = rs
	es, err := curve25519.X25519(n.ePriv, n.rs)
	if err != nil {
		return nil, errNoiseHandshake
	}
	if err := n.ss.mixKey(es); err != nil {
		return nil, err
	}
	payload, err := n.ss.decryptAndHash(msg[80:])
	if err != nil {
		return nil, errNoiseHandshake
	}
	return payload, nil
}

// writeMsg3 produces handshake message 3 (-> s, se): the initiator
// static public key encrypted under the current key, then MixKey(se),
// then the (empty) payload. Omitting the static transmission is the
// classic XX bug — the responder cannot derive the se secret.
func (n *noiseInitiator) writeMsg3() ([]byte, error) {
	staticCT, err := n.ss.encryptAndHash(n.sPub)
	if err != nil {
		return nil, err
	}
	se, err := curve25519.X25519(n.sPriv, n.re)
	if err != nil {
		return nil, errNoiseHandshake
	}
	if err := n.ss.mixKey(se); err != nil {
		return nil, err
	}
	payloadCT, err := n.ss.encryptAndHash(nil)
	if err != nil {
		return nil, err
	}
	return append(staticCT, payloadCT...), nil
}

// intoTransportMode splits the handshake state into stateless
// transport keys (send = initiator key, recv = responder key).
func (n *noiseInitiator) intoTransportMode() error {
	sendKey, recvKey, err := n.ss.split()
	if err != nil {
		return err
	}
	n.sendState.setKey(0, sendKey)
	n.recvState.setKey(0, recvKey)
	return nil
}

// encryptTransport encrypts one stateless transport message with an
// explicit nonce (associated data is empty, per snow's stateless
// transport mode as used by the reference).
func (n *noiseInitiator) encryptTransport(nonce uint64, plaintext []byte) ([]byte, error) {
	return n.sendState.encrypt(nonce, nil, plaintext)
}

func (n *noiseInitiator) decryptTransport(nonce uint64, ciphertext []byte) ([]byte, error) {
	return n.recvState.decrypt(nonce, nil, ciphertext)
}
