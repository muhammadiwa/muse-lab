package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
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
	// by accident — Load refuses APP_ENV=production with the opt-in set.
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

	// TrustProxy (TRUST_PROXY=1) makes the API honour X-Forwarded-For /
	// X-Forwarded-Proto from a reverse proxy in front of it (production
	// compose puts Caddy there). Off by default: without a trusted proxy
	// those headers are client-spoofable, so rate limiting and cookie
	// Secure detection must not trust them.
	TrustProxy bool
	// CookieSecure is "", "true" or "false" (COOKIE_SECURE). Empty means
	// auto: Secure whenever the request arrived over HTTPS (directly or
	// via a trusted proxy) or APP_ENV=production.
	CookieSecure string

	// Rate limits for public endpoints (per minute). Zero keeps the
	// built-in defaults; see internal/transport/http.
	RateLimitAuthPerMinute    int // login/register/refresh, per IP and per account
	RateLimitWebhookPerMinute int // workflow + GitHub webhook, per IP and per workflow

	// Scheduled backup (BACKUP_SCHEDULE_HOURS > 0): the API writes an
	// encrypted workspace backup to BackupDir on that interval, encrypted
	// with BackupPassword (never stored in the DB). All three must be set
	// together or Load fails fast.
	BackupScheduleHours int
	BackupDir           string
	BackupPassword      string
	BackupKeep          int // files to retain per workspace (default 14)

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

// devAuthSecret is the local/test-only fallback. It is public knowledge
// (it lives in this file), so any non-local boot that would use it — or
// any other known placeholder — is refused.
const devAuthSecret = "local-dev-only-insecure-secret-012345"

// knownPlaceholderSecrets are values that have shipped in examples,
// compose files or CI. They are fine in local/test and fatal elsewhere.
var knownPlaceholderSecrets = map[string]bool{
	devAuthSecret: true,
	"local-dev-only-change-me-0123456789abcdef":    true,
	"change-me-in-production-0123456789abcdef":     true,
	"ci-only-dummy-auth-secret-0123456789":         true,
	"0123456789abcdef0123456789abcdef0123456":      true,
	"01234567890123456789012345678901":             true,
	"replace-with-a-long-random-secret-0123456789": true,
}

// devMasterKey is the local/test-only vault KEK derivation.
func devMasterKey() []byte {
	sum := sha256.Sum256([]byte("muse-local-dev-only-kek"))
	return sum[:]
}

var validAppEnvs = map[string]bool{
	"local": true, "test": true, "staging": true, "production": true,
}

// Load reads configuration from the environment (after loading `.env` if
// present without overriding existing environment variables).
//
// Fail-fast rules (M7): APP_ENV must be set explicitly — there is no
// silent "local" default, because that default used to turn a production
// deploy that forgot APP_ENV into a dev-secret, mock-provider instance.
// Outside local/test, AUTH_SECRET and the vault master key are required,
// must not be known placeholders/dev defaults, and the mock provider
// opt-in is refused in production. Local/test stay convenient: explicit
// APP_ENV=local in .env keeps the dev fallbacks.
func Load() (Config, error) {
	loadDotEnv(".env")
	appEnv, appEnvSet := os.LookupEnv("APP_ENV")
	appEnv = strings.ToLower(strings.TrimSpace(appEnv))
	if !appEnvSet || appEnv == "" {
		return Config{}, fmt.Errorf("APP_ENV is required and must be set explicitly (local|test|staging|production); use APP_ENV=local for development")
	}
	if !validAppEnvs[appEnv] {
		return Config{}, fmt.Errorf("APP_ENV %q is not valid (local|test|staging|production)", appEnv)
	}
	c := Config{
		AppEnv:              appEnv,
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
		if c.IsLocal() {
			c.AuthSecret = devAuthSecret
		} else {
			return Config{}, fmt.Errorf("AUTH_SECRET is required in non-local environments")
		}
	}
	if len(c.AuthSecret) < 32 {
		return Config{}, fmt.Errorf("AUTH_SECRET must be at least 32 characters")
	}
	if !c.IsLocal() && isPlaceholderSecret(c.AuthSecret) {
		return Config{}, fmt.Errorf("AUTH_SECRET is a known dev/example placeholder; generate a unique random secret for %s", c.AppEnv)
	}

	// Vault master key: required and non-dev outside local/test, and
	// validated now so a malformed key fails the boot, not first use.
	masterKey, err := c.MasterKey()
	if err != nil {
		return Config{}, err
	}
	if !c.IsLocal() && bytes.Equal(masterKey, devMasterKey()) {
		return Config{}, fmt.Errorf("secret master key is the local dev key; generate a unique 32-byte key for %s", c.AppEnv)
	}

	c.AllowMockProvider = os.Getenv("ALLOW_MOCK_PROVIDER") == "1"
	if c.AppEnv == "production" && c.AllowMockProvider {
		return Config{}, fmt.Errorf("ALLOW_MOCK_PROVIDER=1 is refused in production (the mock provider accepts any credential)")
	}
	c.CORSAllowedOrigins = splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173"))
	for _, origin := range c.CORSAllowedOrigins {
		if origin == "*" && !c.IsLocal() {
			return Config{}, fmt.Errorf("CORS_ALLOWED_ORIGINS must list explicit origins in %s, not *", c.AppEnv)
		}
	}
	c.TrustProxy = os.Getenv("TRUST_PROXY") == "1"
	c.CookieSecure = strings.ToLower(strings.TrimSpace(os.Getenv("COOKIE_SECURE")))
	if c.CookieSecure != "" && c.CookieSecure != "true" && c.CookieSecure != "false" {
		return Config{}, fmt.Errorf("COOKIE_SECURE must be true, false, or unset (auto)")
	}
	if c.AppEnv == "production" && c.CookieSecure == "false" {
		return Config{}, fmt.Errorf("COOKIE_SECURE=false is refused in production")
	}
	c.RateLimitAuthPerMinute = parseIntEnv("RATE_LIMIT_AUTH_PER_MINUTE", 0)
	c.RateLimitWebhookPerMinute = parseIntEnv("RATE_LIMIT_WEBHOOK_PER_MINUTE", 0)
	if c.RateLimitAuthPerMinute < 0 || c.RateLimitWebhookPerMinute < 0 {
		return Config{}, fmt.Errorf("rate limit values must not be negative")
	}

	c.BackupScheduleHours = parseIntEnv("BACKUP_SCHEDULE_HOURS", 0)
	c.BackupDir = strings.TrimSpace(os.Getenv("BACKUP_DIR"))
	c.BackupPassword = os.Getenv("BACKUP_PASSWORD")
	c.BackupKeep = parseIntEnv("BACKUP_KEEP", 14)
	if c.BackupScheduleHours < 0 || c.BackupKeep < 1 {
		return Config{}, fmt.Errorf("BACKUP_SCHEDULE_HOURS must be >= 0 and BACKUP_KEEP >= 1")
	}
	if c.BackupScheduleHours > 0 {
		if c.BackupDir == "" {
			return Config{}, fmt.Errorf("BACKUP_DIR is required when BACKUP_SCHEDULE_HOURS > 0")
		}
		if len(c.BackupPassword) < 8 {
			return Config{}, fmt.Errorf("BACKUP_PASSWORD (min 8 characters) is required when BACKUP_SCHEDULE_HOURS > 0")
		}
	}

	c.FileStorageDir = getEnv("FILE_STORAGE_DIR", "data/files")
	c.FileStorageBackend = strings.ToLower(strings.TrimSpace(getEnv("FILE_STORAGE_BACKEND", "local")))
	c.R2AccountID = os.Getenv("R2_ACCOUNT_ID")
	c.R2AccessKeyID = os.Getenv("R2_ACCESS_KEY_ID")
	c.R2SecretAccessKey = os.Getenv("R2_SECRET_ACCESS_KEY")
	c.R2Bucket = getEnv("R2_BUCKET", "muse-lab")

	return c, nil
}

func isPlaceholderSecret(secret string) bool {
	if knownPlaceholderSecrets[secret] {
		return true
	}
	lower := strings.ToLower(secret)
	for _, marker := range []string{"change-me", "change_me", "dev-only", "example-secret", "placeholder"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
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

func parseIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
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

// IsLocal returns true for the local/test environments where dev
// fallbacks (dev secret, dev master key, mock provider) are allowed.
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
			return devMasterKey(), nil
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
// via ALLOW_MOCK_PROVIDER=1 (Load refuses that opt-in in production).
// Outside that, provider_key=mock is unknown to the account/agent use
// cases and connect requests are rejected.
func (c Config) MockProviderAllowed() bool {
	return c.AllowMockProvider || c.AppEnv == "local" || c.AppEnv == "test"
}
