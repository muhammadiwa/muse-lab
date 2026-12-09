package httpapi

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
	"github.com/muse-lab/muse-creative-lab/internal/adapters/security"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type wsEnvelope struct {
	Type     string         `json:"type"`
	Sequence int64          `json:"sequence"`
	Data     map[string]any `json:"data"`
}

func wsHTTPDo(t *testing.T, method, url string, body any, token, workspaceID string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if workspaceID != "" {
		req.Header.Set("X-Workspace-ID", workspaceID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// dialWS performs a raw websocket handshake and returns the HTTP status
// code from the response line. On 101 the buffered reader is positioned
// at the first frame.
func dialWS(t *testing.T, serverURL, path string) (net.Conn, *bufio.Reader, int) {
	t.Helper()
	host := strings.TrimPrefix(serverURL, "http://")
	conn, err := net.DialTimeout("tcp", host, 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, host, key)
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read status line: %v", err)
	}
	parts := strings.Fields(statusLine)
	code := 0
	if len(parts) >= 2 {
		code, _ = strconv.Atoi(parts[1])
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" || line == "\n" {
			break
		}
	}
	return conn, br, code
}

func readWSEnvelopes(t *testing.T, conn net.Conn, br *bufio.Reader) ([]wsEnvelope, []int64) {
	t.Helper()
	ws := &wsConn{conn: conn, br: br}
	var envelopes []wsEnvelope
	var sequences []int64
	for i := 0; i < 200; i++ {
		opcode, payload, err := ws.readFrame()
		if err != nil {
			t.Fatalf("readFrame: %v", err)
		}
		if opcode == wsOpcodeClose {
			break
		}
		if opcode != wsOpcodeText {
			continue
		}
		var env wsEnvelope
		if err := json.Unmarshal(payload, &env); err != nil {
			t.Fatalf("unmarshal envelope %s: %v", payload, err)
		}
		envelopes = append(envelopes, env)
		if _, terminal := env.Data["status"]; terminal {
			break
		}
		sequences = append(sequences, env.Sequence)
	}
	return envelopes, sequences
}

// TestWSRunStreamIntegration covers S401/S402 end to end through the real
// HTTP router: ticket issuance, websocket upgrade, ordered replay from a
// sequence cursor (QA-020), single-use ticket rejection, and refusal for
// runs outside the ticket workspace. Skipped without TEST_DATABASE_URL.
func TestWSRunStreamIntegration(t *testing.T) {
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
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x44}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	audit := application.NewAuditService(store, log)
	tokens := security.NewHMACTokenManager("ep04-ws-test-secret", "muse-lab", time.Hour, 24*time.Hour)
	authSvc := application.NewAuthUseCase(store, security.NewArgon2Hasher(), tokens, audit)
	wsSvc := application.NewWorkspaceUseCase(store, audit)
	accountsSvc := application.NewAccountUseCase(store, store, store, v, mock.New(), audit)
	agentsSvc := application.NewAgentUseCase(store, store, store, v, audit, mock.New())
	runtimeSvc := application.NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	dashSvc := application.NewDashboardUseCase(store, store, store)
	srv := NewServer(authSvc, wsSvc, accountsSvc, agentsSvc, runtimeSvc, dashSvc, tokens, log, func(ctx context.Context) error {
		return pool.Ping(ctx)
	})
	httpServer := httptest.NewServer(srv.Handler(nil))
	defer httpServer.Close()
	base := httpServer.URL + "/api/v1"

	sfx := uuid.NewString()[:8]
	email := "ep04-ws-" + sfx + "@example.com"
	status, _ := wsHTTPDo(t, http.MethodPost, base+"/auth/register", map[string]any{
		"email": email, "password": "ws-pass-12345", "display_name": "EP04 WS",
	}, "", "")
	if status != http.StatusCreated {
		t.Fatalf("register status = %d, want 201", status)
	}
	status, login := wsHTTPDo(t, http.MethodPost, base+"/auth/login", map[string]any{
		"email": email, "password": "ws-pass-12345",
	}, "", "")
	if status != http.StatusOK {
		t.Fatalf("login status = %d, want 200 body=%v", status, login)
	}
	token, _ := login["access_token"].(string)
	userRaw, _ := login["user"].(map[string]any)["id"].(string)
	userID, err := uuid.Parse(userRaw)
	if err != nil {
		t.Fatalf("parse user id %q: %v", userRaw, err)
	}
	status, wsList := wsHTTPDo(t, http.MethodGet, base+"/workspaces", nil, token, "")
	if status != http.StatusOK {
		t.Fatalf("list workspaces status = %d, want 200 body=%v", status, wsList)
	}
	workspaces, _ := wsList["workspaces"].([]any)
	if len(workspaces) == 0 {
		t.Fatalf("no workspace after register")
	}
	wsID, _ := workspaces[0].(map[string]any)["id"].(string)

	agent, err := agentsSvc.Create(ctx, application.CreateAgentInput{
		WorkspaceID: mustUUID(t, wsID), UserID: userID,
		Slug: "ep04-ws-" + sfx, DisplayName: "EP04 WS Agent",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	ver, err := agentsSvc.CreateVersion(ctx, application.CreateVersionInput{
		WorkspaceID: mustUUID(t, wsID), UserID: userID, AgentID: agent.ID,
		PersonaName: "WS Persona", SystemInstruction: "sys", ProviderKey: "mock",
	})
	if err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := agentsSvc.Publish(ctx, mustUUID(t, wsID), userID, agent.ID, ver.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	acc, err := accountsSvc.Connect(ctx, application.ConnectAccountInput{
		WorkspaceID: mustUUID(t, wsID), UserID: userID, ProviderKey: "mock",
		Credential: "ep04-ws-cred-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect mock: %v", err)
	}
	if _, err := accountsSvc.HealthCheck(ctx, mustUUID(t, wsID), acc.ID); err != nil {
		t.Fatalf("health check: %v", err)
	}
	if err := agentsSvc.SetBindings(ctx, mustUUID(t, wsID), userID, agent.ID, []application.BindingInput{
		{AccountID: acc.ID, Role: domain.BindingPrimary},
	}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	_, run, _, err := runtimeSvc.SubmitTask(ctx, application.SubmitTaskInput{
		WorkspaceID: mustUUID(t, wsID), UserID: userID, AgentID: agent.ID,
		Input: map[string]any{"prompt": "stream lewat websocket"},
	})
	if err != nil {
		t.Fatalf("submit task: %v", err)
	}

	issueTicket := func() string {
		st, body := wsHTTPDo(t, http.MethodPost, base+"/ws/ticket", nil, token, wsID)
		if st != http.StatusCreated {
			t.Fatalf("issue ticket status = %d body=%v, want 201", st, body)
		}
		ticket, _ := body["ticket"].(string)
		if ticket == "" {
			t.Fatalf("ticket empty in %v", body)
		}
		return ticket
	}

	// Live tail: connect while queued, then execute; frames must arrive
	// in sequence order followed by the terminal envelope.
	ticket := issueTicket()
	conn, br, code := dialWS(t, httpServer.URL, "/api/v1/ws?ticket="+ticket+"&run_id="+run.ID.String()+"&after=0")
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("ws upgrade status = %d, want 101", code)
	}
	go func() { _, _ = runtimeSvc.ProcessNext(context.Background(), "w-ws-test") }()
	envelopes, sequences := readWSEnvelopes(t, conn, br)
	_ = conn.Close()
	if len(envelopes) == 0 {
		t.Fatalf("no envelopes received")
	}
	last := envelopes[len(envelopes)-1]
	if last.Type != "run.completed" {
		t.Fatalf("last envelope type = %q, want run.completed (%+v)", last.Type, envelopes)
	}
	if len(sequences) == 0 {
		t.Fatalf("no event sequences received")
	}
	for i, seq := range sequences {
		if seq != int64(i+1) {
			t.Fatalf("sequence[%d] = %d, want %d (contiguous from 1)", i, seq, i+1)
		}
	}
	totalEvents := int64(len(sequences))

	// Ticket reuse is rejected.
	_, _, code = dialWS(t, httpServer.URL, "/api/v1/ws?ticket="+ticket+"&run_id="+run.ID.String())
	if code != http.StatusUnauthorized {
		t.Fatalf("reused ticket status = %d, want 401", code)
	}

	// Reconnect with cursor after=2 replays only later events (QA-020).
	ticket2 := issueTicket()
	conn2, br2, code := dialWS(t, httpServer.URL, "/api/v1/ws?ticket="+ticket2+"&run_id="+run.ID.String()+"&after=2")
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("reconnect status = %d, want 101", code)
	}
	_, sequences2 := readWSEnvelopes(t, conn2, br2)
	_ = conn2.Close()
	if len(sequences2) == 0 || sequences2[0] != 3 {
		t.Fatalf("reconnect sequences = %v, want first=3", sequences2)
	}
	if int64(len(sequences2)) != totalEvents-2 {
		t.Fatalf("reconnect count = %d, want %d", len(sequences2), totalEvents-2)
	}

	// Unknown run under a valid ticket fails authorization explicitly.
	ticket3 := issueTicket()
	conn3, _, code := dialWS(t, httpServer.URL, "/api/v1/ws?ticket="+ticket3+"&run_id="+uuid.NewString())
	_ = conn3.Close()
	if code != http.StatusForbidden {
		t.Fatalf("unknown run status = %d, want 403", code)
	}

	// Missing ticket is rejected.
	conn4, _, code := dialWS(t, httpServer.URL, "/api/v1/ws?run_id="+run.ID.String())
	_ = conn4.Close()
	if code != http.StatusUnauthorized {
		t.Fatalf("missing ticket status = %d, want 401", code)
	}
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("parse uuid %q: %v", s, err)
	}
	return id
}
