package config

import (
	"fmt"
	"os"
	"time"
)

// Config holds all runtime configuration, resolved from environment variables.
type Config struct {
	AppEnv   string
	LogLevel string

	HTTPAddr    string
	DatabaseURL string

	AuthIssuer      string
	AuthSecret      string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration

	CORSAllowedOrigins []string
}

// Load reads configuration from the environment. It fails fast on missing
// production-critical settings to avoid a misconfigured boot.
func Load() (Config, error) {
	c := Config{
		AppEnv:          getEnv("APP_ENV", "local"),
		LogLevel:        getEnv("LOG_LEVEL", "info"),
		HTTPAddr:        getEnv("HTTP_ADDR", ":8080"),
		DatabaseURL:     getEnv("DATABASE_URL", ""),
		AuthIssuer:      getEnv("AUTH_ISSUER", "muse-creative-lab"),
		AuthSecret:      os.Getenv("AUTH_SECRET"),
		AccessTokenTTL:  parseDurationEnv("AUTH_ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL: parseDurationEnv("AUTH_REFRESH_TOKEN_TTL", 168*time.Hour),
	}

	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if c.AuthSecret == "" {
		if c.AppEnv == "local" || c.AppEnv == "test" {
			c.AuthSecret = "local-dev-only-insecure-secret"
		} else {
			return Config{}, fmt.Errorf("AUTH_SECRET is required in non-local environments")
		}
	}
	if len(c.AuthSecret) < 32 {
		return Config{}, fmt.Errorf("AUTH_SECRET must be at least 32 characters")
	}

	c.CORSAllowedOrigins = splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173"))

	return c, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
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
