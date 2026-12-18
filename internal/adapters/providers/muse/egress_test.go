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

// M8-C slice 2: account HTTP traffic (auth-check here; gateway creds,
// quota, profile share the same client) exits through the account's
// proxy, and a dead proxy fails closed with zero direct hits.

func startCountingConnectProxy(t *testing.T) (addr string, connects *atomic.Int64) {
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
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				if req.Method != http.MethodConnect {
					// Absolute-URI forward (plain http target).
					upstream, err := net.DialTimeout("tcp", req.URL.Host, 5*time.Second)
					if err != nil {
						fmt.Fprintf(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
						return
					}
					defer upstream.Close()
					connects.Add(1)
					req.RequestURI = ""
					if err := req.Write(upstream); err != nil {
						return
					}
					_, _ = io.Copy(conn, upstream)
					return
				}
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
			}(conn)
		}
	}()
	return ln.Addr().String(), connects
}

func proxyCallCtx(scheme, addr string) context.Context {
	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	return ports.WithProviderCall(context.Background(), ports.ProviderCall{
		AccountID: uuid.New(),
		Egress: &ports.ResolvedEgress{
			Mode: domain.EgressModeProxy, Scheme: scheme, Host: host, Port: port,
		},
	})
}

func TestAuthCheckThroughProxyAndFailClosed(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true,"email":"akun@example.com"}`)
	}))
	defer srv.Close()
	a := New(WithBaseURL(srv.URL))

	proxyAddr, connects := startCountingConnectProxy(t)
	acc := &domain.MuseAccount{ID: uuid.New(), ProviderKey: ProviderKey}
	ctx := ports.WithProviderCredential(proxyCallCtx("http", proxyAddr), "cookie-x")
	res, err := a.HealthCheckLight(ctx, acc)
	if err != nil || !res.Healthy {
		t.Fatalf("health via proxy = %+v err=%v", res, err)
	}
	if connects.Load() == 0 {
		t.Fatal("proxy saw no traffic: auth-check did not go through it")
	}
	hitsViaProxy := hits.Load()
	if hitsViaProxy == 0 {
		t.Fatal("target saw no request via proxy")
	}

	// Dead proxy: explicit proxy_unavailable, zero additional direct hits.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	ctx = ports.WithProviderCredential(proxyCallCtx("http", dead), "cookie-x")
	res, err = a.HealthCheckLight(ctx, acc)
	if res.Healthy || res.ErrorCode != "proxy_unavailable" {
		t.Fatalf("dead proxy health = %+v, want proxy_unavailable", res)
	}
	if !errors.Is(err, domain.ErrProxyUnavailable) {
		t.Fatalf("dead proxy err = %v, want ErrProxyUnavailable", err)
	}
	if hits.Load() != hitsViaProxy {
		t.Fatalf("target hits grew %d -> %d: traffic leaked direct", hitsViaProxy, hits.Load())
	}

	// Unresolvable egress (vault secret unreadable) also fails closed.
	ctx = ports.WithProviderCredential(ports.WithProviderCall(context.Background(), ports.ProviderCall{
		AccountID: acc.ID,
		EgressErr: domain.ErrProxyUnavailable,
	}), "cookie-x")
	res, err = a.HealthCheckLight(ctx, acc)
	if res.Healthy || res.ErrorCode != "proxy_unavailable" || err == nil {
		t.Fatalf("egress-err health = %+v err=%v", res, err)
	}
	if hits.Load() != hitsViaProxy {
		t.Fatal("egress-err leaked direct traffic")
	}

	// Execute with dead proxy: proxy_unavailable event, no direct hit.
	ctx = ports.WithProviderCredential(proxyCallCtx("socks5", dead), "cookie-x")
	stream, err := a.Execute(ctx, ports.ExecuteRequest{UserPrompt: "halo"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := stream.Next(ctx)
	if err != nil || ev.Kind != "error" || ev.Code != "proxy_unavailable" {
		t.Fatalf("execute dead proxy event = %+v err=%v", ev, err)
	}
	if !strings.Contains(ev.Text, "proxy_unavailable") {
		t.Fatalf("event text = %q", ev.Text)
	}
	if hits.Load() != hitsViaProxy {
		t.Fatal("execute leaked direct traffic")
	}
}

func TestDirectIgnoresEnvProxyInAdapter(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	a := New(WithBaseURL(srv.URL))
	acc := &domain.MuseAccount{ID: uuid.New(), ProviderKey: ProviderKey}
	ctx := ports.WithProviderCredential(context.Background(), "cookie-x")
	res, err := a.HealthCheckLight(ctx, acc)
	if err != nil || !res.Healthy {
		t.Fatalf("direct health with env proxy = %+v err=%v", res, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1 direct", hits.Load())
	}
}
