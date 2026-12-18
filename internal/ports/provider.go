package ports

import (
	"context"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// Capabilities reports what a provider adapter genuinely supports.
// Unsupported operations must be reported as false — never faked.
type Capabilities struct {
	SupportsStream      bool
	SupportsToolCalls   bool
	SupportsCancel      bool
	SupportsHealthCheck bool
	MaxConcurrencyHint  int
}

// HealthResult is the outcome of a provider health check.
type HealthResult struct {
	Healthy      bool
	ErrorCode    string
	QuotaPercent *int
	QuotaText    *string
	// DisplayIdentity is the provider-reported identity (e.g. email) when the
	// provider exposes it during the check. Nil when unknown; never faked.
	DisplayIdentity *string
	// ProfileName is the provider-reported profile/agent display name when
	// the provider exposes it. Nil when unknown; never faked.
	ProfileName *string
	// Email is the provider-reported account email when known. Nil when
	// unknown; never faked.
	Email *string
	// Detail carries normalized provider-reported account detail beyond the
	// headline quota (e.g. plan label/value/subtext, resets_at epoch seconds,
	// topup balance). Keys are adapter-defined; values must be JSON-safe.
	Detail map[string]any
}

// ConnectInput carries the credential material supplied by the user.
type ConnectInput struct {
	ProviderKey string
	Credential  string // e.g. cookie header; never logged, never returned
}

// ConnectionMetadata is non-secret identity info returned by Connect.
type ConnectionMetadata struct {
	ExternalSubjectHash *string
	DisplayIdentity     *string
}

// ExecuteRequest is a single agent execution against a provider.
type ExecuteRequest struct {
	AgentVersion   *domain.AgentVersion
	SystemPrompt   string
	UserPrompt     string
	TimeoutSeconds int
	// NodeID optionally pins the provider conversation lane for this
	// execution. Empty means the adapter chooses a fresh lane. Room
	// executions pass the bound thread node; adapters that cannot
	// resume by node simply run a fresh session.
	NodeID string
}

// ToolCallRequest is a normalized model tool call from a provider stream.
type ToolCallRequest struct {
	ID        string
	Name      string
	ServerKey string // MCP server name when the provider scopes the call
	Arguments map[string]any
}

// ExecutionEvent is a normalized provider stream event.
type ExecutionEvent struct {
	Kind  string // meta | token | tool_call_req | tool_result | status | done | error
	Text  string
	Code  string
	Usage map[string]any
	// RetryAfterSeconds is the provider-advised delay before a retry of a
	// transient error event, when the provider supplied one (S403).
	RetryAfterSeconds *int
	// ToolCall carries the model-requested tool call on tool_call_req events.
	ToolCall *ToolCallRequest
}

// ExecutionStream yields normalized events until completion.
type ExecutionStream interface {
	Next(ctx context.Context) (ExecutionEvent, error)
}

// ProviderAdapter isolates all provider-specific behavior behind one
// interface. Orchestration must never depend on a concrete provider.
type ProviderAdapter interface {
	ProviderKey() string
	Capabilities(ctx context.Context) (Capabilities, error)
	Connect(ctx context.Context, input ConnectInput) (ConnectionMetadata, error)
	HealthCheck(ctx context.Context, account *domain.MuseAccount) (HealthResult, error)
	Execute(ctx context.Context, req ExecuteRequest) (ExecutionStream, error)
	Cancel(ctx context.Context, executionID string) error
	Disconnect(ctx context.Context, account *domain.MuseAccount) error
}

// LightHealthChecker is implemented by adapters that can validate a
// session cheaply (auth-check only, no quota/profile fetch) for the
// frequent periodic sweep (M8-B). Adapters without it get the full
// HealthCheck at the light cadence.
type LightHealthChecker interface {
	HealthCheckLight(ctx context.Context, account *domain.MuseAccount) (HealthResult, error)
}

type providerCredKey struct{}

// WithProviderCredential attaches a decrypted credential to ctx for a single
// provider call (e.g. HealthCheck). Never log or persist this context value.
func WithProviderCredential(ctx context.Context, cred string) context.Context {
	return context.WithValue(ctx, providerCredKey{}, cred)
}

// ProviderCredential extracts the transient credential from ctx, if present.
func ProviderCredential(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(providerCredKey{}).(string)
	return v, ok && v != ""
}

// Vault encrypts/decrypts secret material. Ciphertext and wrapped key are
// stored by the caller (ports.Store) — the vault holds no state.
type Vault interface {
	Fingerprint() string
	Encrypt(plaintext []byte) (ciphertext, wrappedKey []byte, err error)
	Decrypt(ciphertext, wrappedKey []byte) ([]byte, error)
}
