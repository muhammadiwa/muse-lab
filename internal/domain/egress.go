package domain

import (
	"net"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// M8-C: per-account proxy/egress policy, fail-closed.
//
// The policy lives in muse_accounts.egress_policy (jsonb, migration 0008).
// It stores only routing metadata plus a vault reference: proxy
// username/password are secrets and never appear in the policy, the API,
// logs, or backups. FailClosed is an invariant for proxy mode, not a
// knob: a configured proxy that is down or wrong fails the run with an
// explicit proxy error — traffic never silently falls back to direct.

const (
	EgressModeDirect = "direct"
	EgressModeProxy  = "proxy"

	EgressSchemeHTTP   = "http"
	EgressSchemeSOCKS5 = "socks5"
)

// EgressPolicy is the sanitized per-account egress configuration.
type EgressPolicy struct {
	Mode            string // direct | proxy
	Scheme          string // http | socks5 (proxy mode)
	Host            string
	Port            int
	SecretRefID     *uuid.UUID // vault ref for proxy credentials, if any
	Pinned          bool
	FailClosed      bool // always true in proxy mode
	ExpectedCountry string
	ExpectedASN     string
	Note            string
}

// IsProxy reports whether the account must exit through its proxy.
func (p EgressPolicy) IsProxy() bool { return p.Mode == EgressModeProxy }

// HasCredentials reports whether proxy credentials are stored in the vault.
func (p EgressPolicy) HasCredentials() bool { return p.SecretRefID != nil }

// DirectEgress is the zero policy: no proxy, explicit direct.
func DirectEgress() EgressPolicy {
	return EgressPolicy{Mode: EgressModeDirect, FailClosed: true}
}

// Validate checks the policy shape. Error messages are user-safe
// (Indonesian, no secret material) and wrap ErrInvalidInput.
func (p EgressPolicy) Validate() error {
	switch p.Mode {
	case "", EgressModeDirect:
		return nil
	case EgressModeProxy:
	default:
		return &ValidationError{Message: "Mode egress harus 'direct' atau 'proxy'."}
	}
	if p.Scheme != EgressSchemeHTTP && p.Scheme != EgressSchemeSOCKS5 {
		return &ValidationError{Message: "Skema proxy harus 'http' atau 'socks5'."}
	}
	if !validProxyHost(p.Host) {
		return &ValidationError{Message: "Host proxy tidak valid (isi hostname atau IP saja, tanpa skema/port/path)."}
	}
	if p.Port < 1 || p.Port > 65535 {
		return &ValidationError{Message: "Port proxy harus antara 1 dan 65535."}
	}
	if len(p.ExpectedCountry) > 64 || len(p.ExpectedASN) > 64 || len(p.Note) > 500 {
		return &ValidationError{Message: "Metadata egress terlalu panjang."}
	}
	return nil
}

// validProxyHost accepts a hostname or IP literal only: no scheme,
// userinfo, port, path, or whitespace — those shapes smuggle credentials
// or a second endpoint into a metadata field.
func validProxyHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.ContainsAny(host, " \t\r\n/@:?#[]\\") {
		// Bracketed IPv6 is rejected on purpose: store the bare literal.
		if ip := net.ParseIP(host); ip != nil {
			return true
		}
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
				c >= '0' && c <= '9' || c == '-' || c == '_'
			if !ok {
				return false
			}
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
	}
	return true
}

// Normalized returns the policy with invariants applied: empty mode is
// direct, direct drops proxy fields, proxy forces FailClosed.
func (p EgressPolicy) Normalized() EgressPolicy {
	p.Mode = strings.ToLower(strings.TrimSpace(p.Mode))
	p.Scheme = strings.ToLower(strings.TrimSpace(p.Scheme))
	p.Host = strings.TrimSpace(p.Host)
	p.ExpectedCountry = strings.TrimSpace(p.ExpectedCountry)
	p.ExpectedASN = strings.TrimSpace(p.ExpectedASN)
	p.Note = strings.TrimSpace(p.Note)
	if p.Mode != EgressModeProxy {
		return EgressPolicy{
			Mode:            EgressModeDirect,
			FailClosed:      true,
			ExpectedCountry: p.ExpectedCountry,
			ExpectedASN:     p.ExpectedASN,
			Note:            p.Note,
		}
	}
	p.FailClosed = true
	return p
}

// ToMap renders the allowlisted jsonb shape stored in egress_policy.
// Credentials are never part of it — only the vault reference.
func (p EgressPolicy) ToMap() map[string]any {
	p = p.Normalized()
	m := map[string]any{
		"mode":        p.Mode,
		"fail_closed": true,
	}
	if p.IsProxy() {
		m["scheme"] = p.Scheme
		m["host"] = p.Host
		m["port"] = p.Port
		if p.SecretRefID != nil {
			m["secret_ref_id"] = p.SecretRefID.String()
		}
		if p.Pinned {
			m["pinned"] = true
		}
	}
	if p.ExpectedCountry != "" {
		m["expected_country"] = p.ExpectedCountry
	}
	if p.ExpectedASN != "" {
		m["expected_asn"] = p.ExpectedASN
	}
	if p.Note != "" {
		m["note"] = p.Note
	}
	return m
}

// EgressPolicyFromMap sanitizes a stored/foreign jsonb map into a policy:
// only allowlisted keys survive, so a password-shaped key planted in the
// column can never round-trip into the API or a backup.
func EgressPolicyFromMap(m map[string]any) EgressPolicy {
	if len(m) == 0 {
		return DirectEgress()
	}
	p := EgressPolicy{
		Mode:            strFromMap(m, "mode"),
		Scheme:          strFromMap(m, "scheme"),
		Host:            strFromMap(m, "host"),
		ExpectedCountry: strFromMap(m, "expected_country"),
		ExpectedASN:     strFromMap(m, "expected_asn"),
		Note:            strFromMap(m, "note"),
	}
	switch v := m["port"].(type) {
	case float64:
		p.Port = int(v)
	case int:
		p.Port = v
	case string:
		p.Port, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if v, ok := m["pinned"].(bool); ok {
		p.Pinned = v
	}
	if raw := strFromMap(m, "secret_ref_id"); raw != "" {
		if id, err := uuid.Parse(raw); err == nil && id != uuid.Nil {
			p.SecretRefID = &id
		}
	}
	return p.Normalized()
}

func strFromMap(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
