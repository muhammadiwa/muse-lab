package application

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Backup envelope: JSON wrapper around an AES-256-GCM ciphertext whose key
// is derived from the user password with Argon2id. The KDF parameters and
// salt travel with the file; the password never does.
const (
	backupFormat  = "muse-lab-workspace-backup"
	backupVersion = 1

	backupArgonTime    uint32 = 3
	backupArgonMemory  uint32 = 64 * 1024 // 64 MiB
	backupArgonThreads uint8  = 4
	backupKeyLen       uint32 = 32
	backupSaltLen             = 16
)

type backupEnvelope struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	KDF     struct {
		Algorithm string `json:"algorithm"`
		Time      uint32 `json:"time"`
		MemoryKiB uint32 `json:"memory_kib"`
		Threads   uint8  `json:"threads"`
		Salt      string `json:"salt"` // base64
	} `json:"kdf"`
	Cipher struct {
		Algorithm  string `json:"algorithm"`
		Nonce      string `json:"nonce"`      // base64
		Ciphertext string `json:"ciphertext"` // base64
	} `json:"cipher"`
}

func encryptBackup(plaintext []byte, password string) ([]byte, error) {
	if len(password) < 8 {
		return nil, domain.ErrInvalidInput
	}
	salt := make([]byte, backupSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key := argon2.IDKey([]byte(password), salt, backupArgonTime, backupArgonMemory, backupArgonThreads, backupKeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte(backupFormat))
	var env backupEnvelope
	env.Format = backupFormat
	env.Version = backupVersion
	env.KDF.Algorithm = "argon2id"
	env.KDF.Time = backupArgonTime
	env.KDF.MemoryKiB = backupArgonMemory
	env.KDF.Threads = backupArgonThreads
	env.KDF.Salt = base64.StdEncoding.EncodeToString(salt)
	env.Cipher.Algorithm = "aes-256-gcm"
	env.Cipher.Nonce = base64.StdEncoding.EncodeToString(nonce)
	env.Cipher.Ciphertext = base64.StdEncoding.EncodeToString(sealed)
	return json.MarshalIndent(env, "", "  ")
}

var errBackupDecrypt = errors.New("backup decrypt failed")

func decryptBackup(envelope []byte, password string) ([]byte, error) {
	if len(password) < 8 {
		return nil, domain.ErrInvalidInput
	}
	var env backupEnvelope
	if err := json.Unmarshal(envelope, &env); err != nil {
		return nil, domain.ErrInvalidInput
	}
	if env.Format != backupFormat || env.Version != backupVersion ||
		env.KDF.Algorithm != "argon2id" || env.Cipher.Algorithm != "aes-256-gcm" {
		return nil, domain.ErrInvalidInput
	}
	// Bound KDF parameters from the (untrusted) file before deriving.
	if env.KDF.Time == 0 || env.KDF.Time > 10 ||
		env.KDF.MemoryKiB < 8*1024 || env.KDF.MemoryKiB > 1024*1024 ||
		env.KDF.Threads == 0 || env.KDF.Threads > 16 {
		return nil, domain.ErrInvalidInput
	}
	salt, err := base64.StdEncoding.DecodeString(env.KDF.Salt)
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return nil, domain.ErrInvalidInput
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Cipher.Nonce)
	if err != nil {
		return nil, domain.ErrInvalidInput
	}
	sealed, err := base64.StdEncoding.DecodeString(env.Cipher.Ciphertext)
	if err != nil {
		return nil, domain.ErrInvalidInput
	}
	key := argon2.IDKey([]byte(password), salt, env.KDF.Time, env.KDF.MemoryKiB, env.KDF.Threads, backupKeyLen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, domain.ErrInvalidInput
	}
	plain, err := gcm.Open(nil, nonce, sealed, []byte(backupFormat))
	if err != nil {
		// Wrong password and tampered file are indistinguishable by design.
		return nil, fmt.Errorf("%w: %v", domain.ErrUnauthenticated, errBackupDecrypt)
	}
	return plain, nil
}
