package config

import (
	"os"
	"strings"
	"testing"
)

// Production deploy invariants (M7): the prod compose must not lock
// local mode, hardcode dev secrets, or publish API/Postgres ports; only
// Caddy is public. Docker is not available in CI here, so this checks
// configuration consistency, not a running stack.
func TestProductionComposeInvariants(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/docker/compose.prod.yaml")
	if err != nil {
		t.Fatalf("read compose.prod.yaml: %v", err)
	}
	compose := string(raw)
	for _, want := range []string{
		"APP_ENV: production",
		"TRUST_PROXY: \"1\"",
		"COOKIE_SECURE: \"true\"",
		"caddy:",
		"\"80:80\"",
		"\"443:443\"",
		"muse_master_key",
		"healthcheck:",
		"restart: unless-stopped",
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose.prod.yaml missing %q", want)
		}
	}
	for _, banned := range []string{
		"APP_ENV: local",
		"muse_dev_only",
		"local-dev-only",
		"\"8080:8080\"",
		"\"5432:5432\"",
		"\"5173:80\"",
	} {
		if strings.Contains(compose, banned) {
			t.Fatalf("compose.prod.yaml must not contain %q", banned)
		}
	}
	// Required secrets fail fast in compose interpolation too.
	for _, want := range []string{"POSTGRES_PASSWORD:?", "AUTH_SECRET:?", "MUSE_DOMAIN:?"} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose.prod.yaml missing required-var guard %q", want)
		}
	}

	caddy, err := os.ReadFile("../../deploy/docker/Caddyfile")
	if err != nil {
		t.Fatalf("read Caddyfile: %v", err)
	}
	for _, want := range []string{"Strict-Transport-Security", "reverse_proxy web:80"} {
		if !strings.Contains(string(caddy), want) {
			t.Fatalf("Caddyfile missing %q", want)
		}
	}

	nginx, err := os.ReadFile("../../deploy/docker/nginx.web.conf")
	if err != nil {
		t.Fatalf("read nginx.web.conf: %v", err)
	}
	for _, want := range []string{"Content-Security-Policy", "X-Content-Type-Options", "$http_x_forwarded_proto"} {
		if !strings.Contains(string(nginx), want) {
			t.Fatalf("nginx.web.conf missing %q", want)
		}
	}

	if _, err := os.Stat("../../docs/DEPLOY_PRODUCTION.md"); err != nil {
		t.Fatalf("docs/DEPLOY_PRODUCTION.md missing: %v", err)
	}
}
