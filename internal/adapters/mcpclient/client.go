// Package mcpclient talks JSON-RPC to external MCP servers over
// Streamable HTTP. It implements ports.MCPClient: initialize handshake
// for probe, tools/list for discovery, and tools/call for execution.
// Private/loopback targets are refused unless the caller explicitly
// allows them, mirroring the gateway egress policy.
package mcpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var (
	ErrEgressBlocked        = errors.New("egress_blocked: target privat ditolak")
	ErrUnsupportedTransport = errors.New("transport_tidak_didukung: klien MCP hanya mendukung streamable_http/http")
	ErrInvalidEndpoint      = errors.New("endpoint_tidak_valid")
)

const (
	protocolVersion  = "2025-03-26"
	maxResponseBytes = 4 << 20
	defaultTimeout   = 15 * time.Second
)

type Client struct {
	HTTP *http.Client
}

func New() *Client {
	return &Client{HTTP: &http.Client{}}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

const maxTimeout = 300 * time.Second

func timeoutFor(target ports.MCPTarget) time.Duration {
	if target.TimeoutMs > 0 {
		d := time.Duration(target.TimeoutMs) * time.Millisecond
		if d > maxTimeout {
			return maxTimeout
		}
		return d
	}
	return defaultTimeout
}

func (c *Client) Probe(ctx context.Context, target ports.MCPTarget) (ports.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(target))
	defer cancel()
	started := time.Now()
	result, _, err := c.initialize(ctx, target)
	if err != nil {
		return ports.ProbeResult{}, err
	}
	pr := ports.ProbeResult{LatencyMs: time.Since(started).Milliseconds()}
	if result != nil {
		if pv, ok := result["protocolVersion"].(string); ok {
			pr.ProtocolVersion = pv
		}
		if info, ok := result["serverInfo"].(map[string]any); ok {
			if name, ok := info["name"].(string); ok {
				pr.ServerName = name
			}
		}
	}
	return pr, nil
}

func (c *Client) ListTools(ctx context.Context, target ports.MCPTarget) ([]ports.DiscoveredTool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(target))
	defer cancel()
	sessionID, err := c.handshake(ctx, target)
	if err != nil {
		return nil, err
	}
	var out []ports.DiscoveredTool
	cursor := ""
	seenCursor := map[string]bool{}
	for page := 0; page < 100; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		result, _, err := c.call(ctx, target, "tools/list", params, sessionID)
		if err != nil {
			return nil, err
		}
		rawTools, present := result["tools"]
		if !present {
			return nil, fmt.Errorf("mcp_response_invalid: tools/list tanpa field tools")
		}
		list, ok := rawTools.([]any)
		if !ok {
			return nil, fmt.Errorf("mcp_response_invalid: tools bukan array")
		}
		for _, raw := range list {
			m, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("mcp_response_invalid: entri tool bukan object")
			}
			name, _ := m["name"].(string)
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("mcp_response_invalid: tool tanpa nama")
			}
			t := ports.DiscoveredTool{Name: name}
			if d, ok := m["description"].(string); ok {
				t.Description = d
			}
			if s, ok := m["inputSchema"].(map[string]any); ok {
				t.InputSchema = s
			}
			if s, ok := m["outputSchema"].(map[string]any); ok {
				t.OutputSchema = s
			}
			out = append(out, t)
		}
		next, _ := result["nextCursor"].(string)
		if next == "" {
			return out, nil
		}
		if seenCursor[next] {
			return nil, fmt.Errorf("mcp_response_invalid: cursor tools/list berulang")
		}
		seenCursor[next] = true
		cursor = next
	}
	return nil, fmt.Errorf("mcp_response_invalid: tools/list melebihi 100 halaman")
}

func (c *Client) CallTool(ctx context.Context, target ports.MCPTarget, toolName string, arguments map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(target))
	defer cancel()
	sessionID, err := c.handshake(ctx, target)
	if err != nil {
		return nil, err
	}
	if arguments == nil {
		arguments = map[string]any{}
	}
	result, _, err := c.call(ctx, target, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	}, sessionID)
	if err != nil {
		return nil, err
	}
	if isErr, _ := result["isError"].(bool); isErr {
		return nil, fmt.Errorf("mcp_tool_error: %s", extractText(result))
	}
	if structured, ok := result["structuredContent"].(map[string]any); ok && structured != nil {
		return structured, nil
	}
	out := map[string]any{}
	if content, ok := result["content"]; ok {
		out["content"] = content
	}
	if text := extractText(result); text != "" {
		out["text"] = text
	}
	if len(out) == 0 {
		return result, nil
	}
	return out, nil
}

func extractText(result map[string]any) string {
	content, _ := result["content"].([]any)
	var parts []string
	for _, raw := range content {
		m, _ := raw.(map[string]any)
		if m == nil {
			continue
		}
		if txt, ok := m["text"].(string); ok && txt != "" {
			parts = append(parts, txt)
		}
	}
	return strings.Join(parts, "\n")
}

// handshake runs initialize + notifications/initialized and returns the
// session id assigned by the server, if any.
func (c *Client) handshake(ctx context.Context, target ports.MCPTarget) (string, error) {
	_, sessionID, err := c.initialize(ctx, target)
	if err != nil {
		return "", err
	}
	_ = c.notify(ctx, target, "notifications/initialized", sessionID)
	return sessionID, nil
}

func (c *Client) initialize(ctx context.Context, target ports.MCPTarget) (map[string]any, string, error) {
	result, sessionID, err := c.call(ctx, target, "initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "muse-creative-lab", "version": "1.0"},
	}, "")
	return result, sessionID, err
}

func (c *Client) notify(ctx context.Context, target ports.MCPTarget, method, sessionID string) error {
	epURL, addrs, err := resolveTarget(ctx, target)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, epURL.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	c.setHeaders(req, target, sessionID)
	resp, err := c.clientFor(epURL, addrs).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

func (c *Client) call(ctx context.Context, target ports.MCPTarget, method string, params map[string]any, sessionID string) (map[string]any, string, error) {
	epURL, addrs, err := resolveTarget(ctx, target)
	if err != nil {
		return nil, "", err
	}
	payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, epURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	c.setHeaders(req, target, sessionID)
	resp, err := c.clientFor(epURL, addrs).Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, "", fmt.Errorf("%w: %w", ports.ErrMCPTimeout, err)
		}
		return nil, "", fmt.Errorf("mcp_request_failed: %w", err)
	}
	defer resp.Body.Close()
	newSession := resp.Header.Get("Mcp-Session-Id")
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, newSession, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, newSession, fmt.Errorf("mcp_http_%d: %s", resp.StatusCode, truncate(string(raw), 200))
	}
	parsed, ok := parseRPCResponse(raw, resp.Header.Get("Content-Type"))
	if !ok {
		return nil, newSession, fmt.Errorf("mcp_response_invalid: bukan respons JSON-RPC")
	}
	if rpcErr, has := parsed["error"]; has && rpcErr != nil {
		msg := "rpc error"
		if em, ok := rpcErr.(map[string]any); ok {
			if m, ok := em["message"].(string); ok && m != "" {
				msg = m
			}
		}
		return nil, newSession, fmt.Errorf("mcp_rpc_error: %s", truncate(msg, 300))
	}
	if idVal, hasID := parsed["id"]; hasID && !rpcIDMatches(idVal) {
		return nil, newSession, fmt.Errorf("mcp_response_invalid: id respons tidak cocok dengan permintaan")
	}
	result, _ := parsed["result"].(map[string]any)
	if result == nil {
		result = map[string]any{}
	}
	return result, newSession, nil
}

// rpcIDMatches reports whether a JSON-RPC response id echoes the
// numeric request id (1) this client sends.
func rpcIDMatches(v any) bool {
	switch id := v.(type) {
	case float64:
		return id == 1
	case int:
		return id == 1
	case int64:
		return id == 1
	case string:
		return id == "1"
	case json.Number:
		return id.String() == "1"
	}
	return false
}

var errRedirectBlocked = errors.New("mcp_redirect_blocked: redirect tidak diizinkan")

func noRedirectClient(base *http.Client, tr http.RoundTripper) *http.Client {
	c := &http.Client{Transport: tr, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return errRedirectBlocked
	}}
	if base != nil {
		c.Timeout = base.Timeout
	}
	return c
}

func (c *Client) setHeaders(req *http.Request, target ports.MCPTarget, sessionID string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range target.Headers {
		req.Header.Set(k, v)
	}
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
}

// resolveTarget validates scheme and transport, resolves the target
// host exactly once, and applies the egress guard to those addresses.
// The returned addresses are pinned for dialing so a DNS rebinding
// between validation and connection cannot swap in a private target.
func resolveTarget(ctx context.Context, target ports.MCPTarget) (*url.URL, []netip.Addr, error) {
	transport := strings.ToLower(strings.TrimSpace(target.Transport))
	if transport != "" && transport != "streamable_http" && transport != "http" {
		return nil, nil, fmt.Errorf("%w: %s", ErrUnsupportedTransport, target.Transport)
	}
	ep := strings.TrimSpace(target.Endpoint)
	if ep == "" {
		return nil, nil, fmt.Errorf("%w: endpoint kosong", ErrInvalidEndpoint)
	}
	u, err := url.Parse(ep)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		msg := truncate(ep, 80)
		if u != nil {
			msg = truncate(u.Redacted(), 80)
		}
		return nil, nil, fmt.Errorf("%w: %s", ErrInvalidEndpoint, msg)
	}
	host := u.Hostname()
	if !target.AllowPrivate && strings.EqualFold(host, "localhost") {
		return nil, nil, fmt.Errorf("%w: localhost", ErrEgressBlocked)
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, nil, fmt.Errorf("mcp_dns_failed: %w", err)
		}
		for _, r := range resolved {
			if a, ok := netipxFromAddr(r.IP); ok {
				addrs = append(addrs, a)
			}
		}
	}
	if len(addrs) == 0 {
		return nil, nil, fmt.Errorf("mcp_dns_failed: tidak ada alamat untuk %s", host)
	}
	if !target.AllowPrivate {
		for _, a := range addrs {
			if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
				return nil, nil, fmt.Errorf("%w: %s", ErrEgressBlocked, a.String())
			}
		}
	}
	return u, addrs, nil
}

// clientFor returns a client that dials the pinned addresses resolved
// by resolveTarget. An explicitly injected transport (tests) wins.
func (c *Client) clientFor(u *url.URL, addrs []netip.Addr) *http.Client {
	if c.HTTP != nil && c.HTTP.Transport != nil {
		return c.HTTP
	}
	return noRedirectClient(c.HTTP, pinnedTransport(u, addrs))
}

func pinnedTransport(u *url.URL, addrs []netip.Addr) *http.Transport {
	dialer := &net.Dialer{}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil || port == "" {
				if u.Scheme == "https" {
					port = "443"
				} else {
					port = "80"
				}
			}
			var lastErr error
			for _, a := range addrs {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("tidak ada alamat target")
			}
			return nil, lastErr
		},
	}
	if u.Scheme == "https" {
		tr.TLSClientConfig = &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	}
	return tr
}

func netipxFromAddr(ip net.IP) (netip.Addr, bool) {
	return netip.AddrFromSlice(ip)
}

func parseRPCResponse(raw []byte, contentType string) (map[string]any, bool) {
	if strings.Contains(contentType, "text/event-stream") {
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			var m map[string]any
			if err := json.Unmarshal([]byte(data), &m); err == nil && m != nil {
				if _, hasID := m["id"]; hasID {
					return m, true
				}
			}
		}
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		// Some servers stream SSE without a proper content type.
		if strings.Contains(string(raw), "data:") {
			return parseRPCResponse(raw, "text/event-stream")
		}
		return nil, false
	}
	return m, true
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
