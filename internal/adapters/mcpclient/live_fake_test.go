package mcpclient

import (
	"context"
	"os"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Temporary live check against the repo's fake MCP server (e2e fixture).
func TestLiveFakeMCPServer(t *testing.T) {
	endpoint := os.Getenv("FAKE_MCP_URL")
	if endpoint == "" {
		t.Skip("FAKE_MCP_URL not set")
	}
	c := New()
	target := ports.MCPTarget{Endpoint: endpoint, Transport: "streamable_http", TimeoutMs: 5000, AllowPrivate: true}
	ctx := context.Background()

	pr, err := c.Probe(ctx, target)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Logf("probe ok: server=%s protocol=%s latencyMs=%d", pr.ServerName, pr.ProtocolVersion, pr.LatencyMs)

	tools, err := c.ListTools(ctx, target)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range tools {
		t.Logf("tool: %s", tool.Name)
	}
	if len(tools) != 2 {
		t.Fatalf("want 2 tools, got %d", len(tools))
	}

	out, err := c.CallTool(ctx, target, "echo_text", map[string]any{"text": "halo juragan"})
	if err != nil {
		t.Fatalf("call echo_text: %v", err)
	}
	t.Logf("call echo_text result: %v", out)

	// Egress guard: same target without AllowPrivate must be refused.
	blocked := target
	blocked.AllowPrivate = false
	if _, err := c.Probe(ctx, blocked); err == nil {
		t.Fatal("expected egress block for loopback without AllowPrivate")
	} else {
		t.Logf("egress blocked as expected: %v", err)
	}
}
