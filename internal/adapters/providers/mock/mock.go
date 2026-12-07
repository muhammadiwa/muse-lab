// Package mock provides a deterministic ProviderAdapter used for tests and
// for M0–M4 development before any real provider integration exists.
package mock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const ProviderKey = "mock"

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) ProviderKey() string { return ProviderKey }

func (a *Adapter) Capabilities(context.Context) (ports.Capabilities, error) {
	return ports.Capabilities{
		SupportsStream:      true,
		SupportsToolCalls:   false,
		SupportsCancel:      true,
		SupportsHealthCheck: true,
		MaxConcurrencyHint:  4,
	}, nil
}

func (a *Adapter) Connect(_ context.Context, in ports.ConnectInput) (ports.ConnectionMetadata, error) {
	if in.Credential == "" {
		return ports.ConnectionMetadata{}, domain.ErrInvalidInput
	}
	sum := sha256.Sum256([]byte(in.Credential))
	hash := hex.EncodeToString(sum[:])
	display := "mock-" + in.Label
	return ports.ConnectionMetadata{ExternalSubjectHash: &hash, DisplayIdentity: &display}, nil
}

func (a *Adapter) HealthCheck(_ context.Context, acc *domain.MuseAccount) (ports.HealthResult, error) {
	if acc == nil {
		return ports.HealthResult{}, errors.New("mock: nil account")
	}
	pct := 42
	txt := "42% used"
	return ports.HealthResult{Healthy: true, QuotaPercent: &pct, QuotaText: &txt}, nil
}

// Execute streams a canned deterministic reply, token by token.
func (a *Adapter) Execute(_ context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	if req.UserPrompt == "" {
		return nil, domain.ErrInvalidInput
	}
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	tokens := chunk(reply, 12)
	return &stream{tokens: tokens, started: time.Now()}, nil
}

func (a *Adapter) Cancel(context.Context, string) error { return nil }

func (a *Adapter) Disconnect(context.Context, *domain.MuseAccount) error { return nil }

type stream struct {
	tokens  []string
	idx     int
	started time.Time
}

func (s *stream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	if err := ctx.Err(); err != nil {
		return ports.ExecutionEvent{}, err
	}
	if s.idx < len(s.tokens) {
		t := s.tokens[s.idx]
		s.idx++
		return ports.ExecutionEvent{Kind: "token", Text: t}, nil
	}
	if s.idx == len(s.tokens) {
		s.idx++
		return ports.ExecutionEvent{Kind: "done", Usage: map[string]any{
			"input_units":  len(s.tokens),
			"output_units": len(s.tokens),
		}}, nil
	}
	return ports.ExecutionEvent{}, errors.New("EOF")
}

func chunk(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}

var _ ports.ProviderAdapter = (*Adapter)(nil)
