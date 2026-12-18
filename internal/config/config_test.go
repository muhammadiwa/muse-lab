package config

import "testing"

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
		{"production opt-in", Config{AppEnv: "production", AllowMockProvider: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.MockProviderAllowed(); got != tc.want {
				t.Fatalf("MockProviderAllowed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLoadReadsAllowMockProvider(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("APP_ENV", "production")
	t.Setenv("AUTH_SECRET", "01234567890123456789012345678901")
	t.Setenv("ALLOW_MOCK_PROVIDER", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AllowMockProvider || !cfg.MockProviderAllowed() {
		t.Fatalf("ALLOW_MOCK_PROVIDER=1 not honoured: %+v", cfg)
	}
	t.Setenv("ALLOW_MOCK_PROVIDER", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MockProviderAllowed() {
		t.Fatalf("production without opt-in must not allow mock: %+v", cfg)
	}
}
