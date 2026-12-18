// Package egress implements per-account proxy routing (M8-C):
// HTTP CONNECT and SOCKS5 dialers written against the stdlib only
// (no new dependency), plus the HTTP client builder and the exit-IP
// probe behind the "Uji egress" button.
//
// Fail-closed is the invariant: when an account has a proxy configured,
// every dial goes through it or fails with domain.ErrProxyUnavailable.
// There is no direct fallback, and environment proxies (HTTP_PROXY &
// friends) are never consulted — direct means explicitly direct.
// Target hostnames are resolved by the proxy (CONNECT hostname /
// SOCKS5 domain address), never locally, so DNS cannot leak or land
// in the wrong region.
package egress

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// DefaultTestURL is the exit-IP echo used by the egress probe when
// EGRESS_TEST_URL is not configured. It returns {"ip":"..."}.
const DefaultTestURL = "https://api.ipify.org?format=json"

const dialTimeout = 15 * time.Second

// proxyError wraps a dial failure as ErrProxyUnavailable with a
// user-safe reason. It never includes credentials.
func proxyError(resolved *ports.ResolvedEgress, format string, args ...any) error {
	reason := fmt.Sprintf(format, args...)
	return fmt.Errorf("%w: proxy %s %s: %s",
		domain.ErrProxyUnavailable, resolved.Scheme, resolved.Addr(), reason)
}

// DialContext dials addr (host:port) through the resolved egress.
// Direct (or nil) dials plainly; proxy modes tunnel and fail closed.
func DialContext(ctx context.Context, resolved *ports.ResolvedEgress, network, addr string) (net.Conn, error) {
	if !resolved.IsProxy() {
		d := net.Dialer{Timeout: dialTimeout}
		return d.DialContext(ctx, network, addr)
	}
	switch resolved.Scheme {
	case domain.EgressSchemeHTTP:
		return dialHTTPConnect(ctx, resolved, addr)
	case domain.EgressSchemeSOCKS5:
		return dialSOCKS5(ctx, resolved, addr)
	default:
		return nil, proxyError(resolved, "skema tidak didukung")
	}
}

// dialProxyTCP opens the TCP connection to the proxy itself.
func dialProxyTCP(ctx context.Context, resolved *ports.ResolvedEgress) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", resolved.Addr())
	if err != nil {
		return nil, proxyError(resolved, "tidak dapat dihubungi (%s)", shortNetErr(err))
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	}
	return conn, nil
}

// shortNetErr trims a dial error to its cause without echoing any
// address material beyond what the user configured themselves.
func shortNetErr(err error) string {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "host proxy tidak ditemukan (DNS)"
	}
	if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		return "timeout"
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	if len(msg) > 80 {
		msg = msg[:80]
	}
	return msg
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// dialHTTPConnect tunnels through an HTTP proxy with CONNECT. The
// target hostname is sent as-is: resolution happens at the proxy.
func dialHTTPConnect(ctx context.Context, resolved *ports.ResolvedEgress, addr string) (net.Conn, error) {
	conn, err := dialProxyTCP(ctx, resolved)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", addr, addr)
	if resolved.Username != "" {
		cred := base64.StdEncoding.EncodeToString(
			[]byte(resolved.Username + ":" + resolved.Password))
		fmt.Fprintf(&b, "Proxy-Authorization: Basic %s\r\n", cred)
	}
	b.WriteString("Proxy-Connection: keep-alive\r\n\r\n")
	if _, err := io.WriteString(conn, b.String()); err != nil {
		conn.Close()
		return nil, proxyError(resolved, "gagal mengirim CONNECT (%s)", shortNetErr(err))
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, proxyError(resolved, "tidak ada respons CONNECT (%s)", shortNetErr(err))
	}
	parts := strings.Fields(statusLine)
	if len(parts) < 2 {
		conn.Close()
		return nil, proxyError(resolved, "respons CONNECT tidak valid")
	}
	status, _ := strconv.Atoi(parts[1])
	// Drain headers up to the blank line.
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, proxyError(resolved, "respons CONNECT terputus")
		}
		if strings.TrimRight(line, "\r\n") == "" {
			break
		}
	}
	if status != http.StatusOK {
		conn.Close()
		if status == http.StatusProxyAuthRequired {
			return nil, proxyError(resolved, "autentikasi proxy ditolak (407), periksa username/password")
		}
		return nil, proxyError(resolved, "CONNECT ditolak proxy (HTTP %d)", status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

// dialSOCKS5 tunnels through a SOCKS5 proxy (RFC 1928, username/password
// auth RFC 1929). The target is sent as a domain name so DNS resolves
// at the proxy.
func dialSOCKS5(ctx context.Context, resolved *ports.ResolvedEgress, addr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, proxyError(resolved, "alamat target tidak valid")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, proxyError(resolved, "port target tidak valid")
	}
	conn, err := dialProxyTCP(ctx, resolved)
	if err != nil {
		return nil, err
	}
	fail := func(format string, args ...any) (net.Conn, error) {
		conn.Close()
		return nil, proxyError(resolved, format, args...)
	}

	// Greeting: offer no-auth, plus user/pass when credentials exist.
	methods := []byte{0x00}
	if resolved.Username != "" {
		methods = []byte{0x00, 0x02}
	}
	if _, err := conn.Write(append([]byte{0x05, byte(len(methods))}, methods...)); err != nil {
		return fail("gagal mengirim greeting SOCKS5 (%s)", shortNetErr(err))
	}
	reply := make([]byte, 2)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return fail("tidak ada respons SOCKS5 (%s)", shortNetErr(err))
	}
	if reply[0] != 0x05 {
		return fail("proxy bukan SOCKS5")
	}
	switch reply[1] {
	case 0x00:
		if resolved.Username != "" {
			// Proxy ignored our credentials: it does not require auth.
			// That is the proxy's choice, not a leak — proceed.
		}
	case 0x02:
		if resolved.Username == "" {
			return fail("proxy meminta username/password tetapi tidak ada kredensial tersimpan")
		}
		if len(resolved.Username) > 255 || len(resolved.Password) > 255 {
			return fail("kredensial proxy terlalu panjang")
		}
		auth := []byte{0x01, byte(len(resolved.Username))}
		auth = append(auth, resolved.Username...)
		auth = append(auth, byte(len(resolved.Password)))
		auth = append(auth, resolved.Password...)
		if _, err := conn.Write(auth); err != nil {
			return fail("gagal mengirim autentikasi SOCKS5 (%s)", shortNetErr(err))
		}
		authReply := make([]byte, 2)
		if _, err := io.ReadFull(conn, authReply); err != nil {
			return fail("tidak ada respons autentikasi SOCKS5 (%s)", shortNetErr(err))
		}
		if authReply[1] != 0x00 {
			return fail("autentikasi proxy ditolak, periksa username/password")
		}
	case 0xFF:
		return fail("proxy menolak metode autentikasi yang ditawarkan")
	default:
		return fail("metode autentikasi SOCKS5 tidak didukung (0x%02x)", reply[1])
	}

	// CONNECT request with domain address (remote DNS).
	var req []byte
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append([]byte{0x05, 0x01, 0x00, 0x01}, ip4...)
		} else {
			req = append([]byte{0x05, 0x01, 0x00, 0x04}, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return fail("hostname target terlalu panjang")
		}
		req = append([]byte{0x05, 0x01, 0x00, 0x03, byte(len(host))}, host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return fail("gagal mengirim CONNECT SOCKS5 (%s)", shortNetErr(err))
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil {
		return fail("tidak ada respons CONNECT SOCKS5 (%s)", shortNetErr(err))
	}
	if head[0] != 0x05 {
		return fail("respons SOCKS5 tidak valid")
	}
	if head[1] != 0x00 {
		return fail("CONNECT SOCKS5 ditolak proxy (%s)", socksReplyText(head[1]))
	}
	// Skip the bound address.
	var skip int
	switch head[3] {
	case 0x01:
		skip = 4 + 2
	case 0x04:
		skip = 16 + 2
	case 0x03:
		lenByte := make([]byte, 1)
		if _, err := io.ReadFull(conn, lenByte); err != nil {
			return fail("respons SOCKS5 terputus")
		}
		skip = int(lenByte[0]) + 2
	default:
		return fail("tipe alamat balasan SOCKS5 tidak dikenal")
	}
	if _, err := io.CopyN(io.Discard, conn, int64(skip)); err != nil {
		return fail("respons SOCKS5 terputus")
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

func socksReplyText(code byte) string {
	switch code {
	case 0x01:
		return "kegagalan umum proxy"
	case 0x02:
		return "koneksi tidak diizinkan proxy"
	case 0x03:
		return "jaringan target tidak terjangkau dari proxy"
	case 0x04:
		return "host target tidak terjangkau dari proxy"
	case 0x05:
		return "koneksi ditolak target"
	case 0x06:
		return "TTL kedaluwarsa"
	case 0x07:
		return "perintah tidak didukung proxy"
	case 0x08:
		return "tipe alamat tidak didukung proxy"
	default:
		return fmt.Sprintf("kode balasan %d", code)
	}
}

// bufferedConn preserves bytes the CONNECT handshake reader buffered
// past the header terminator.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// HTTPClient builds an HTTP client whose transport is pinned to the
// resolved egress, cloned from base (nil base = http.DefaultTransport).
// Proxy is always set explicitly — the configured proxy, or nil for
// direct — so HTTP_PROXY-style environment variables never apply.
// For SOCKS5 the dialer tunnels with remote DNS; for HTTP the stdlib
// transport issues CONNECT (https) / absolute-URI (http) itself.
func HTTPClient(resolved *ports.ResolvedEgress, base *http.Transport, timeout time.Duration) *http.Client {
	var tr *http.Transport
	if base != nil {
		tr = base.Clone()
	} else if def, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = def.Clone()
	} else {
		tr = &http.Transport{}
	}
	applyToTransport(tr, resolved)
	return &http.Client{Transport: tr, Timeout: timeout}
}

// applyToTransport pins a cloned transport to the egress.
func applyToTransport(tr *http.Transport, resolved *ports.ResolvedEgress) {
	if !resolved.IsProxy() {
		tr.Proxy = nil // explicit direct: environment proxies never apply
		return
	}
	if resolved.Scheme == domain.EgressSchemeSOCKS5 {
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return DialContext(ctx, resolved, network, addr)
		}
		// TLSClientConfig stays: TLS runs end-to-end over the tunnel.
		return
	}
	proxyURL := resolved.ProxyURL()
	tr.Proxy = http.ProxyURL(proxyURL)
	// The transport dials the proxy itself; make sure no inherited
	// DialContext/DialTLSContext bypasses that.
	tr.DialContext = nil
	tr.DialTLSContext = nil
}

// TestResult is the outcome of one egress probe.
type TestResult struct {
	OK        bool
	Mode      string
	ExitIP    string
	LatencyMs int64
	Error     string
}

// TestEgress really dials out through the resolved egress to an IP-echo
// endpoint and reports the exit IP it observes, or an honest error.
// Fail-closed: a dead proxy yields OK=false, never a direct retry.
func TestEgress(ctx context.Context, resolved *ports.ResolvedEgress, echoURL string) TestResult {
	mode := domain.EgressModeDirect
	if resolved.IsProxy() {
		mode = domain.EgressModeProxy
	}
	if echoURL == "" {
		echoURL = DefaultTestURL
	}
	if _, err := url.Parse(echoURL); err != nil {
		return TestResult{Mode: mode, Error: "URL uji egress tidak valid"}
	}
	client := HTTPClient(resolved, nil, 20*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, echoURL, nil)
	if err != nil {
		return TestResult{Mode: mode, Error: "URL uji egress tidak valid"}
	}
	req.Header.Set("Accept", "application/json")
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return TestResult{Mode: mode, LatencyMs: latency, Error: describeTestError(resolved, err)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TestResult{Mode: mode, LatencyMs: latency,
			Error: fmt.Sprintf("endpoint uji egress menjawab HTTP %d", resp.StatusCode)}
	}
	ip := parseExitIP(body)
	if ip == "" {
		return TestResult{Mode: mode, LatencyMs: latency,
			Error: "endpoint uji egress tidak mengembalikan IP yang dikenali"}
	}
	return TestResult{OK: true, Mode: mode, ExitIP: ip, LatencyMs: latency}
}

// parseExitIP accepts {"ip":"1.2.3.4"} JSON or a bare IP body.
func parseExitIP(body []byte) string {
	var payload struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal(body, &payload) == nil && net.ParseIP(strings.TrimSpace(payload.IP)) != nil {
		return strings.TrimSpace(payload.IP)
	}
	trimmed := strings.TrimSpace(string(body))
	if net.ParseIP(trimmed) != nil {
		return trimmed
	}
	return ""
}

// describeTestError renders a probe failure without leaking credentials
// (url.Error embeds the proxy URL for HTTP proxies, so it is unwrapped
// and only the classified cause is shown).
func describeTestError(resolved *ports.ResolvedEgress, err error) string {
	if errors.Is(err, domain.ErrProxyUnavailable) {
		// Unwrap url.Error so the UI shows the classified cause, not
		// a Go transport prefix like Get "https://...":.
		target := err
		for {
			var urlErr *url.Error
			if errors.As(target, &urlErr) && urlErr.Err != nil {
				target = urlErr.Err
				continue
			}
			break
		}
		return target.Error()
	}
	if resolved.IsProxy() {
		var urlErr *url.Error
		inner := err
		if errors.As(err, &urlErr) {
			inner = urlErr.Err
		}
		msg := inner.Error()
		// Strip anything credential-shaped the transport may echo.
		if resolved.Password != "" {
			msg = strings.ReplaceAll(msg, resolved.Password, "•••")
		}
		if resolved.Username != "" {
			msg = strings.ReplaceAll(msg, resolved.Username, "•••")
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Sprintf("proxy_unavailable: proxy %s %s: %s",
			resolved.Scheme, resolved.Addr(), msg)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return "gagal menghubungi endpoint uji egress: " + shortNetErr(urlErr.Err)
	}
	return "gagal menghubungi endpoint uji egress"
}

// WrapTransportError classifies an HTTP transport failure for a call
// that was routed through a proxy as ErrProxyUnavailable (sanitized:
// no credentials, no proxy URL). Direct calls return err unchanged.
// A target failure reached through a working proxy is reported as a
// proxy-path failure too — the honest statement is that the account's
// egress path failed, and the run must not retry direct.
func WrapTransportError(resolved *ports.ResolvedEgress, err error) error {
	if err == nil || !resolved.IsProxy() {
		return err
	}
	if errors.Is(err, domain.ErrProxyUnavailable) {
		// Unwrap url.Error layers so the message stays clean.
		var target error = err
		for {
			var urlErr *url.Error
			if errors.As(target, &urlErr) && urlErr.Err != nil {
				target = urlErr.Err
				continue
			}
			break
		}
		return target
	}
	var urlErr *url.Error
	inner := err
	if errors.As(err, &urlErr) {
		inner = urlErr.Err
	}
	msg := inner.Error()
	if resolved.Password != "" {
		msg = strings.ReplaceAll(msg, resolved.Password, "•••")
	}
	if resolved.Username != "" {
		msg = strings.ReplaceAll(msg, resolved.Username, "•••")
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return fmt.Errorf("%w: proxy %s %s: %s",
		domain.ErrProxyUnavailable, resolved.Scheme, resolved.Addr(), msg)
}
