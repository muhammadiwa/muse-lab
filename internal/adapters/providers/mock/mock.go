// Package mock provides a deterministic ProviderAdapter used for tests and
// for local development. It is only registered in local/test environments
// (or ALLOW_MOCK_PROVIDER=1), never by default in production.
//
// Failure injection (M8-B): markers inside the credential string make
// health checks and executions fail deterministically, so degraded /
// cooldown / failover paths can be proven end-to-end in tests and e2e
// without a real provider account:
//
//	session-expired       health check: session_expired (auth failure)
//	health-transient      health check: provider_unreachable (transient)
//	flaky-health-N        first N health checks fail transient, then OK
//	quota-full            full health check reports 100% quota used
//	exec-fail-auth        execute: needs_auth 401 before any text
//	exec-fail-quota       execute: quota_exhausted before any text
//	exec-fail-transient   execute: provider_unavailable 503 (transient)
//	exec-fail-after-text  execute: one token, then needs_auth 401
//
// Egress (M8-C): the mock has no provider traffic, but it honors the
// egress contract honestly — an unresolvable egress or an unreachable
// configured proxy fails health/execute with proxy_unavailable (real
// TCP dial to the proxy), so fail-closed is provable end-to-end.
package mock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const ProviderKey = "mock"

type Adapter struct {
	mu           sync.Mutex
	healthChecks map[string]int // credential hash -> checks seen (flaky)
}

func New() *Adapter { return &Adapter{healthChecks: map[string]int{}} }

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

// egressFailure returns a proxy_unavailable error when the call's
// egress cannot be used: resolution error, or configured proxy not
// reachable over TCP. Nil means traffic may proceed.
func egressFailure(ctx context.Context) error {
	call, ok := ports.ProviderCallFrom(ctx)
	if !ok {
		return nil
	}
	if call.EgressErr != nil {
		return call.EgressErr
	}
	if call.Egress.IsProxy() {
		conn, err := net.DialTimeout("tcp", call.Egress.Addr(), 3*time.Second)
		if err != nil {
			return fmt.Errorf("%w: proxy %s %s tidak dapat dihubungi",
				domain.ErrProxyUnavailable, call.Egress.Scheme, call.Egress.Addr())
		}
		conn.Close()
	}
	return nil
}

func (a *Adapter) Connect(ctx context.Context, in ports.ConnectInput) (ports.ConnectionMetadata, error) {
	if err := egressFailure(ctx); err != nil {
		return ports.ConnectionMetadata{}, err
	}
	if in.Credential == "" {
		return ports.ConnectionMetadata{}, domain.ErrInvalidInput
	}
	sum := sha256.Sum256([]byte(in.Credential))
	hash := hex.EncodeToString(sum[:])
	return ports.ConnectionMetadata{ExternalSubjectHash: &hash}, nil
}

var flakyRe = regexp.MustCompile(`flaky-health-(\d+)`)

// markerLabel names the injected failure mode so test accounts are
// distinguishable in the UI; empty for a plain mock account.
func markerLabel(cred string) string {
	for _, m := range []string{
		"session-expired", "health-transient", "quota-full",
		"exec-fail-auth", "exec-fail-quota", "exec-fail-transient", "exec-fail-after-text",
	} {
		if strings.Contains(cred, m) {
			return m
		}
	}
	if flakyRe.MatchString(cred) {
		return "flaky-health"
	}
	return ""
}

func (a *Adapter) health(ctx context.Context, acc *domain.MuseAccount, light bool) (ports.HealthResult, error) {
	if acc == nil {
		return ports.HealthResult{}, errors.New("mock: nil account")
	}
	if err := egressFailure(ctx); err != nil {
		return ports.HealthResult{Healthy: false, ErrorCode: "proxy_unavailable"}, err
	}
	cred, _ := ports.ProviderCredential(ctx)
	if strings.Contains(cred, "session-expired") {
		return ports.HealthResult{Healthy: false, ErrorCode: "session_expired"}, nil
	}
	if strings.Contains(cred, "health-transient") {
		return ports.HealthResult{Healthy: false, ErrorCode: "provider_unreachable"},
			errors.New("provider_unreachable")
	}
	if m := flakyRe.FindStringSubmatch(cred); m != nil {
		failures, _ := strconv.Atoi(m[1])
		sum := sha256.Sum256([]byte(cred))
		key := hex.EncodeToString(sum[:])
		a.mu.Lock()
		a.healthChecks[key]++
		seen := a.healthChecks[key]
		a.mu.Unlock()
		if seen <= failures {
			return ports.HealthResult{Healthy: false, ErrorCode: "provider_unreachable"},
				errors.New("provider_unreachable")
		}
	}
	name := "Akun mock"
	if marker := markerLabel(cred); marker != "" {
		name = "Akun mock · " + marker
	}
	res := ports.HealthResult{Healthy: true, ProfileName: &name}
	if !light {
		pct := 42
		txt := "42% used"
		if strings.Contains(cred, "quota-full") {
			pct = 100
			txt = "100% used"
		}
		res.QuotaPercent = &pct
		res.QuotaText = &txt
	}
	return res, nil
}

func (a *Adapter) HealthCheck(ctx context.Context, acc *domain.MuseAccount) (ports.HealthResult, error) {
	return a.health(ctx, acc, false)
}

// HealthCheckLight is the auth-only sweep variant: no quota reported.
func (a *Adapter) HealthCheckLight(ctx context.Context, acc *domain.MuseAccount) (ports.HealthResult, error) {
	return a.health(ctx, acc, true)
}

// Execute streams a canned deterministic reply, token by token, unless the
// credential carries a failure-injection marker.
func (a *Adapter) Execute(ctx context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	if req.UserPrompt == "" {
		return nil, domain.ErrInvalidInput
	}
	if err := egressFailure(ctx); err != nil {
		return &stream{events: []ports.ExecutionEvent{
			{Kind: "error", Code: "proxy_unavailable", Text: err.Error()},
		}, started: time.Now()}, nil
	}
	cred, _ := ports.ProviderCredential(ctx)
	switch {
	case strings.Contains(cred, "exec-fail-after-text"):
		return &stream{events: []ports.ExecutionEvent{
			{Kind: "token", Text: "Sebagian jawaban "},
			{Kind: "error", Code: "needs_auth 401"},
		}, started: time.Now()}, nil
	case strings.Contains(cred, "exec-fail-auth"):
		return &stream{events: []ports.ExecutionEvent{
			{Kind: "error", Code: "needs_auth 401"},
		}, started: time.Now()}, nil
	case strings.Contains(cred, "exec-fail-quota"):
		return &stream{events: []ports.ExecutionEvent{
			{Kind: "error", Code: "quota_exhausted"},
		}, started: time.Now()}, nil
	case strings.Contains(cred, "exec-fail-transient"):
		return &stream{events: []ports.ExecutionEvent{
			{Kind: "error", Code: "provider_unavailable 503"},
		}, started: time.Now()}, nil
	}
	reply := fmt.Sprintf("[%s] Saya menerima tugas: %s", req.AgentVersion.PersonaName, req.UserPrompt)
	tokens := chunk(reply, 12)
	events := make([]ports.ExecutionEvent, 0, len(tokens)+1)
	for _, t := range tokens {
		events = append(events, ports.ExecutionEvent{Kind: "token", Text: t})
	}
	events = append(events, ports.ExecutionEvent{Kind: "done", Usage: map[string]any{
		"input_units":  len(tokens),
		"output_units": len(tokens),
	}})
	return &stream{events: events, started: time.Now()}, nil
}

func (a *Adapter) Cancel(context.Context, string) error { return nil }

func (a *Adapter) Disconnect(context.Context, *domain.MuseAccount) error { return nil }

type stream struct {
	events  []ports.ExecutionEvent
	idx     int
	started time.Time
}

func (s *stream) Next(ctx context.Context) (ports.ExecutionEvent, error) {
	if err := ctx.Err(); err != nil {
		return ports.ExecutionEvent{}, err
	}
	if s.idx < len(s.events) {
		ev := s.events[s.idx]
		s.idx++
		return ev, nil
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
var _ ports.LightHealthChecker = (*Adapter)(nil)
