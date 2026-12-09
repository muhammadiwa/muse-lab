package ports

import "context"

// ToolExecutionRequest is one policy-approved tool execution handed to a
// registered handler by the MCP gateway (S502). Arguments are the raw
// model-supplied arguments; handlers must treat them as untrusted.
type ToolExecutionRequest struct {
	ToolName  string
	ServerKey string
	Arguments map[string]any
}

// ToolHandler executes one catalog tool in-process. Handlers are
// registered by the host binary; the gateway never calls a handler whose
// tool is unknown, disabled, unbound, or unapproved.
type ToolHandler interface {
	ExecuteTool(ctx context.Context, req ToolExecutionRequest) (map[string]any, error)
}
