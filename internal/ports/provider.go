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
}

// ConnectInput carries the credential material supplied by the user.
type ConnectInput struct {
	ProviderKey string
	Label       string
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
}

// ExecutionEvent is a normalized provider stream event.
type ExecutionEvent struct {
	Kind  string // meta | token | tool_call_req | tool_result | status | done | error
	Text  string
	Code  string
	Usage map[string]any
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

// Vault encrypts/decrypts secret material. Ciphertext and wrapped key are
// stored by the caller (ports.Store) — the vault holds no state.
type Vault interface {
	Fingerprint() string
	Encrypt(plaintext []byte) (ciphertext, wrappedKey []byte, err error)
	Decrypt(ciphertext, wrappedKey []byte) ([]byte, error)
}
