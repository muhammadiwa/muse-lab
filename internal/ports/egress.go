package ports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M8-C: the provider call context carries the account identity and its
// resolved egress next to the credential. This is also the foundation
// M8-D (browser profile per account) builds on: a profile is born with
// the account's egress instead of being patched later.

// ResolvedEgress is an account's egress with vault credentials decrypted
// for one call. Username/Password are secrets: never log, persist, or
// return them. A nil *ResolvedEgress in a call means "no account egress
// was resolved" (legacy/test paths) and adapters must still not fall
// back to HTTP_PROXY-style environment proxies.
type ResolvedEgress struct {
	Mode     string // domain.EgressModeDirect | domain.EgressModeProxy
	Scheme   string // http | socks5
	Host     string
	Port     int
	Username string
	Password string
}

// IsProxy reports whether traffic must go through the proxy.
func (e *ResolvedEgress) IsProxy() bool {
	return e != nil && e.Mode == domain.EgressModeProxy
}

// Addr is the proxy host:port (safe to log: no credentials).
func (e *ResolvedEgress) Addr() string {
	if e == nil {
		return ""
	}
	return net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
}

// ProxyURL builds the proxy URL including credentials. The result is a
// secret-bearing value: hand it to transports only, never log it.
func (e *ResolvedEgress) ProxyURL() *url.URL {
	u := &url.URL{Scheme: e.Scheme, Host: e.Addr()}
	if e.Username != "" {
		if e.Password != "" {
			u.User = url.UserPassword(e.Username, e.Password)
		} else {
			u.User = url.User(e.Username)
		}
	}
	return u
}

// Fingerprint identifies the egress configuration (including a hash of
// the credentials) for cache/limiter keys: changing the proxy must
// invalidate gateway credentials and client caches minted under the old
// egress. The fingerprint itself reveals nothing usable.
func (e *ResolvedEgress) Fingerprint() string {
	if !e.IsProxy() {
		return "direct"
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%s|%s",
		e.Scheme, e.Host, e.Port, e.Username, e.Password)))
	return "proxy:" + hex.EncodeToString(sum[:16])
}

// ProviderCall is everything an adapter needs to attribute one call to
// an account and route it through that account's egress.
type ProviderCall struct {
	AccountID uuid.UUID
	Egress    *ResolvedEgress
	// EgressErr is set when the account has a proxy configured but it
	// could not be resolved (e.g. vault secret unreadable). Adapters
	// must fail the call with this error — fail-closed, never direct.
	EgressErr error
}

type providerCallKey struct{}

// WithProviderCall attaches the account + resolved egress to ctx for a
// single provider call. Never log or persist this context value.
func WithProviderCall(ctx context.Context, call ProviderCall) context.Context {
	return context.WithValue(ctx, providerCallKey{}, call)
}

// ProviderCallFrom extracts the provider call context, if present.
func ProviderCallFrom(ctx context.Context) (ProviderCall, bool) {
	v, ok := ctx.Value(providerCallKey{}).(ProviderCall)
	return v, ok
}
