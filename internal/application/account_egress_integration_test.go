package application

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// M8-C integration: egress policy + vault credentials, fail-closed
// health, real exit-IP probe through a local proxy, and backup
// payload without proxy credentials. Skipped without TEST_DATABASE_URL.
func TestAccountEgressIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatal(err)
	}
	audit := NewAuditService(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc := NewAccountUseCase(store, store, store, v, mock.New(), audit)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}
	acc, err := svc.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID, UserID: userID, ProviderKey: "mock",
		Credential: "egress-integration-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if acc.Egress.Mode != domain.EgressModeDirect {
		t.Fatalf("new account egress = %+v, want direct", acc.Egress)
	}

	// Local CONNECT proxy with auth + local IP echo.
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		fmt.Fprintf(w, `{"ip":%q}`, host)
	}))
	defer echo.Close()
	proxyAddr := startAuthConnectProxy(t, "egressuser", "egresspass")
	proxyHost, proxyPortStr, _ := net.SplitHostPort(proxyAddr)
	proxyPort, _ := strconv.Atoi(proxyPortStr)

	username, password := "egressuser", "egresspass"
	updated, err := svc.SetEgress(ctx, wsID, userID, acc.ID, EgressInput{
		Mode: "proxy", Scheme: "http", Host: proxyHost, Port: proxyPort,
		Username: &username, Password: &password,
		ExpectedCountry: "ID", Note: "proxy uji lokal",
	})
	if err != nil {
		t.Fatalf("set egress: %v", err)
	}
	if !updated.Egress.IsProxy() || !updated.Egress.HasCredentials() || !updated.Egress.FailClosed {
		t.Fatalf("updated egress = %+v", updated.Egress)
	}

	// The stored policy JSON must not contain the credentials.
	var rawPolicy []byte
	if err := pool.QueryRow(ctx, `SELECT egress_policy FROM muse_accounts WHERE id=$1`, acc.ID).Scan(&rawPolicy); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawPolicy), "egresspass") || strings.Contains(string(rawPolicy), "egressuser") {
		t.Fatalf("egress_policy leaks credentials: %s", rawPolicy)
	}
	// Neither may the vault row hold plaintext.
	var ciphertext []byte
	if err := pool.QueryRow(ctx, `SELECT encrypted_ciphertext FROM secret_references WHERE id=$1`,
		*updated.Egress.SecretRefID).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte("egresspass")) {
		t.Fatal("vault ciphertext contains plaintext password")
	}

	// Real probe through the proxy reports the exit IP.
	svc.SetEgressTestURL(echo.URL + "/ip")
	res, err := svc.TestEgress(ctx, wsID, userID, acc.ID)
	if err != nil {
		t.Fatalf("test egress: %v", err)
	}
	if !res.OK || res.ExitIP != "127.0.0.1" || res.Mode != "proxy" {
		t.Fatalf("test egress = %+v, want OK exit 127.0.0.1 via proxy", res)
	}

	// Health through the working proxy stays connected.
	checked, err := svc.HealthCheck(ctx, wsID, acc.ID)
	if err != nil {
		t.Fatalf("health via proxy: %v", err)
	}
	if checked.ConnectionStatus != domain.ConnConnected {
		t.Fatalf("health via proxy status = %s", checked.ConnectionStatus)
	}

	// Dead proxy: probe fails closed and health degrades (never
	// reconnect_required — the session is not the problem).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if _, err := svc.SetEgress(ctx, wsID, userID, acc.ID, EgressInput{
		Mode: "proxy", Scheme: "socks5", Host: "127.0.0.1", Port: deadPort,
		// nil credentials: keep the stored ones.
	}); err != nil {
		t.Fatalf("set dead egress: %v", err)
	}
	res, err = svc.TestEgress(ctx, wsID, userID, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Error, "proxy_unavailable") {
		t.Fatalf("dead proxy probe = %+v, want fail-closed error", res)
	}
	if strings.Contains(res.Error, "egresspass") {
		t.Fatalf("probe error leaks password: %q", res.Error)
	}
	checked, err = svc.HealthCheck(ctx, wsID, acc.ID)
	if err != nil {
		t.Fatalf("health dead proxy: %v", err)
	}
	if checked.ConnectionStatus != domain.ConnDegraded {
		t.Fatalf("dead proxy health status = %s, want degraded (not reconnect_required)",
			checked.ConnectionStatus)
	}
	if checked.LastHealthError == nil || !strings.Contains(*checked.LastHealthError, "proxy") {
		t.Fatalf("last health error = %v, want proxy named", checked.LastHealthError)
	}

	// Backup payload: egress metadata present, credentials absent.
	opsSvc := NewOpsUseCase(store, nil, svc, nil, audit,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	payload, _, err := opsSvc.buildBackupPayload(ctx, wsID)
	if err != nil {
		t.Fatalf("build backup payload: %v", err)
	}
	raw, _ := json.Marshal(payload)
	if strings.Contains(string(raw), "egresspass") || strings.Contains(string(raw), "egressuser") {
		t.Fatal("backup payload leaks proxy credentials")
	}
	found := false
	for _, ba := range payload.Accounts {
		if ba.Egress != nil && ba.Egress.Mode == "proxy" && ba.HasProxyCredentials {
			found = true
		}
	}
	if !found {
		t.Fatal("backup payload missing egress metadata + has_proxy_credentials")
	}

	// Back to direct revokes the proxy credential.
	if _, err := svc.SetEgress(ctx, wsID, userID, acc.ID, EgressInput{Mode: "direct"}); err != nil {
		t.Fatalf("set direct: %v", err)
	}
	var revokedAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT revoked_at FROM secret_references WHERE id=$1`,
		*updated.Egress.SecretRefID).Scan(&revokedAt); err != nil {
		t.Fatal(err)
	}
	if revokedAt == nil {
		t.Fatal("proxy credential not revoked after switching to direct")
	}
	checked, err = svc.HealthCheck(ctx, wsID, acc.ID)
	if err != nil || checked.ConnectionStatus != domain.ConnConnected {
		t.Fatalf("health after direct = %v %+v", err, checked)
	}
}

// startAuthConnectProxy is a local HTTP proxy requiring basic auth,
// forwarding absolute-URI requests and CONNECT tunnels.
func startAuthConnectProxy(t *testing.T, user, pass string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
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
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
				if req.Header.Get("Proxy-Authorization") != want {
					fmt.Fprintf(conn, "HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n")
					return
				}
				target := req.URL.Host
				if req.Method == http.MethodConnect {
					target = req.Host
				}
				upstream, err := net.DialTimeout("tcp", target, 5*time.Second)
				if err != nil {
					fmt.Fprintf(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
					return
				}
				defer upstream.Close()
				if req.Method == http.MethodConnect {
					fmt.Fprintf(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
					go func() { _, _ = io.Copy(upstream, br) }()
					_, _ = io.Copy(conn, upstream)
					return
				}
				req.RequestURI = ""
				req.Header.Del("Proxy-Authorization")
				if err := req.Write(upstream); err != nil {
					return
				}
				_, _ = io.Copy(conn, upstream)
			}(conn)
		}
	}()
	return ln.Addr().String()
}
