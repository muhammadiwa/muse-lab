package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestEgressPolicySanitizationDropsSecrets(t *testing.T) {
	ref := uuid.New()
	p := EgressPolicyFromMap(map[string]any{
		"mode":          "proxy",
		"scheme":        "socks5",
		"host":          "proxy.example.com",
		"port":          float64(1080),
		"secret_ref_id": ref.String(),
		"fail_closed":   false, // must be forced back on: invariant, not a knob
		"password":      "super-secret",
		"username":      "proxy-user",
		"proxy_url":     "socks5://proxy-user:super-secret@proxy.example.com:1080",
		"api_key":       "nope",
	})
	if !p.IsProxy() || !p.FailClosed {
		t.Fatalf("policy = %+v, want proxy + fail_closed", p)
	}
	out := p.ToMap()
	for _, k := range []string{"password", "username", "proxy_url", "api_key"} {
		if _, leaked := out[k]; leaked {
			t.Fatalf("sanitized policy leaks key %q: %v", k, out)
		}
	}
	if out["secret_ref_id"] != ref.String() || out["fail_closed"] != true {
		t.Fatalf("policy map = %v", out)
	}
	if strings.Contains(strings.ToLower(strings.TrimSpace(p.Host)), "secret") {
		t.Fatal("host polluted")
	}
}

func TestEgressPolicyDirectDropsProxyFields(t *testing.T) {
	p := EgressPolicyFromMap(map[string]any{
		"mode": "direct", "scheme": "http", "host": "proxy.example.com",
		"port": float64(8080), "secret_ref_id": uuid.NewString(),
	})
	if p.IsProxy() || p.Host != "" || p.SecretRefID != nil || !p.FailClosed {
		t.Fatalf("direct policy = %+v", p)
	}
	if got := EgressPolicyFromMap(nil); got.Mode != EgressModeDirect {
		t.Fatalf("empty policy = %+v, want direct", got)
	}
	if got := EgressPolicyFromMap(map[string]any{"mode": "banana"}); got.Mode != EgressModeDirect {
		t.Fatalf("unknown mode = %+v, want direct", got)
	}
}

func TestEgressPolicyValidation(t *testing.T) {
	valid := []EgressPolicy{
		{Mode: "direct"},
		{Mode: "proxy", Scheme: "http", Host: "127.0.0.1", Port: 18080},
		{Mode: "proxy", Scheme: "socks5", Host: "proxy-1.example.co.id", Port: 1080},
		{Mode: "proxy", Scheme: "http", Host: "::1", Port: 8080},
	}
	for _, p := range valid {
		if err := p.Normalized().Validate(); err != nil {
			t.Errorf("valid %+v rejected: %v", p, err)
		}
	}
	invalid := []EgressPolicy{
		{Mode: "proxy", Scheme: "https", Host: "proxy.example.com", Port: 443},
		{Mode: "proxy", Scheme: "http", Host: "http://proxy.example.com", Port: 8080},
		{Mode: "proxy", Scheme: "http", Host: "user:pass@proxy.example.com", Port: 8080},
		{Mode: "proxy", Scheme: "http", Host: "proxy.example.com:8080", Port: 8080},
		{Mode: "proxy", Scheme: "http", Host: "proxy.example.com/path", Port: 8080},
		{Mode: "proxy", Scheme: "http", Host: "", Port: 8080},
		{Mode: "proxy", Scheme: "http", Host: "proxy.example.com", Port: 0},
		{Mode: "proxy", Scheme: "http", Host: "proxy.example.com", Port: 70000},
		{Mode: "banana", Scheme: "http", Host: "proxy.example.com", Port: 8080},
	}
	for _, p := range invalid {
		// Mode is validated before normalization collapses unknowns.
		if err := p.Validate(); err == nil {
			t.Errorf("invalid %+v accepted", p)
		}
	}
}
