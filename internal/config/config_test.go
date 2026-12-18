package config

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// The mock provider accepts any credential, so it may only be registered
// in local/test or with an explicit ALLOW_MOCK_PROVIDER=1 opt-in.
func TestMockProviderAllowedGate(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"local", Config{AppEnv: "local"}, true},
		{"test", Config{AppEnv: "test"}, true},
		{"production", Config{AppEnv: "production"}, false},
		{"staging", Config{AppEnv: "staging"}, false},
		{"empty env", Config{}, false},
		{"staging opt-in", Config{AppEnv: "staging", AllowMockProvider: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.MockProviderAllowed(); got != tc.want {
				t.Fatalf("MockProviderAllowed() = %v, want %v", got, tc.want)
			}
		})
	}
}

const strongTestSecret = "x9f2kq7wz4m8v1n6p3r5t0y2u7i4o9a6s3d8f1g5"
const strongTestMasterKeyB64 = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=" // bytes 0..31, test only

func setBaseEnv(t *testing.T, appEnv string) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("APP_ENV", appEnv)
	t.Setenv("AUTH_SECRET", strongTestSecret)
	t.Setenv("SECRET_MASTER_KEY", strongTestMasterKeyB64)
	t.Setenv("SECRET_MASTER_KEY_FILE", "")
	t.Setenv("ALLOW_MOCK_PROVIDER", "")
	t.Setenv("COOKIE_SECURE", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://lab.example.com")
	t.Setenv("BACKUP_SCHEDULE_HOURS", "")
}

func TestLoadReadsAllowMockProvider(t *testing.T) {
	setBaseEnv(t, "staging")
	t.Setenv("ALLOW_MOCK_PROVIDER", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AllowMockProvider || !cfg.MockProviderAllowed() {
		t.Fatalf("ALLOW_MOCK_PROVIDER=1 not honoured in staging: %+v", cfg)
	}
	t.Setenv("ALLOW_MOCK_PROVIDER", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MockProviderAllowed() {
		t.Fatalf("staging without opt-in must not allow mock: %+v", cfg)
	}
}

// M7 fail-fast: no silent local default, no dev/placeholder secrets or
// master key outside local/test, no mock provider in production.
func TestLoadFailFast(t *testing.T) {
	t.Run("APP_ENV unset is refused", func(t *testing.T) {
		setBaseEnv(t, "local")
		old, had := os.LookupEnv("APP_ENV")
		if err := os.Unsetenv("APP_ENV"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if had {
				_ = os.Setenv("APP_ENV", old)
			}
		})
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_ENV is required") {
			t.Fatalf("Load without APP_ENV err = %v, want APP_ENV required", err)
		}
	})
	t.Run("APP_ENV invalid is refused", func(t *testing.T) {
		setBaseEnv(t, "prod")
		if _, err := Load(); err == nil {
			t.Fatal("Load with APP_ENV=prod succeeded, want error")
		}
	})
	t.Run("local stays convenient without secrets", func(t *testing.T) {
		setBaseEnv(t, "local")
		t.Setenv("AUTH_SECRET", "")
		t.Setenv("SECRET_MASTER_KEY", "")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("local Load: %v", err)
		}
		if cfg.AuthSecret != devAuthSecret {
			t.Fatal("local dev secret fallback missing")
		}
		key, err := cfg.MasterKey()
		if err != nil || len(key) != 32 {
			t.Fatalf("local dev master key: %v len=%d", err, len(key))
		}
	})
	t.Run("production without AUTH_SECRET is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("AUTH_SECRET", "")
		if _, err := Load(); err == nil {
			t.Fatal("production without AUTH_SECRET succeeded")
		}
	})
	t.Run("production with dev AUTH_SECRET is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("AUTH_SECRET", devAuthSecret)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "placeholder") {
			t.Fatalf("production dev secret err = %v", err)
		}
	})
	t.Run("production with compose placeholder is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("AUTH_SECRET", "local-dev-only-change-me-0123456789abcdef")
		if _, err := Load(); err == nil {
			t.Fatal("production compose placeholder succeeded")
		}
	})
	t.Run("production without master key is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("SECRET_MASTER_KEY", "")
		if _, err := Load(); err == nil {
			t.Fatal("production without master key succeeded")
		}
	})
	t.Run("production with dev master key is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("SECRET_MASTER_KEY", base64.StdEncoding.EncodeToString(devMasterKey()))
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "dev key") {
			t.Fatalf("production dev master key err = %v", err)
		}
	})
	t.Run("production with malformed master key is refused at boot", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("SECRET_MASTER_KEY", "too-short")
		if _, err := Load(); err == nil {
			t.Fatal("production malformed master key succeeded")
		}
	})
	t.Run("production mock opt-in is refused", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("ALLOW_MOCK_PROVIDER", "1")
		if _, err := Load(); err == nil {
			t.Fatal("production ALLOW_MOCK_PROVIDER=1 succeeded")
		}
	})
	t.Run("production strong config loads", func(t *testing.T) {
		setBaseEnv(t, "production")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("production Load: %v", err)
		}
		if cfg.MockProviderAllowed() {
			t.Fatal("mock allowed in production")
		}
	})
	t.Run("scheduled backup requires dir and password", func(t *testing.T) {
		setBaseEnv(t, "production")
		t.Setenv("BACKUP_SCHEDULE_HOURS", "24")
		t.Setenv("BACKUP_DIR", "")
		t.Setenv("BACKUP_PASSWORD", "")
		if _, err := Load(); err == nil {
			t.Fatal("scheduled backup without dir/password succeeded")
		}
		t.Setenv("BACKUP_DIR", "/var/backups/muse-lab")
		t.Setenv("BACKUP_PASSWORD", "backup-password-uji")
		if _, err := Load(); err != nil {
			t.Fatalf("scheduled backup complete config: %v", err)
		}
	})
}
