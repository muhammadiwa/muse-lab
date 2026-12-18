package muse

import (
	"bufio"
	"context"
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

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// M8-C slice 3: the Noise WebSocket dials through the account proxy
// (CONNECT and SOCKS5), the fallback candidate is closed by the same
// proxy, and the approval sentinel fails closed with zero direct hits.

// startWSServer is a minimal RFC6455 server: handshake + one echo read.
func startWSServer(t *testing.T) (addr string, hits *atomic.Int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	hits = &atomic.Int64{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				hits.Add(1)
				br := bufio.NewReader(conn)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				key := req.Header.Get("Sec-WebSocket-Key")
				fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
					wsAcceptKey(key))
				// Hold briefly so the client handshake completes.
				_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
				_, _ = io.Copy(io.Discard, br)
			}(conn)
		}
	}()
	return ln.Addr().String(), hits
}

// startSocks5NoAuth is a minimal SOCKS5 proxy for dial tests.
func startSocks5NoAuth(t *testing.T) (addr string, targets *atomic.Value) {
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
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				head := make([]byte, 2)
				if _, err := io.ReadFull(br, head); err != nil {
					return
				}
				methods := make([]byte, int(head[1]))
				io.ReadFull(br, methods)
				conn.Write([]byte{0x05, 0x00})
				reqHead := make([]byte, 4)
				if _, err := io.ReadFull(br, reqHead); err != nil {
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
				default:
					return
				}
				pb := make([]byte, 2)
				io.ReadFull(br, pb)
				port := int(pb[0])<<8 | int(pb[1])
				targets.Store(append(targets.Load().([]string),
					fmt.Sprintf("%s:%d", host, port)))
				upstream, err := net.DialTimeout("tcp",
					net.JoinHostPort(host, strconv.Itoa(port)), 5*time.Second)
				if err != nil {
					conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
					return
				}
				defer upstream.Close()
				conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
				go func() { _, _ = io.Copy(upstream, br) }()
				_, _ = io.Copy(conn, upstream)
			}(conn)
		}
	}()
	return ln.Addr().String(), targets
}

func TestDialWSViaConnectAndSocks5(t *testing.T) {
	wsAddr, hits := startWSServer(t)
	proxyAddr, connects := startCountingConnectProxy(t)

	host, portStr, _ := net.SplitHostPort(proxyAddr)
	port, _ := strconv.Atoi(portStr)
	viaConnect := &ports.ResolvedEgress{
		Mode: domain.EgressModeProxy, Scheme: "http", Host: host, Port: port,
	}
	ws, err := dialWS(context.Background(), "ws://"+wsAddr+"/v1/noise", 5*time.Second, viaConnect)
	if err != nil {
		t.Fatalf("dialWS via CONNECT: %v", err)
	}
	ws.close()
	if connects.Load() != 1 || hits.Load() != 1 {
		t.Fatalf("connects=%d wsHits=%d, want 1/1", connects.Load(), hits.Load())
	}

	socksAddr, targets := startSocks5NoAuth(t)
	host, portStr, _ = net.SplitHostPort(socksAddr)
	port, _ = strconv.Atoi(portStr)
	viaSocks := &ports.ResolvedEgress{
		Mode: domain.EgressModeProxy, Scheme: "socks5", Host: host, Port: port,
	}
	ws, err = dialWS(context.Background(), "ws://"+wsAddr+"/v1/noise", 5*time.Second, viaSocks)
	if err != nil {
		t.Fatalf("dialWS via SOCKS5: %v", err)
	}
	ws.close()
	if got := targets.Load().([]string); len(got) != 1 || got[0] != wsAddr {
		t.Fatalf("socks targets = %v, want [%s]", got, wsAddr)
	}
	if hits.Load() != 2 {
		t.Fatalf("wsHits=%d, want 2", hits.Load())
	}

	// Dead proxy: explicit error, WS server untouched (no direct dial).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	host, portStr, _ = net.SplitHostPort(dead)
	port, _ = strconv.Atoi(portStr)
	for _, scheme := range []string{"http", "socks5"} {
		deadEgress := &ports.ResolvedEgress{
			Mode: domain.EgressModeProxy, Scheme: scheme, Host: host, Port: port,
		}
		_, err := dialWS(context.Background(), "ws://"+wsAddr+"/v1/noise", 5*time.Second, deadEgress)
		if !errors.Is(err, domain.ErrProxyUnavailable) {
			t.Fatalf("dialWS dead %s proxy err = %v, want ErrProxyUnavailable", scheme, err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("wsHits=%d after dead proxy, want still 2 (no direct leak)", hits.Load())
	}
}

func TestConnectNoiseFallbackClosedByDeadProxy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	// Both candidates (resolved gateway + default) must attempt the
	// proxy and fail there — the error names the proxy, proving the
	// fallback did not go direct.
	ctx := proxyCallCtx("socks5", dead)
	_, err = connectNoise(ctx, GatewayCreds{
		VMID: "vm-1", GatewayURL: "wss://hatch.metaaivm.com", AuthToken: "tok",
	})
	if !errors.Is(err, domain.ErrProxyUnavailable) {
		t.Fatalf("connectNoise dead proxy err = %v, want ErrProxyUnavailable", err)
	}
	if !strings.Contains(err.Error(), dead) {
		t.Fatalf("error should name the proxy %s: %v", dead, err)
	}

	// Unresolvable egress closes connectNoise before any dial.
	ctx = ports.WithProviderCall(context.Background(), ports.ProviderCall{
		AccountID: uuid.New(), EgressErr: domain.ErrProxyUnavailable,
	})
	if _, err := connectNoise(ctx, GatewayCreds{VMID: "vm-1", AuthToken: "tok"}); !errors.Is(err, domain.ErrProxyUnavailable) {
		t.Fatalf("connectNoise egress-err = %v", err)
	}
}

func TestDecideMuseApprovalFailClosed(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	a := New(WithBaseURL(srv.URL))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	ctx := proxyCallCtx("http", dead)
	err = a.DecideMuseApproval(ctx, "cookie-x", "appr-1", "allow_once")
	if !errors.Is(err, domain.ErrProxyUnavailable) {
		t.Fatalf("approval dead proxy err = %v, want ErrProxyUnavailable", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("target hits = %d, want 0: sentinel leaked direct", hits.Load())
	}
}
