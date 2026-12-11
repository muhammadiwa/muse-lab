package application

import (
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestBlockedEgressTargetLiterals(t *testing.T) {
	blocked := []string{
		"http://localhost/admin",
		"http://127.0.0.1:8080/x",
		"http://10.0.0.5/x",
		"http://192.168.1.1/x",
		"http://172.16.0.1/x",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/x",
		"http://metadata.google.internal/computeMetadata/v1",
		"http://intranet/x",
		"not a url",
		"/relative/path",
	}
	for _, raw := range blocked {
		if !isBlockedTarget(raw, false) {
			t.Errorf("isBlockedTarget(%q) = false, want blocked", raw)
		}
	}
	allowed := []string{"http://8.8.8.8/x", "https://1.1.1.1/dns"}
	for _, raw := range allowed {
		if isBlockedTarget(raw, false) {
			t.Errorf("isBlockedTarget(%q) = true, want allowed", raw)
		}
	}
	if !isBlockedTarget("http://127.0.0.1/x", false) {
		t.Errorf("loopback without allow_private must block")
	}
	if isBlockedTarget("http://127.0.0.1/x", true) {
		t.Errorf("loopback with allow_private must pass")
	}
	if isBlockedTarget("http://localhost/x", true) {
		t.Errorf("localhost with allow_private must pass")
	}
}

func TestExtractURLsKeys(t *testing.T) {
	args := map[string]any{
		"url":          "http://8.8.8.8/a",
		"Target_URL":   "http://10.0.0.1/b",
		"callback_url": "http://127.0.0.1/c",
		"text":         "http://localhost/not-a-url-arg",
		"count":        3,
	}
	got := extractURLs(args)
	if len(got) != 3 {
		t.Fatalf("extractURLs = %v, want 3 urls", got)
	}
	if !blockedEgressTarget(args, false) {
		t.Fatalf("args with private target must block")
	}
	public := map[string]any{"url": "http://8.8.8.8/a"}
	if blockedEgressTarget(public, false) {
		t.Fatalf("public literal must not block")
	}
}

func TestRedactMapSecrets(t *testing.T) {
	in := map[string]any{
		"text":        "hello",
		"api_key":     "supersecret",
		"nested":      map[string]any{"Authorization": "Bearer x", "keep": "v"},
		"list":        []any{map[string]any{"password": "p"}, "plain"},
		"token_count": 42,
	}
	out := redactMap(in)
	if out["text"] != "hello" {
		t.Errorf("text = %v, want hello", out["text"])
	}
	if out["api_key"] != "[redacted]" {
		t.Errorf("api_key = %v, want redacted", out["api_key"])
	}
	nested, _ := out["nested"].(map[string]any)
	if nested["Authorization"] != "[redacted]" || nested["keep"] != "v" {
		t.Errorf("nested = %v, want Authorization redacted, keep intact", nested)
	}
	list, _ := out["list"].([]any)
	first, _ := list[0].(map[string]any)
	if first["password"] != "[redacted]" {
		t.Errorf("list password = %v, want redacted", first["password"])
	}
	if out["token_count"] != "[redacted]" {
		t.Errorf("token_count = %v, want redacted (marker match)", out["token_count"])
	}
	if in["api_key"] != "supersecret" {
		t.Errorf("input mutated: api_key = %v", in["api_key"])
	}
}

func TestCapToolOutput(t *testing.T) {
	small := map[string]any{"a": "b"}
	if got := capToolOutput(small, 1024); got["a"] != "b" {
		t.Fatalf("small output altered: %v", got)
	}
	big := map[string]any{"blob": strings.Repeat("x", 5000)}
	got := capToolOutput(big, 1024)
	if got["_truncated"] != true {
		t.Fatalf("big output = %v, want _truncated", got)
	}
	preview, _ := got["preview"].(string)
	if len([]rune(preview)) > 4096 {
		t.Fatalf("preview = %d runes, want <= 4096", len([]rune(preview)))
	}
}

func TestApprovalModeRequiresApproval(t *testing.T) {
	cases := []struct {
		mode domain.ApprovalMode
		risk domain.RiskLevel
		want bool
	}{
		{domain.ApprovalModeAlways, domain.RiskLow, true},
		{domain.ApprovalModeAlways, domain.RiskCritical, true},
		{domain.ApprovalModeNever, domain.RiskCritical, false},
		{domain.ApprovalModeAuto, domain.RiskHigh, true},
		{domain.ApprovalModeAuto, domain.RiskCritical, true},
		{domain.ApprovalModeAuto, domain.RiskMedium, false},
		{domain.ApprovalModeAuto, domain.RiskLow, false},
	}
	for _, c := range cases {
		if got := c.mode.RequiresApproval(c.risk); got != c.want {
			t.Errorf("%s/%s RequiresApproval = %v, want %v", c.mode, c.risk, got, c.want)
		}
	}
}

func TestExtractURLsNested(t *testing.T) {
	args := map[string]any{
		"outer": map[string]any{
			"list": []any{
				map[string]any{"target_url": "https://8.8.8.8/a"},
				"plain string ignored",
			},
			"deep": map[string]any{"endpoint": "https://1.1.1.1/b"},
		},
		"url": "https://9.9.9.9/c",
	}
	got := extractURLs(args)
	if len(got) != 3 {
		t.Fatalf("extractURLs nested = %v, want 3 urls", got)
	}
	// All three are public IP literals, so none may block.
	if blockedEgressTarget(args, false) {
		t.Fatalf("public nested urls must not block, got %v", got)
	}
}

func TestEgressAllowedHosts(t *testing.T) {
	srv := &domain.MCPServer{EgressPolicy: map[string]any{
		"allowed_hosts": []any{"8.8.8.8", ".example.com"},
	}}
	cases := []struct {
		name    string
		args    map[string]any
		blocked bool
	}{
		{"allowed ip literal", map[string]any{"url": "https://8.8.8.8/x"}, false},
		{"unlisted public ip", map[string]any{"url": "https://1.1.1.1/x"}, true},
		{"nested unlisted", map[string]any{"a": map[string]any{"url": "https://1.1.1.1/x"}}, true},
		{"no url args", map[string]any{"text": "halo"}, false},
	}
	for _, tc := range cases {
		if got := egressBlockedForServer(srv, false, tc.args); got != tc.blocked {
			t.Errorf("%s: blocked=%v, want %v", tc.name, got, tc.blocked)
		}
	}
	// Without allowed_hosts, nested private targets still block.
	plain := &domain.MCPServer{EgressPolicy: map[string]any{}}
	if !egressBlockedForServer(plain, false, map[string]any{"a": []any{map[string]any{"url": "http://10.0.0.1/x"}}}) {
		t.Fatal("nested private target must block without allowlist")
	}
	if egressBlockedForServer(plain, true, map[string]any{"a": []any{map[string]any{"url": "http://10.0.0.1/x"}}}) {
		t.Fatal("allow_private must permit nested private target")
	}
}

func TestPolicyRiskDefault(t *testing.T) {
	if got := policyRisk(map[string]any{}, "approval_risk"); got != domain.RiskMedium {
		t.Errorf("unset risk = %s, want medium", got)
	}
	if got := policyRisk(map[string]any{"approval_risk": "Critical"}, "approval_risk"); got != domain.RiskCritical {
		t.Errorf("critical risk = %s, want critical", got)
	}
	if got := policyRisk(map[string]any{"approval_risk": "bogus"}, "approval_risk"); got != domain.RiskMedium {
		t.Errorf("bogus risk = %s, want medium fallback", got)
	}
}
