package ports

import (
	"context"
	"errors"
)

// ErrMCPTimeout marks an MCP request that exceeded its deadline, so
// callers can record timed_out instead of a generic tool failure.
var ErrMCPTimeout = errors.New("mcp_timeout")

// MCPTarget describes one MCP server endpoint for client calls. Headers
// carry auth material resolved by the application layer; the client never
// sees vault metadata, only the values needed for these requests.
type MCPTarget struct {
	Endpoint     string
	Transport    string
	TimeoutMs    int
	Headers      map[string]string
	AllowPrivate bool
}

// DiscoveredTool is one entry from an MCP server tools/list response.
type DiscoveredTool struct {
	Name         string
	Description  string
	InputSchema  map[string]any
	OutputSchema map[string]any
}

// ProbeResult reports one successful initialize handshake.
type ProbeResult struct {
	ServerName       string
	ProtocolVersion  string
	LatencyMs        int64
}

// MCPClient talks JSON-RPC to external MCP servers. Implementations must
// honor the egress policy in MCPTarget: private targets are refused unless
// AllowPrivate is set.
type MCPClient interface {
	Probe(ctx context.Context, target MCPTarget) (ProbeResult, error)
	ListTools(ctx context.Context, target MCPTarget) ([]DiscoveredTool, error)
	CallTool(ctx context.Context, target MCPTarget, toolName string, arguments map[string]any) (map[string]any, error)
}
