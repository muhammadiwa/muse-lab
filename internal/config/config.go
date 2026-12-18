package config

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"time"
)

// Config holds all runtime configuration, resolved from environment variables.
type Config struct {
	AppEnv   string
	LogLevel string

	// AllowMockProvider explicitly opts in to registering the deterministic
	// mock provider outside local/test (ALLOW_MOCK_PROVIDER=1). The mock
	// accepts any credential, so it must never be reachable in production
	// by accident.
	AllowMockProvider bool

	HTTPAddr    string
	DatabaseURL string

	AuthIssuer      string
	AuthSecret      string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration

	SecretMasterKeyB64  string
	SecretMasterKeyFile string

	CORSAllowedOrigins []string

	FileStorageDir string

	// FileStorageBackend selects the room attachment byte store:
	// "local" (disk under FileStorageDir, dev/test) or "r2"
	// (Cloudflare R2 private bucket, production). R2 credentials come
	// from R2_ACCESS_KEY_ID / R2_SECRET_ACCESS_KEY env vars only.
	FileStorageBackend string
	R2AccountID        string
	R2AccessKeyID      string
	R2SecretAccessKey  string
	R2Bucket           string
}

// Load reads configuration from the environment (after loading `.env` if
// present without overriding existing environment variables). It fails fast on
// missing production-critical settings to avoid a misconfigured boot.
func Load() (Config, error) {
	loadDotEnv(".env")
	c := Config{
		AppEnv:              getEnv("APP_ENV", "local"),
		LogLevel:            getEnv("LOG_LEVEL", "info"),
		HTTPAddr:            getEnv("HTTP_ADDR", ":8080"),
		DatabaseURL:         getEnv("DATABASE_URL", ""),
		AuthIssuer:          getEnv("AUTH_ISSUER", "muse-creative-lab"),
		AuthSecret:          os.Getenv("AUTH_SECRET"),
		AccessTokenTTL:      parseDurationEnv("AUTH_ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:     parseDurationEnv("AUTH_REFRESH_TOKEN_TTL", 168*time.Hour),
		SecretMasterKeyB64:  os.Getenv("SECRET_MASTER_KEY"),
		SecretMasterKeyFile: os.Getenv("SECRET_MASTER_KEY_FILE"),
	}

	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if c.AuthSecret == "" {
		if c.AppEnv == "local" || c.AppEnv == "test" {
			c.AuthSecret = "local-dev-only-insecure-secret-012345"
		} else {
			return Config{}, fmt.Errorf("AUTH_SECRET is required in non-local environments")
		}
	}
	if len(c.AuthSecret) < 32 {
		return Config{}, fmt.Errorf("AUTH_SECRET must be at least 32 characters")
	}

	c.AllowMockProvider = os.Getenv("ALLOW_MOCK_PROVIDER") == "1"
	c.CORSAllowedOrigins = splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173"))
	c.FileStorageDir = getEnv("FILE_STORAGE_DIR", "data/files")
	c.FileStorageBackend = strings.ToLower(strings.TrimSpace(getEnv("FILE_STORAGE_BACKEND", "local")))
	c.R2AccountID = os.Getenv("R2_ACCOUNT_ID")
	c.R2AccessKeyID = os.Getenv("R2_ACCESS_KEY_ID")
	c.R2SecretAccessKey = os.Getenv("R2_SECRET_ACCESS_KEY")
	c.R2Bucket = getEnv("R2_BUCKET", "muse-lab")

	return c, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func parseDurationEnv(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return d
}

func splitCSV(raw string) []string {
	// minimal, adequate for CORS origin allowlists
	out := make([]string, 0)
	start := 0
	for i := 0; i <= len(raw); i++ {
		if i == len(raw) || raw[i] == ',' {
			if s := trimSpace(raw[start:i]); s != "" {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	return out
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

// Debug returns true when running in a non-production environment.
func (c Config) IsLocal() bool {
	return c.AppEnv == "local" || c.AppEnv == "test"
}

// MasterKey resolves the 32-byte key-encryption key for the secret vault.
// Priority: SECRET_MASTER_KEY_FILE > SECRET_MASTER_KEY (base64) > local dev derive.
func (c Config) MasterKey() ([]byte, error) {
	raw := c.SecretMasterKeyB64
	if c.SecretMasterKeyFile != "" {
		b, err := os.ReadFile(c.SecretMasterKeyFile)
		if err != nil {
			return nil, fmt.Errorf("read SECRET_MASTER_KEY_FILE: %w", err)
		}
		raw = strings.TrimSpace(string(b))
	}
	if raw == "" {
		if c.IsLocal() {
			sum := sha256.Sum256([]byte("muse-local-dev-only-kek"))
			return sum[:], nil
		}
		return nil, fmt.Errorf("SECRET_MASTER_KEY or SECRET_MASTER_KEY_FILE is required in non-local environments")
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if len(raw) == 32 {
		return []byte(raw), nil
	}
	return nil, fmt.Errorf("secret master key must be 32 bytes (raw or base64)")
}

// MockProviderAllowed reports whether the mock provider adapter may be
// registered: only in local/test environments, or when explicitly opted in
// via ALLOW_MOCK_PROVIDER=1. Outside that, provider_key=mock is unknown to
// the account/agent use cases and connect requests are rejected.
func (c Config) MockProviderAllowed() bool {
	return c.AllowMockProvider || c.AppEnv == "local" || c.AppEnv == "test"
}
