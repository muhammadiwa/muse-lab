package muse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/egress"
)

// GatewayOutcome classifies gateway credential acquisition (S701).
// Ready means usable non-CVM credentials; NeedsAuth means the session
// cookie is rejected (account must reconnect); Retryable covers network
// failures and not-yet-assigned VMs; Permanent covers protocol-shape
// breaks; UnsupportedCVM means the account leased a confidential VM.
type GatewayOutcome string

const (
	GatewayReady          GatewayOutcome = "ready"
	GatewayNeedsAuth      GatewayOutcome = "needs_auth"
	GatewayRetryable      GatewayOutcome = "retryable"
	GatewayPermanent      GatewayOutcome = "permanent"
	GatewayUnsupportedCVM GatewayOutcome = "unsupported_cvm"
)

// gatewayCredsCacheTTL mirrors the reference credential cache lifetime.
const gatewayCredsCacheTTL = 240 * time.Second

// GatewayCreds are the hatch gateway credentials for one leased VM.
// AuthToken/NotaryToken are secrets: never logged or persisted.
type GatewayCreds struct {
	VMID        string
	VMName      string
	GatewayURL  string
	AuthToken   string
	NotaryToken *string
	CVM         bool
}

// IsCVMNotaryToken reports whether a notary token marks a confidential
// VM (S703): delegation tokens require the web-side proof flow.
func IsCVMNotaryToken(token string) bool {
	return strings.HasPrefix(token, "delegation.")
}

// Msg2Confidential reports whether a Noise handshake Msg2 payload
// contains the confidential marker (S703).
func Msg2Confidential(payload []byte) bool {
	return bytes.Contains(payload, []byte("confidential"))
}

// credHashKey derives the limiter/cache bucket key from a credential
// without retaining the secret itself.
func credHashKey(cookie string) string {
	sum := sha256.Sum256([]byte(cookie))
	return hex.EncodeToString(sum[:])
}

func (a *Adapter) cachedCreds(key string) (GatewayCreds, bool) {
	a.credMu.Lock()
	defer a.credMu.Unlock()
	if a.credCache == nil {
		return GatewayCreds{}, false
	}
	entry, ok := a.credCache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return GatewayCreds{}, false
	}
	return entry.creds, true
}

func (a *Adapter) storeCreds(key string, creds GatewayCreds) {
	a.credMu.Lock()
	defer a.credMu.Unlock()
	if a.credCache == nil {
		a.credCache = make(map[string]cachedGatewayCreds)
	}
	a.credCache[key] = cachedGatewayCreds{creds: creds, expiresAt: time.Now().Add(gatewayCredsCacheTTL)}
}

// postGatewayJSON POSTs JSON to a hatch endpoint and decodes the JSON
// object body. Transport errors are returned separately from HTTP
// status so callers can classify retryability.
func (a *Adapter) postGatewayJSON(ctx context.Context, path, cookie string, body any) (int, map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, err
	}
	a.applyHeaders(req, cookie)
	req.Header.Set("Content-Type", "application/json")

	client, cerr := a.httpClient(ctx)
	if cerr != nil {
		return 0, nil, cerr
	}
	resp, err := client.Do(req)
	if err != nil {
		if resolved, rerr := resolvedEgress(ctx); rerr == nil && resolved.IsProxy() {
			return 0, nil, egress.WrapTransportError(resolved, err)
		}
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var parsed map[string]any
	_ = json.Unmarshal(data, &parsed)
	return resp.StatusCode, parsed, nil
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// FetchGatewayCreds obtains hatch gateway credentials for a session
// cookie: auth_check, vm/wake, lease-vm (standard then hatch_vm),
// token, and the noise-notary-token fallback — mirroring the reference
// protocol (protocol_muse.rs fetch_gateway_creds). Outcomes follow
// S701/S703: 401/403 or ok=false is NeedsAuth, transport failures and
// unassigned VMs are Retryable, CVM notary tokens are
// UnsupportedCVM. Ready credentials are cached per cookie hash for
// gatewayCredsCacheTTL; secrets are never logged.
func (a *Adapter) FetchGatewayCreds(ctx context.Context, cookie string) (GatewayCreds, GatewayOutcome, error) {
	if strings.TrimSpace(cookie) == "" {
		return GatewayCreds{}, GatewayPermanent, domain.ErrInvalidInput
	}
	// Cache identity includes account + egress fingerprint (M8-C):
	// creds minted via one proxy are never reused under another.
	cacheKey := accountEgressKey(ctx, cookie)
	if creds, ok := a.cachedCreds(cacheKey); ok {
		return creds, GatewayReady, nil
	}

	info, status, err := a.authCheck(ctx, cookie)
	if err != nil {
		return GatewayCreds{}, GatewayRetryable, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return GatewayCreds{}, GatewayNeedsAuth, domain.ErrUnauthenticated
	}
	if status < 200 || status >= 300 {
		if status >= 500 {
			return GatewayCreds{}, GatewayRetryable, nil
		}
		return GatewayCreds{}, GatewayPermanent, nil
	}
	if okVal, hasOK := info["ok"].(bool); hasOK && !okVal {
		return GatewayCreds{}, GatewayNeedsAuth, domain.ErrUnauthenticated
	}

	// Wake is best-effort in the reference flow.
	_, _, _ = a.postGatewayJSON(ctx, "/api/hatch/vm/wake", cookie, map[string]any{"retry_count": 0})

	var leased *GatewayCreds
	for _, vmType := range []string{"standard", "hatch_vm"} {
		respStatus, body, err := a.postGatewayJSON(ctx, "/api/hatch/lease-vm", cookie, map[string]any{"vmType": vmType})
		if err != nil {
			return GatewayCreds{}, GatewayRetryable, err
		}
		if respStatus == http.StatusUnauthorized || respStatus == http.StatusForbidden {
			return GatewayCreds{}, GatewayNeedsAuth, domain.ErrUnauthenticated
		}
		if respStatus < 200 || respStatus >= 300 {
			continue
		}
		gatewayURL := strField(body, "gatewayUrl")
		vmName := strField(body, "vmName")
		vmID := strField(body, "vmId")
		if vmID == "" {
			vmID = vmName
		}
		if strField(body, "status") == "assigned" && gatewayURL != "" && vmID != "" {
			if vmName == "" {
				vmName = vmID
			}
			leased = &GatewayCreds{VMID: vmID, VMName: vmName, GatewayURL: gatewayURL}
			break
		}
	}
	if leased == nil {
		return GatewayCreds{}, GatewayRetryable, nil
	}

	tokenStatus, tokBody, err := a.postGatewayJSON(ctx, "/api/hatch/token", cookie, map[string]any{
		"vmAddress": leased.GatewayURL,
		"vmName":    leased.VMName,
	})
	if err != nil {
		return GatewayCreds{}, GatewayRetryable, err
	}
	if tokenStatus < 200 || tokenStatus >= 300 {
		if tokenStatus >= 500 {
			return GatewayCreds{}, GatewayRetryable, nil
		}
		return GatewayCreds{}, GatewayPermanent, nil
	}
	leased.AuthToken = strField(tokBody, "token")
	if leased.AuthToken == "" {
		return GatewayCreds{}, GatewayPermanent, nil
	}
	if nt := strField(tokBody, "notary_token"); nt != "" {
		leased.NotaryToken = &nt
	}
	if leased.NotaryToken == nil {
		if _, nv, nerr := a.postGatewayJSON(ctx, "/api/hatch/noise-notary-token", cookie, map[string]any{"vmName": leased.VMName}); nerr == nil {
			if nt := strField(nv, "notaryToken", "notary_token"); nt != "" {
				leased.NotaryToken = &nt
			}
		}
	}
	if leased.NotaryToken != nil && IsCVMNotaryToken(*leased.NotaryToken) {
		leased.CVM = true
		return *leased, GatewayUnsupportedCVM, nil
	}

	a.storeCreds(cacheKey, *leased)
	return *leased, GatewayReady, nil
}
