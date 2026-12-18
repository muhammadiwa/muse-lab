package egress

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// echoServer counts direct hits: the fail-closed proof is that a dead
// proxy produces errors and this counter stays at zero.
type echoServer struct {
	srv  *httptest.Server
	hits atomic.Int64
}

func newEcho(t *testing.T) *echoServer {
	t.Helper()
	e := &echoServer{}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.hits.Add(1)
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"ip":%q}`, host)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func hostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(rawURL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}

// startConnectProxy runs a real HTTP CONNECT proxy (with optional basic
// auth) that also forwards absolute-URI GETs. It records CONNECTs.
func startConnectProxy(t *testing.T, user, pass string) (addr string, connects *atomic.Int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	connects = &atomic.Int64{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleConnectProxy(conn, user, pass, connects)
		}
	}()
	return ln.Addr().String(), connects
}

func handleConnectProxy(conn net.Conn, user, pass string, connects *atomic.Int64) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if user != "" {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
		if req.Header.Get("Proxy-Authorization") != want {
			fmt.Fprintf(conn, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic\r\nContent-Length: 0\r\n\r\n")
			return
		}
	}
	if req.Method == http.MethodConnect {
		connects.Add(1)
		upstream, err := net.DialTimeout("tcp", req.Host, 5*time.Second)
		if err != nil {
			fmt.Fprintf(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
			return
		}
		defer upstream.Close()
		fmt.Fprintf(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go func() { _, _ = io.Copy(upstream, br) }()
		_, _ = io.Copy(conn, upstream)
		return
	}
	// Absolute-URI forwarding for plain http targets.
	upstream, err := net.DialTimeout("tcp", req.URL.Host, 5*time.Second)
	if err != nil {
		fmt.Fprintf(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		return
	}
	defer upstream.Close()
	req.RequestURI = ""
	req.Header.Del("Proxy-Authorization")
	if err := req.Write(upstream); err != nil {
		return
	}
	_, _ = io.Copy(conn, upstream)
}

// startSocks5Proxy runs a minimal real SOCKS5 server with optional
// user/pass auth. It records the requested target hostnames so tests
// can prove remote DNS (domain address type, not local resolution).
func startSocks5Proxy(t *testing.T, user, pass string) (addr string, targets *atomic.Value) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	targets = &atomic.Value{}
	targets.Store([]string{})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleSocks5(conn, user, pass, targets)
		}
	}()
	return ln.Addr().String(), targets
}

func handleSocks5(conn net.Conn, user, pass string, targets *atomic.Value) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	head := make([]byte, 2)
	if _, err := io.ReadFull(br, head); err != nil || head[0] != 0x05 {
		return
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	if user != "" {
		conn.Write([]byte{0x05, 0x02})
		authHead := make([]byte, 2)
		if _, err := io.ReadFull(br, authHead); err != nil {
			return
		}
		uname := make([]byte, int(authHead[1]))
		if _, err := io.ReadFull(br, uname); err != nil {
			return
		}
		plen := make([]byte, 1)
		if _, err := io.ReadFull(br, plen); err != nil {
			return
		}
		passwd := make([]byte, int(plen[0]))
		if _, err := io.ReadFull(br, passwd); err != nil {
			return
		}
		if string(uname) != user || string(passwd) != pass {
			conn.Write([]byte{0x01, 0x01})
			return
		}
		conn.Write([]byte{0x01, 0x00})
	} else {
		conn.Write([]byte{0x05, 0x00})
	}
	reqHead := make([]byte, 4)
	if _, err := io.ReadFull(br, reqHead); err != nil || reqHead[1] != 0x01 {
		return
	}
	var host string
	switch reqHead[3] {
	case 0x01:
		b := make([]byte, 4)
		io.ReadFull(br, b)
		host = net.IP(b).String()
	case 0x03:
		lb := make([]byte, 1)
		io.ReadFull(br, lb)
		b := make([]byte, int(lb[0]))
		io.ReadFull(br, b)
		host = string(b)
	case 0x04:
		b := make([]byte, 16)
		io.ReadFull(br, b)
		host = net.IP(b).String()
	default:
		return
	}
	portBytes := make([]byte, 2)
	io.ReadFull(br, portBytes)
	port := int(portBytes[0])<<8 | int(portBytes[1])
	targets.Store(append(targets.Load().([]string), fmt.Sprintf("%s:%d", host, port)))
	// The test proxy resolves the domain itself (remote DNS proof);
	// "echo.test" only exists in this mapping, never in local DNS.
	dialHost := host
	if host == "echo.test" {
		dialHost = "127.0.0.1"
	}
	upstream, err := net.DialTimeout("tcp", net.JoinHostPort(dialHost, strconv.Itoa(port)), 5*time.Second)
	if err != nil {
		conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
	go func() { _, _ = io.Copy(upstream, br) }()
	_, _ = io.Copy(conn, upstream)
}

func resolved(scheme, addr, user, pass string) *ports.ResolvedEgress {
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	return &ports.ResolvedEgress{
		Mode: domain.EgressModeProxy, Scheme: scheme,
		Host: host, Port: port, Username: user, Password: pass,
	}
}

func TestTestEgressViaHTTPConnectProxy(t *testing.T) {
	echo := newEcho(t)
	proxyAddr, _ := startConnectProxy(t, "proxyuser", "proxypass")
	res := TestEgress(context.Background(),
		resolved("http", proxyAddr, "proxyuser", "proxypass"), echo.srv.URL+"/ip")
	if !res.OK || res.ExitIP != "127.0.0.1" {
		t.Fatalf("result = %+v, want OK exit 127.0.0.1", res)
	}
	if echo.hits.Load() != 1 {
		t.Fatalf("echo hits = %d, want 1 (via proxy)", echo.hits.Load())
	}
}

func TestTestEgressViaSOCKS5RemoteDNS(t *testing.T) {
	echo := newEcho(t)
	_, echoPort := hostPort(t, echo.srv.URL)
	proxyAddr, targets := startSocks5Proxy(t, "socksuser", "sockspass")
	// echo.test does not resolve locally; only the proxy can map it.
	echoURL := fmt.Sprintf("http://echo.test:%d/ip", echoPort)
	res := TestEgress(context.Background(),
		resolved("socks5", proxyAddr, "socksuser", "sockspass"), echoURL)
	if !res.OK || res.ExitIP != "127.0.0.1" {
		t.Fatalf("result = %+v, want OK via socks5 remote DNS", res)
	}
	got := targets.Load().([]string)
	if len(got) != 1 || !strings.HasPrefix(got[0], "echo.test:") {
		t.Fatalf("proxy saw targets %v, want domain echo.test (remote DNS)", got)
	}
}

func TestEgressFailClosedDeadProxyNoDirectHit(t *testing.T) {
	echo := newEcho(t)
	// Reserve then release a port so nothing listens there.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	ln.Close()

	for _, scheme := range []string{"http", "socks5"} {
		res := TestEgress(context.Background(),
			resolved(scheme, deadAddr, "u", "p"), echo.srv.URL+"/ip")
		if res.OK {
			t.Fatalf("%s: dead proxy reported OK: %+v", scheme, res)
		}
		if !strings.Contains(res.Error, "proxy_unavailable") {
			t.Fatalf("%s: error = %q, want proxy_unavailable", scheme, res.Error)
		}
	}
	if echo.hits.Load() != 0 {
		t.Fatalf("echo hits = %d, want 0: traffic leaked direct", echo.hits.Load())
	}
}

func TestEgressWrongPasswordRejectedNoLeak(t *testing.T) {
	echo := newEcho(t)
	proxyAddr, _ := startConnectProxy(t, "proxyuser", "rightpass")
	res := TestEgress(context.Background(),
		resolved("http", proxyAddr, "proxyuser", "wrongpass"), echo.srv.URL+"/ip")
	if res.OK {
		t.Fatalf("wrong password reported OK: %+v", res)
	}
	if strings.Contains(res.Error, "wrongpass") || strings.Contains(res.Error, "proxyuser") {
		t.Fatalf("error leaks credentials: %q", res.Error)
	}
	socksAddr, _ := startSocks5Proxy(t, "socksuser", "rightpass")
	res = TestEgress(context.Background(),
		resolved("socks5", socksAddr, "socksuser", "wrongpass"), echo.srv.URL+"/ip")
	if res.OK || !strings.Contains(res.Error, "autentikasi proxy ditolak") {
		t.Fatalf("socks wrong password = %+v", res)
	}
	if strings.Contains(res.Error, "wrongpass") {
		t.Fatalf("error leaks password: %q", res.Error)
	}
	if echo.hits.Load() != 0 {
		t.Fatalf("echo hits = %d, want 0", echo.hits.Load())
	}
}

func TestDirectIgnoresEnvironmentProxy(t *testing.T) {
	echo := newEcho(t)
	// A dead env proxy must not affect explicit-direct egress (M8-C
	// ends the old silent HTTP_PROXY behavior).
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	res := TestEgress(context.Background(),
		&ports.ResolvedEgress{Mode: domain.EgressModeDirect}, echo.srv.URL+"/ip")
	if !res.OK {
		t.Fatalf("direct with env proxy set = %+v, want OK", res)
	}
}

func TestDialContextThroughConnectProxy(t *testing.T) {
	echo := newEcho(t)
	echoHost, echoPort := hostPort(t, echo.srv.URL)
	proxyAddr, connects := startConnectProxy(t, "", "")
	conn, err := DialContext(context.Background(),
		resolved("http", proxyAddr, "", ""),
		"tcp", net.JoinHostPort(echoHost, strconv.Itoa(echoPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /ip HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", echoHost)
	body, _ := io.ReadAll(conn)
	if !strings.Contains(string(body), "127.0.0.1") {
		t.Fatalf("response = %q", body)
	}
	if connects.Load() != 1 {
		t.Fatalf("CONNECTs = %d, want 1", connects.Load())
	}
	// Dead proxy dial is ErrProxyUnavailable, never a direct conn.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	_, err = DialContext(context.Background(),
		resolved("socks5", dead, "", ""), "tcp", echo.srv.URL)
	if !errors.Is(err, domain.ErrProxyUnavailable) {
		t.Fatalf("dead socks dial err = %v, want ErrProxyUnavailable", err)
	}
}
