// Package muse implements ProviderAdapter for real muse.ai accounts using
// user-supplied session cookies against muse.ai REST & Next.js RSC endpoints.
package muse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/egress"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

const (
	ProviderKey     = "muse"
	defaultBaseURL  = "https://muse.ai"
	defaultActionID = "40b8543b16fd341fb0eabb78dda06647b09e0e8472"
)

var (
	reNextScript = regexp.MustCompile(`/_next/static/[^"']+\.js`)
	reSubAction  = regexp.MustCompile(`createServerReference\)\("([0-9a-f]{32,64})"[^)]*"fetchSubscriptionAction"\)`)
	reProfAction = regexp.MustCompile(`createServerReference\)\("([0-9a-f]{32,64})"[^)]*"((?:fetch|get)(?:User|Account|Profile|Viewer|Settings|Email|Identity|Me|CurrentUser|HatchUser|HatchProfile|HatchSettings|HatchEmail)[A-Za-z0-9_]*Action)"\)`)
	reEmail      = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reChunkPath  = regexp.MustCompile(`chunks/[A-Za-z0-9_-]+\.js`)
)

type Adapter struct {
	baseURL  string
	mu       sync.RWMutex
	actionID string
	client   *http.Client

	credMu    sync.Mutex
	credCache map[string]cachedGatewayCreds

	// clients caches one HTTP client per egress fingerprint (M8-C):
	// each account's traffic is pinned to its own proxy or explicit
	// direct, never to a shared client or HTTP_PROXY env.
	clientsMu sync.Mutex
	clients   map[string]*http.Client

	// noiseEnabled is the EP-07 S705 kill switch: when false, Execute
	// refuses to dial the Noise gateway even with ready credentials.
	noiseEnabled bool

	limiter *noiseLimiter
}

type cachedGatewayCreds struct {
	creds     GatewayCreds
	expiresAt time.Time
}

type Option func(*Adapter)

func WithBaseURL(u string) Option {
	return func(a *Adapter) { a.baseURL = strings.TrimRight(u, "/") }
}

// WithNoiseEnabled toggles the S705 kill switch for Noise execution.
func WithNoiseEnabled(enabled bool) Option {
	return func(a *Adapter) { a.noiseEnabled = enabled }
}

// WithNoiseConcurrency sets the per-account and global Noise execution
// limits (S705). Non-positive values fall back to defaults (1 and 8).
func WithNoiseConcurrency(perAccount, global int) Option {
	return func(a *Adapter) { a.limiter = newNoiseLimiter(perAccount, global) }
}

func WithHTTPClient(c *http.Client) Option {
	return func(a *Adapter) { a.client = c }
}

func WithActionID(id string) Option {
	return func(a *Adapter) { a.actionID = id }
}

func New(opts ...Option) *Adapter {
	a := &Adapter{
		baseURL:      defaultBaseURL,
		actionID:     defaultActionID,
		client:       &http.Client{Timeout: 30 * time.Second},
		credCache:    make(map[string]cachedGatewayCreds),
		clients:      make(map[string]*http.Client),
		noiseEnabled: true,
		limiter:      newNoiseLimiter(1, 8),
	}
	for _, o := range opts {
		o(a)
	}
	return a
}

// resolvedEgress extracts the call's egress. A configured-but-
// unresolvable proxy (EgressErr) is a hard error: fail-closed.
func resolvedEgress(ctx context.Context) (*ports.ResolvedEgress, error) {
	call, ok := ports.ProviderCallFrom(ctx)
	if !ok {
		return &ports.ResolvedEgress{Mode: domain.EgressModeDirect}, nil
	}
	if call.EgressErr != nil {
		return nil, call.EgressErr
	}
	if call.Egress == nil {
		return &ports.ResolvedEgress{Mode: domain.EgressModeDirect}, nil
	}
	return call.Egress, nil
}

// accountEgressKey identifies (account, egress) for caches and the
// concurrency limiter: changing an account's proxy invalidates gateway
// credentials minted under the old egress.
func accountEgressKey(ctx context.Context, cookie string) string {
	call, _ := ports.ProviderCallFrom(ctx)
	fp := "direct"
	if call.Egress != nil {
		fp = call.Egress.Fingerprint()
	}
	return credHashKey(cookie) + "|" + call.AccountID.String() + "|" + fp
}

// httpClient returns the client pinned to this call's egress. Direct
// is explicit (Proxy=nil): HTTP_PROXY-style environment variables
// never apply to account traffic (M8-C).
func (a *Adapter) httpClient(ctx context.Context) (*http.Client, error) {
	resolved, err := resolvedEgress(ctx)
	if err != nil {
		return nil, err
	}
	key := resolved.Fingerprint()
	a.clientsMu.Lock()
	defer a.clientsMu.Unlock()
	if a.clients == nil {
		a.clients = make(map[string]*http.Client)
	}
	if c, ok := a.clients[key]; ok {
		return c, nil
	}
	var base *http.Transport
	if a.client != nil && a.client.Transport != nil {
		tr, ok := a.client.Transport.(*http.Transport)
		if !ok {
			if resolved.IsProxy() {
				return nil, fmt.Errorf("%w: transport HTTP kustom tidak dapat di-route lewat proxy akun",
					domain.ErrProxyUnavailable)
			}
			return a.client, nil
		}
		base = tr
	}
	timeout := 30 * time.Second
	if a.client != nil && a.client.Timeout > 0 {
		timeout = a.client.Timeout
	}
	c := egress.HTTPClient(resolved, base, timeout)
	a.clients[key] = c
	return c, nil
}

func (a *Adapter) ProviderKey() string { return ProviderKey }

func (a *Adapter) Capabilities(context.Context) (ports.Capabilities, error) {
	return ports.Capabilities{
		SupportsStream:      true,
		SupportsToolCalls:   false,
		SupportsCancel:      false,
		SupportsHealthCheck: true,
		MaxConcurrencyHint:  1,
	}, nil
}

func (a *Adapter) Connect(ctx context.Context, in ports.ConnectInput) (ports.ConnectionMetadata, error) {
	cred := strings.TrimSpace(in.Credential)
	if cred == "" {
		return ports.ConnectionMetadata{}, domain.ErrInvalidInput
	}

	info, status, err := a.authCheck(ctx, cred)
	if err != nil {
		return ports.ConnectionMetadata{}, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return ports.ConnectionMetadata{}, domain.ErrUnauthenticated
	}
	if status < 200 || status >= 300 {
		return ports.ConnectionMetadata{}, fmt.Errorf("muse: auth check failed with status %d", status)
	}
	if okVal, hasOK := info["ok"].(bool); hasOK && !okVal {
		return ports.ConnectionMetadata{}, domain.ErrUnauthenticated
	}

	identity := extractIdentity(info)
	if identity == "" {
		identity = a.fetchIdentity(ctx, cred)
	}

	subjectSource := cred
	if identity != "" {
		subjectSource = identity
	}

	sum := sha256.Sum256([]byte(subjectSource))
	hash := hex.EncodeToString(sum[:])
	meta := ports.ConnectionMetadata{ExternalSubjectHash: &hash}
	if identity != "" {
		meta.DisplayIdentity = &identity
	}
	return meta, nil
}

// authHealth is the cheap session validation shared by the light and
// full checks. It returns the auth payload when the session is alive.
func (a *Adapter) authHealth(ctx context.Context, acc *domain.MuseAccount) (map[string]any, string, ports.HealthResult, error) {
	if acc == nil {
		return nil, "", ports.HealthResult{}, errors.New("muse: nil account")
	}
	cred, ok := ports.ProviderCredential(ctx)
	if !ok {
		return nil, "", ports.HealthResult{Healthy: false, ErrorCode: "missing_credential"}, nil
	}
	info, status, err := a.authCheck(ctx, cred)
	if err != nil {
		code := "provider_unreachable"
		if errors.Is(err, domain.ErrProxyUnavailable) {
			// Proxy mati/salah bukan sesi mati (M8-C).
			code = "proxy_unavailable"
		}
		return nil, cred, ports.HealthResult{Healthy: false, ErrorCode: code}, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, cred, ports.HealthResult{Healthy: false, ErrorCode: "session_expired"}, nil
	}
	if status < 200 || status >= 300 {
		return nil, cred, ports.HealthResult{Healthy: false, ErrorCode: fmt.Sprintf("http_%d", status)}, nil
	}
	if okVal, hasOK := info["ok"].(bool); hasOK && !okVal {
		return nil, cred, ports.HealthResult{Healthy: false, ErrorCode: "session_expired"}, nil
	}
	return info, cred, ports.HealthResult{Healthy: true}, nil
}

// HealthCheckLight validates the session only (M8-B frequent sweep): no
// quota RSC discovery, no profile fetch.
func (a *Adapter) HealthCheckLight(ctx context.Context, acc *domain.MuseAccount) (ports.HealthResult, error) {
	info, _, res, err := a.authHealth(ctx, acc)
	if err != nil || !res.Healthy {
		return res, err
	}
	if identity := extractIdentity(info); identity != "" {
		res.DisplayIdentity = &identity
	}
	return res, nil
}

func (a *Adapter) HealthCheck(ctx context.Context, acc *domain.MuseAccount) (ports.HealthResult, error) {
	info, cred, res, err := a.authHealth(ctx, acc)
	if err != nil || !res.Healthy {
		return res, err
	}

	pct, txt, detail := a.fetchQuota(ctx, cred)
	if txt == nil {
		fallback := "Terhubung (kuota belum tersedia)"
		txt = &fallback
	}
	res = ports.HealthResult{
		Healthy:      true,
		QuotaPercent: pct,
		QuotaText:    txt,
		Detail:       detail,
	}
	if identity := extractIdentity(info); identity != "" {
		res.DisplayIdentity = &identity
	}
	if prof := a.FetchProfile(ctx, cred); prof.Name != "" || prof.Email != "" {
		if prof.Name != "" {
			name := prof.Name
			res.ProfileName = &name
		}
		if prof.Email != "" {
			email := prof.Email
			res.Email = &email
		}
	}
	return res, nil
}

// singleErrorStream emits exactly one provider error event then EOF.
type singleErrorStream struct {
	code string
	text string
	sent bool
}

func (s *singleErrorStream) Next(context.Context) (ports.ExecutionEvent, error) {
	if s.sent {
		return ports.ExecutionEvent{}, errors.New("EOF")
	}
	s.sent = true
	return ports.ExecutionEvent{Kind: "error", Code: s.code, Text: s.text}, nil
}

// Execute gates chat execution on gateway credential classification
// (S701/S703) and, for ready credentials, runs the Noise transport
// chat stream (S702). Error codes are chosen so the worker retry
// classifier behaves correctly: retryable gateway states use a
// transient marker, CVM and needs-auth states fail permanently
// (fail-closed). Transport failures after a ready classification are
// reported as provider_unavailable (transient marker).
func (a *Adapter) Execute(ctx context.Context, req ports.ExecuteRequest) (ports.ExecutionStream, error) {
	cred, ok := ports.ProviderCredential(ctx)
	if !ok || strings.TrimSpace(cred) == "" {
		return &singleErrorStream{code: "missing_credential"}, nil
	}
	creds, outcome, ferr := a.FetchGatewayCreds(ctx, cred)
	if errors.Is(ferr, domain.ErrProxyUnavailable) {
		return &singleErrorStream{code: "proxy_unavailable", text: ferr.Error()}, nil
	}
	switch outcome {
	case GatewayNeedsAuth:
		return &singleErrorStream{code: "needs_auth"}, nil
	case GatewayUnsupportedCVM:
		return &singleErrorStream{code: "unsupported_cvm"}, nil
	case GatewayRetryable:
		return &singleErrorStream{code: "provider_unavailable"}, nil
	case GatewayPermanent:
		return &singleErrorStream{code: "gateway_error"}, nil
	}
	if !a.noiseEnabled {
		return &singleErrorStream{code: "noise_disabled"}, nil
	}
	release, acquired := a.limiter.tryAcquire(accountEgressKey(ctx, cred))
	if !acquired {
		return &singleErrorStream{code: "concurrency_limited"}, nil
	}
	conn, err := connectNoise(ctx, creds)
	if err != nil {
		release()
		if errors.Is(err, errNoiseCVM) {
			return &singleErrorStream{code: "unsupported_cvm"}, nil
		}
		if errors.Is(err, domain.ErrProxyUnavailable) {
			return &singleErrorStream{code: "proxy_unavailable", text: err.Error()}, nil
		}
		return &singleErrorStream{code: "provider_unavailable"}, nil
	}
	prompt := req.UserPrompt
	if req.SystemPrompt != "" && prompt != "" {
		prompt = req.SystemPrompt + "\n\n" + prompt
	} else if prompt == "" {
		prompt = req.SystemPrompt
	}
	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	stream, err := newMuseChatStream(conn, prompt, timeout, req.NodeID)
	if err != nil {
		release()
		conn.close()
		return &singleErrorStream{code: "provider_unavailable"}, nil
	}
	// Release the limiter slot when the stream ends, or when the
	// execution context is cancelled without another Next call
	// (approval parking abandons the stream).
	go func() {
		<-ctx.Done()
		release()
	}()
	return &limitedStream{inner: stream, release: release}, nil
}

func (a *Adapter) Cancel(context.Context, string) error {
	return errors.New("muse: cancel not yet implemented")
}

func (a *Adapter) Disconnect(context.Context, *domain.MuseAccount) error {
	return nil
}

func (a *Adapter) authCheck(ctx context.Context, cookie string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/api/auth/check", bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, 0, err
	}
	a.applyHeaders(req, cookie)
	req.Header.Set("Content-Type", "application/json")

	client, cerr := a.httpClient(ctx)
	if cerr != nil {
		return nil, 0, cerr
	}
	resp, err := client.Do(req)
	if err != nil {
		if resolved, rerr := resolvedEgress(ctx); rerr == nil && resolved.IsProxy() {
			return nil, 0, egress.WrapTransportError(resolved, err)
		}
		return nil, 0, fmt.Errorf("%w: %v", domain.ErrProviderUnreachable, err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	return parsed, resp.StatusCode, nil
}

func (a *Adapter) getActionID() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.actionID
}

func (a *Adapter) setActionID(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.actionID = id
}

func (a *Adapter) fetchQuota(ctx context.Context, cookie string) (*int, *string, map[string]any) {
	id := a.getActionID()
	if id != "" {
		if pct, txt, detail := a.postSubAction(ctx, cookie, id); txt != nil || pct != nil {
			return pct, txt, detail
		}
	}
	subID := a.discoverSubActionID(ctx, cookie)
	if subID != "" && subID != id {
		a.setActionID(subID)
		return a.postSubAction(ctx, cookie, subID)
	}
	return nil, nil, nil
}

// discoverSubActionID finds the current fetchSubscriptionAction ID. The
// action lives in a lazily loaded Turbopack chunk that is not referenced by
// the initial HTML, so after scanning the initial scripts it harvests
// chunk paths quoted inside them (BFS) until the needle is found.
func (a *Adapter) discoverSubActionID(ctx context.Context, cookie string) string {
	html := a.fetchPage(ctx, a.baseURL+"/", cookie)
	seen := map[string]bool{}
	var queue []string
	enqueue := func(p string) {
		if !seen[p] {
			seen[p] = true
			queue = append(queue, p)
		}
	}
	for _, p := range reNextScript.FindAllString(html, -1) {
		enqueue(p)
	}
	fetched := 0
	for len(queue) > 0 && fetched < 350 {
		sp := queue[0]
		queue = queue[1:]
		fetched++
		js := a.fetchPage(ctx, a.baseURL+sp, cookie)
		if id := extractSubActionID(js); id != "" {
			return id
		}
		for _, m := range reChunkPath.FindAllString(js, -1) {
			enqueue("/_next/static/immutable/" + m)
		}
	}
	return ""
}

func (a *Adapter) postSubAction(ctx context.Context, cookie, actionID string) (*int, *string, map[string]any) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/", bytes.NewReader([]byte(`[{"includeAgreement":true}]`)))
	if err != nil {
		return nil, nil, nil
	}
	a.applyHeaders(req, cookie)
	req.Header.Set("Accept", "text/x-component")
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	req.Header.Set("Next-Action", actionID)

	client, cerr := a.httpClient(ctx)
	if cerr != nil {
		slog.Debug("muse: egress tidak dapat dipakai", "err", cerr)
		return nil, nil, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		slog.Debug("muse: sub action request failed", "err", err)
		return nil, nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Debug("muse: sub action non-2xx", "status", resp.StatusCode, "action_id", actionID)
		return nil, nil, nil
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, nil, nil
	}
	pct, txt, detail := parseMuseSubscription(string(raw))
	if pct == nil && txt == nil {
		slog.Debug("muse: sub action response unparsed", "bytes", len(raw), "action_id", actionID)
	}
	return pct, txt, detail
}

func (a *Adapter) fetchIdentity(ctx context.Context, cookie string) string {
	html := a.fetchPage(ctx, a.baseURL+"/", cookie)
	if m := reEmail.FindString(html); m != "" {
		return m
	}
	_, profIDs := a.scanScripts(ctx, html, cookie)
	for _, pid := range profIDs {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/", bytes.NewReader([]byte(`[]`)))
		if err != nil {
			continue
		}
		a.applyHeaders(req, cookie)
		req.Header.Set("Accept", "text/x-component")
		req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
		req.Header.Set("Next-Action", pid)

		client, cerr := a.httpClient(ctx)
		if cerr != nil {
			return ""
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if id := findEmailOrIdentity(string(raw)); id != "" {
				return id
			}
		}
	}
	return ""
}

func (a *Adapter) discoverActions(ctx context.Context, cookie string) (subID string, profIDs []string) {
	for _, route := range []string{"/", "/settings"} {
		html := a.fetchPage(ctx, a.baseURL+route, cookie)
		if html == "" {
			continue
		}
		s, p := a.scanScripts(ctx, html, cookie)
		if subID == "" {
			subID = s
		}
		profIDs = append(profIDs, p...)
		if subID != "" && len(profIDs) > 0 {
			break
		}
	}
	return subID, profIDs
}

func (a *Adapter) scanScripts(ctx context.Context, html, cookie string) (subID string, profIDs []string) {
	paths := reNextScript.FindAllString(html, 12)
	seen := map[string]struct{}{}
	for _, p := range paths {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		js := a.fetchPage(ctx, a.baseURL+p, cookie)
		if js == "" {
			continue
		}
		if subID == "" {
			subID = extractSubActionID(js)
		}
		for _, m := range reProfAction.FindAllStringSubmatch(js, 5) {
			if len(m) > 1 {
				profIDs = append(profIDs, m[1])
			}
		}
		if subID != "" && len(profIDs) > 0 {
			break
		}
	}
	slog.Debug("muse: script scan", "scripts", len(seen), "sub_found", subID != "", "prof_count", len(profIDs))
	return subID, profIDs
}

func extractSubActionID(js string) string {
	const needle = "fetchSubscriptionAction"
	pos := strings.Index(js, needle)
	if pos < 0 {
		return ""
	}
	start := pos - 240
	if start < 0 {
		start = 0
	}
	slice := js[start:pos]
	if idx := strings.LastIndex(slice, "createServerReference"); idx >= 0 {
		slice = slice[idx:]
	}
	parts := strings.Split(slice, `"`)
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if len(p) >= 32 && len(p) <= 64 && isHex(p) {
			return p
		}
	}
	return ""
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func (a *Adapter) fetchPage(ctx context.Context, targetURL, cookie string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return ""
	}
	a.applyHeaders(req, cookie)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	client, cerr := a.httpClient(ctx)
	if cerr != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	return string(b)
}

func (a *Adapter) applyHeaders(req *http.Request, cookie string) {
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Origin", a.baseURL)
	req.Header.Set("Referer", a.baseURL+"/")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("sec-ch-ua", `"Chromium";v="136", "Google Chrome";v="136", "Not.A/Brand";v="99"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)
	req.Header.Set("sec-fetch-site", "same-origin")
	req.Header.Set("sec-fetch-mode", "cors")
	req.Header.Set("sec-fetch-dest", "empty")
}

func extractIdentity(m map[string]any) string {
	if m == nil {
		return ""
	}
	for _, k := range []string{"email", "username", "handle", "name", "viewer_id", "viewerId", "user_id", "userId"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if u, ok := m["user"].(map[string]any); ok {
		return extractIdentity(u)
	}
	return ""
}

func findEmailOrIdentity(raw string) string {
	if m := reEmail.FindString(raw); m != "" {
		return m
	}
	for _, line := range strings.Split(raw, "\n") {
		idx := strings.IndexAny(line, "{[")
		if idx < 0 {
			continue
		}
		var v any
		if json.Unmarshal([]byte(line[idx:]), &v) == nil {
			if m, ok := v.(map[string]any); ok {
				if id := extractIdentity(m); id != "" {
					return id
				}
			}
		}
	}
	return ""
}

// parseMuseSubscription mirrors protocol_muse.rs RSC subscription parsing.
// Returns (usedPct, planValue, detail). Detail mirrors Rust QuotaDetail:
// plan_label, plan_value, plan_subtext, plan_used_percent, state,
// quota_status, resets_at (epoch seconds), and topup extra_* fields.
func parseMuseSubscription(raw string) (*int, *string, map[string]any) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		idx := strings.IndexAny(line, "{[")
		if idx < 0 {
			continue
		}
		var val any
		if err := json.Unmarshal([]byte(line[idx:]), &val); err != nil {
			continue
		}
		if pct, txt, detail, ok := findMuseSub(val, 0); ok {
			return pct, txt, detail
		}
	}
	return nil, nil, nil
}

func findMuseSub(val any, depth int) (*int, *string, map[string]any, bool) {
	if depth > 8 {
		return nil, nil, nil, false
	}
	if m, ok := val.(map[string]any); ok {
		if pct, txt, detail, found := mapMuseSub(m); found {
			return pct, txt, detail, true
		}
		for _, child := range m {
			if pct, txt, detail, found := findMuseSub(child, depth+1); found {
				return pct, txt, detail, true
			}
		}
	} else if arr, ok := val.([]any); ok {
		for _, child := range arr {
			if pct, txt, detail, found := findMuseSub(child, depth+1); found {
				return pct, txt, detail, true
			}
		}
	}
	return nil, nil, nil, false
}

func mapMuseSub(node map[string]any) (*int, *string, map[string]any, bool) {
	s := node
	if sub, ok := node["subscription"].(map[string]any); ok {
		if _, hasUsage := sub["usage"]; hasUsage {
			s = sub
		}
	}
	u, ok := s["usage"].(map[string]any)
	if !ok {
		return nil, nil, nil, false
	}
	hasUsageKey := false
	for _, k := range []string{"state", "percentUsed", "percent_used", "quotaStatus", "quota_status"} {
		if _, exists := u[k]; exists {
			hasUsageKey = true
			break
		}
	}
	if !hasUsageKey {
		return nil, nil, nil, false
	}

	stateStr, _ := u["state"].(string)
	qStatus := strAny(u, "quotaStatus", "quota_status")
	var usedPct *int
	if stateStr != "UNLIMITED" {
		if p, ok := numAny(u, "percentUsed", "percent_used"); ok && !math.IsNaN(p) {
			clamped := int(math.Max(0, math.Min(100, math.Round(p))))
			usedPct = &clamped
		} else if qStatus == "DEPLETED" {
			v := 100
			usedPct = &v
		}
	}

	planLabel := strAny(s, "usageRowLabel", "usage_row_label")
	if planLabel == "" {
		if tier, ok := s["tier"].(map[string]any); ok {
			planLabel = strAny(tier, "name")
		}
	}
	if planLabel == "" {
		switch strAny(s, "subscriptionType", "subscription_type") {
		case "PAID":
			planLabel = "Paket Berbayar"
		case "COMPLIMENTARY":
			planLabel = "Paket Promo"
		case "FREE":
			planLabel = "Paket Gratis"
		}
	}

	planValue := strAny(s, "usageRowValueLabel", "usage_row_value_label")
	if planValue == "" {
		switch {
		case stateStr == "UNLIMITED":
			planValue = "Unlimited"
		case usedPct != nil:
			planValue = fmt.Sprintf("%d%% terpakai", *usedPct)
		case qStatus == "DEPLETED":
			planValue = "Kuota habis"
		case qStatus == "LOW":
			planValue = "Kuota menipis"
		default:
			planValue = "Kuota tersedia"
		}
	}

	detail := map[string]any{
		"plan_label": planLabel,
		"plan_value": planValue,
	}
	if usedPct != nil {
		detail["plan_used_percent"] = *usedPct
	}
	if sub := strAny(s, "statusSubtitle", "status_subtitle", "usageRowFooter", "usage_row_footer"); sub != "" {
		detail["plan_subtext"] = sub
	}
	if stateStr != "" {
		detail["state"] = stateStr
	}
	if qStatus != "" {
		detail["quota_status"] = qStatus
	}
	if resetsAt, ok := numAny(u, "resetsAt", "resets_at"); ok && resetsAt > 0 {
		secs := resetsAt
		if secs > 100_000_000_000 {
			secs /= 1000
		}
		detail["resets_at"] = int64(math.Round(secs))
	}

	topupVal := strAny(s, "topupRowValueLabel", "topup_row_value_label")
	topupBal, hasBal := numAny(s, "topupBalance", "topup_balance")
	topupTot, hasTot := numAny(s, "topupTotal", "topup_total")
	if topupVal != "" || (hasTot && topupTot > 0) {
		extraLabel := strAny(s, "topupRowLabel", "topup_row_label")
		if extraLabel == "" {
			extraLabel = "Top-up"
		}
		detail["extra_label"] = extraLabel
		var extraUsed *int
		if hasTot && topupTot > 0 && hasBal {
			p := int(math.Round((topupTot - topupBal) / topupTot * 100))
			p = int(math.Max(0, math.Min(100, float64(p))))
			extraUsed = &p
			detail["extra_used_percent"] = p
			detail["topup_balance"] = topupBal
			detail["topup_total"] = topupTot
		}
		extraValue := topupVal
		if extraValue == "" && extraUsed != nil {
			extraValue = fmt.Sprintf("%d%% terpakai", *extraUsed)
		}
		if extraValue != "" {
			detail["extra_value"] = extraValue
		}
		detail["extra_subtext"] = "Saldo tersedia"
	}

	return usedPct, &planValue, detail, true
}

func strAny(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func numAny(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		switch n := m[k].(type) {
		case float64:
			return n, true
		case int:
			return float64(n), true
		}
	}
	return 0, false
}

var _ ports.ProviderAdapter = (*Adapter)(nil)
