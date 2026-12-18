package muse

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/config"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Live probes (EP-07 S702 gate). Gated by MUSE_LIVE_GATEWAY_PROBE=1
// because they talk to the real muse.ai hatch endpoints with a
// connected account's session cookie (wake/lease/chat are real side
// effects on that account, authorized by the workspace owner). They
// log classification booleans and the assistant's reply text only —
// never the cookie, gateway token, or notary token.

func liveEnabled(t *testing.T) bool {
	t.Helper()
	if os.Getenv("MUSE_LIVE_GATEWAY_PROBE") != "1" {
		t.Skip("set MUSE_LIVE_GATEWAY_PROBE=1 to run live gateway probes")
	}
	return true
}

func firstConnectedCookie(t *testing.T) (string, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL/DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	store := postgres.NewStore(pool)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	masterKey, err := cfg.MasterKey()
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	env, err := vault.NewEnvelope(masterKey)
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	rows, err := pool.Query(ctx, `
		SELECT label, secret_ref_id::text
		FROM muse_accounts
		WHERE provider_key='muse' AND connection_status='connected'
		  AND secret_ref_id IS NOT NULL AND archived_at IS NULL
		ORDER BY created_at ASC LIMIT 5`)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	defer rows.Close()
	type candidate struct{ label, secretRefID string }
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.label, &c.secretRefID); err != nil {
			t.Fatalf("scan account: %v", err)
		}
		candidates = append(candidates, c)
	}
	if len(candidates) == 0 {
		t.Skip("no connected muse account with a secret reference")
	}
	for _, c := range candidates {
		refID, perr := uuid.Parse(c.secretRefID)
		if perr != nil {
			t.Fatalf("parse secret ref id: %v", perr)
		}
		secret, err := store.GetSecretRef(ctx, refID)
		if err != nil {
			t.Logf("account %q: secret ref unavailable (%v), trying next", c.label, err)
			continue
		}
		plain, err := env.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
		if err != nil {
			t.Logf("account %q: credential decrypt failed, trying next", c.label)
			continue
		}
		return c.label, string(plain)
	}
	t.Skip("no decryptable connected muse account")
	return "", ""
}

func TestLiveGatewayProbe(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	creds, outcome, ferr := adapter.FetchGatewayCreds(ctx, cookie)
	t.Logf("PROBE account=%q outcome=%s cvm=%v has_gateway=%v has_auth_token=%v has_notary=%v has_vm=%v err=%v",
		label, outcome, creds.CVM,
		creds.GatewayURL != "", creds.AuthToken != "",
		creds.NotaryToken != nil, creds.VMID != "", ferr)
	if outcome != GatewayReady && outcome != GatewayUnsupportedCVM &&
		outcome != GatewayNeedsAuth && outcome != GatewayPermanent {
		t.Fatalf("probe did not reach a definitive classification: %s (err=%v)", outcome, ferr)
	}
}

// TestLiveNoiseDebug stages through dial + handshake with logging at
// each step to localize transport failures. Logs URL host/path and
// message lengths only — never tokens.
func TestLiveNoiseDebug(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	creds, outcome, _ := adapter.FetchGatewayCreds(ctx, cookie)
	t.Logf("creds outcome=%s cvm=%v gateway_present=%v", outcome, creds.CVM, creds.GatewayURL != "")
	if outcome != GatewayReady {
		t.Skipf("creds not ready: %s", outcome)
	}
	resolved := resolveNoiseWSURL(creds.GatewayURL)
	u, _ := url.Parse(resolved)
	t.Logf("resolved ws: scheme=%s host=%s path=%s (account %q)", u.Scheme, u.Host, u.Path, label)

	ws, err := dialWS(ctx, resolved, noiseDialTimeout, &ports.ResolvedEgress{Mode: domain.EgressModeDirect})
	if err != nil {
		t.Fatalf("dial resolved: %v", err)
	}
	t.Log("dial resolved OK")
	initiator, err := newNoiseInitiator()
	if err != nil {
		t.Fatalf("initiator: %v", err)
	}
	msg1, err := initiator.writeMsg1()
	if err != nil {
		t.Fatalf("msg1: %v", err)
	}
	if err := ws.writeBinary(msg1); err != nil {
		t.Fatalf("write msg1: %v", err)
	}
	t.Logf("msg1 written len=%d", len(msg1))
	ws.setReadDeadline(time.Now().Add(noiseMsg2Timeout))
	msg2, err := ws.readMessage()
	if err != nil {
		t.Fatalf("read msg2: %v", err)
	}
	t.Logf("msg2 received len=%d", len(msg2))
	payload2, err := initiator.readMsg2(msg2)
	if err != nil {
		t.Fatalf("readMsg2 decrypt: %v", err)
	}
	t.Logf("msg2 decrypted payload_len=%d confidential=%v", len(payload2), Msg2Confidential(payload2))
	msg3, err := initiator.writeMsg3()
	if err != nil {
		t.Fatalf("msg3: %v", err)
	}
	if err := ws.writeBinary(msg3); err != nil {
		t.Fatalf("write msg3: %v", err)
	}
	if err := initiator.intoTransportMode(); err != nil {
		t.Fatalf("transport mode: %v", err)
	}
	t.Log("handshake complete, transport mode entered")
	ws.close()
}

// TestLiveNoiseDefaultDebug tries the default gateway host with the
// leased VM credentials (the resolvable path from a plain server).
func TestLiveNoiseDefaultDebug(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	creds, outcome, _ := adapter.FetchGatewayCreds(ctx, cookie)
	if outcome != GatewayReady {
		t.Skipf("creds not ready: %s", outcome)
	}
	u, _ := url.Parse(defaultNoiseWS)
	q := u.Query()
	q.Set("vm_id", creds.VMID)
	q.Set("auth_token", creds.AuthToken)
	if creds.NotaryToken != nil {
		q.Set("notary_token", *creds.NotaryToken)
	}
	q.Set("app_id", "hatch-web")
	q.Set("request_id", uuid.NewString())
	u.RawQuery = q.Encode()
	t.Logf("dial default host=%s vm_present=%v (account %q)", u.Host, creds.VMID != "", label)
	ws, err := dialWS(ctx, u.String(), noiseDialTimeout, &ports.ResolvedEgress{Mode: domain.EgressModeDirect})
	if err != nil {
		t.Fatalf("dial default: %v", err)
	}
	t.Log("dial default OK")
	initiator, err := newNoiseInitiator()
	if err != nil {
		t.Fatalf("initiator: %v", err)
	}
	msg1, _ := initiator.writeMsg1()
	if err := ws.writeBinary(msg1); err != nil {
		t.Fatalf("write msg1: %v", err)
	}
	ws.setReadDeadline(time.Now().Add(noiseMsg2Timeout))
	msg2, err := ws.readMessage()
	if err != nil {
		t.Fatalf("read msg2: %v", err)
	}
	t.Logf("msg2 received len=%d", len(msg2))
	payload2, err := initiator.readMsg2(msg2)
	if err != nil {
		t.Fatalf("readMsg2 decrypt: %v", err)
	}
	t.Logf("msg2 decrypted payload_len=%d confidential=%v", len(payload2), Msg2Confidential(payload2))
	msg3, _ := initiator.writeMsg3()
	if err := ws.writeBinary(msg3); err != nil {
		t.Fatalf("write msg3: %v", err)
	}
	if err := initiator.intoTransportMode(); err != nil {
		t.Fatalf("transport: %v", err)
	}
	t.Log("handshake complete on default host")
	ws.close()
}

// TestLiveTransportDebug sends subscribe + chat frames after a
// default-host handshake and logs the first transport reads.
func TestLiveTransportDebug(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	creds, outcome, _ := adapter.FetchGatewayCreds(ctx, cookie)
	if outcome != GatewayReady {
		t.Skipf("creds not ready: %s", outcome)
	}
	u, _ := url.Parse(defaultNoiseWS)
	q := u.Query()
	q.Set("vm_id", creds.VMID)
	q.Set("auth_token", creds.AuthToken)
	if creds.NotaryToken != nil {
		q.Set("notary_token", *creds.NotaryToken)
	}
	q.Set("app_id", "hatch-web")
	q.Set("request_id", uuid.NewString())
	u.RawQuery = q.Encode()
	ws, err := dialWS(ctx, u.String(), noiseDialTimeout, &ports.ResolvedEgress{Mode: domain.EgressModeDirect})
	if err != nil {
		t.Fatalf("dial default: %v", err)
	}
	conn, err := handshakeNoise(ctx, ws)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	t.Logf("handshake ok (account %q), sending subscribe", label)
	subBody, _ := json.Marshal(map[string]any{"delta_stream": true})
	if err := conn.sendRequest(1, serviceDaemon, "POST", "/chat/subscribe", subBody); err != nil {
		t.Fatalf("send subscribe: %v", err)
	}
	t.Log("subscribe written")
	chatBody, _ := json.Marshal(map[string]any{
		"items":        []any{map[string]any{"type": "text", "text": "Reply with exactly this word and nothing else: EP07OK"}},
		"node_id":      uuid.NewString(),
		"capabilities": []string{"delta_stream"},
	})
	sid := conn.allocStreamID()
	if err := conn.sendRequest(sid, serviceDaemon, "POST", "/chat/stream", chatBody); err != nil {
		t.Fatalf("send chat: %v", err)
	}
	t.Logf("chat written stream_id=%d, reading events", sid)
	if os.Getenv("NOISE_FETCH_PROBE") == "1" {
		start := time.Now()
		found := conn.fetchPendingApproval()
		t.Logf("fetchPendingApproval=%v dur=%s sub_lines_buffered=%d", found, time.Since(start), len(conn.subLines))
		for len(conn.subLines) > 0 {
			line := conn.subLines[0]
			conn.subLines = conn.subLines[1:]
			if len(line) > 160 {
				line = line[:160]
			}
			t.Logf("buffered sub line: %s", line)
		}
	}
	for i := 0; i < 40; i++ {
		ev, err := conn.readNextEvent(8 * time.Second)
		if err != nil {
			t.Fatalf("readNextEvent[%d]: %v", i, err)
		}
		t.Logf("event[%d] kind=%d stream=%d status=%d body_len=%d end=%v code=%d reason=%q",
			i, ev.kind, ev.streamID, ev.status, len(ev.body), ev.endBody, ev.code, ev.reason)
		if ev.kind == evBodyChunk || ev.kind == evResponse {
			conn.pushSubBytes(ev.body)
			for len(conn.subLines) > 0 {
				line := conn.subLines[0]
				conn.subLines = conn.subLines[1:]
				if len(line) > 220 {
					line = line[:220]
				}
				t.Logf("sub line: %s", line)
			}
		}
		if ev.kind == evResponse && ev.streamID == sid {
			t.Logf("chat response status=%d end=%v", ev.status, ev.endBody)
		}
	}
	ws.close()
}

// TestLiveThreadResumeProbe explores whether the gateway chat protocol
// supports resuming a conversation across streams: it plants a code in
// stream A, then asks for it in stream B on a fresh connection under
// three continuation hypotheses (control: fresh node_id; same node_id;
// captured conversation id echoed back). It logs payload shapes and
// replies only — never credentials. Exploratory: passes when the
// streams complete; the recall lines are the evidence.
func TestLiveThreadResumeProbe(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Second)
	defer cancel()
	creds, outcome, ferr := adapter.FetchGatewayCreds(ctx, cookie)
	if outcome != GatewayReady {
		t.Skipf("creds not ready: %s (err=%v) account=%q", outcome, ferr, label)
	}
	code := "7311"

	runStream := func(name, prompt string, mutate func(body map[string]any)) (reply string, idFields map[string]string) {
		conn, err := connectNoise(ctx, creds)
		if err != nil {
			t.Fatalf("%s: connect: %v", name, err)
		}
		defer conn.close()
		subBody, _ := json.Marshal(map[string]any{"delta_stream": true})
		if err := conn.sendRequest(1, serviceDaemon, "POST", "/chat/subscribe", subBody); err != nil {
			t.Fatalf("%s: subscribe: %v", name, err)
		}
		body := map[string]any{
			"items":        []any{map[string]any{"type": "text", "text": prompt}},
			"node_id":      uuid.NewString(),
			"capabilities": []string{"delta_stream"},
		}
		if mutate != nil {
			mutate(body)
		}
		nodeID, _ := body["node_id"].(string)
		sid := conn.allocStreamID()
		if err := conn.sendRequest(sid, serviceDaemon, "POST", "/chat/stream", mustJSON(body)); err != nil {
			t.Fatalf("%s: stream: %v", name, err)
		}
		idFields = map[string]string{}
		var sb strings.Builder
		deadline := time.Now().Add(120 * time.Second)
		sawDone := false
		doneAt := time.Time{}
		for time.Now().Before(deadline) {
			if sawDone && time.Since(doneAt) > 3*time.Second {
				break
			}
			if len(conn.subLines) > 0 {
				line := conn.subLines[0]
				conn.subLines = conn.subLines[1:]
				var ev map[string]any
				if json.Unmarshal([]byte(line), &ev) != nil {
					continue
				}
				evName, _ := ev["event"].(string)
				payload, _ := ev["payload"].(map[string]any)
				if payload != nil {
					for k, v := range payload {
						lk := strings.ToLower(k)
						if strings.Contains(lk, "id") {
							if sv, ok := v.(string); ok && sv != "" {
								short := sv
								if len(short) > 12 {
									short = short[:12]
								}
								idFields[k] = sv
								t.Logf("PROBE %s node=%s ev=%s idfield %s=%s...", name, nodeID[:8], evName, k, short)
							}
						}
					}
					if evName == "delta.message_done" {
						if tr, ok := payload["transcript"].(map[string]any); ok {
							if msgs, ok := tr["messages"].([]any); ok && len(msgs) > 0 {
								if m0, ok := msgs[0].(map[string]any); ok {
									mk := make([]string, 0, len(m0))
									for k := range m0 {
										mk = append(mk, k)
									}
									t.Logf("PROBE %s transcript message keys=%v", name, mk)
								}
							}
						}
					}
				}
				switch evName {
				case "delta.text_append":
					if payload != nil {
						if tx, ok := payload["text"].(string); ok {
							sb.WriteString(tx)
						}
					}
				case "delta.message_done":
					sawDone = true
					doneAt = time.Now()
				case "agent.status":
					if payload != nil {
						st, _ := payload["status"].(string)
						if (st == "idle" || st == "completed") && sawDone {
							doneAt = time.Now().Add(-2 * time.Second)
						}
					}
				}
				continue
			}
			ev, err := conn.readNextEvent(2500 * time.Millisecond)
			if err != nil {
				if sawDone {
					break
				}
				continue
			}
			switch ev.kind {
			case evResponse, evBodyChunk:
				conn.pushSubBytes(ev.body)
			}
		}
		t.Logf("PROBE %s node=%s reply=%q idfields=%v", name, nodeID[:8], sb.String(), idFields)
		return sb.String(), idFields
	}

	probeNode := ""
	var captured map[string]string
	runStream("A-plant", "Ingat kata sandi berikut: "+code+". Balas hanya OK.", func(b map[string]any) {
		probeNode = b["node_id"].(string)
	})
	_, captured = runStream("A2-plant-repeat", "Ingat kata sandi berikut: "+code+". Balas hanya OK.", func(b map[string]any) {
		probeNode = b["node_id"].(string)
	})
	_ = captured
	ask := "Apa kata sandi yang tadi saya sebutkan? Balas hanya angkanya."
	runStream("B1-control-fresh-node", ask, nil)
	runStream("B2-same-node", ask, func(b map[string]any) {
		if probeNode != "" {
			b["node_id"] = probeNode
		}
	})
	for _, field := range []string{"conversation_id", "session_id", "chat_id", "thread_id"} {
		v := captured[field]
		if v == "" {
			continue
		}
		f := field
		runStream("B3-echo-"+f, ask, func(b map[string]any) {
			b[f] = v
		})
		break
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestLiveChatProbe(t *testing.T) {
	if !liveEnabled(t) {
		return
	}
	label, cookie := firstConnectedCookie(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	execCtx := ports.WithProviderCredential(ctx, cookie)
	stream, err := adapter.Execute(execCtx, ports.ExecuteRequest{
		UserPrompt:     "Reply with exactly this word and nothing else: EP07OK",
		TimeoutSeconds: 240,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var sb strings.Builder
	for i := 0; i < 10000; i++ {
		ev, err := stream.Next(execCtx)
		if err != nil {
			t.Fatalf("stream ended early after %d chars: %v (text so far %q)", sb.Len(), err, sb.String())
		}
		switch ev.Kind {
		case "token":
			sb.WriteString(ev.Text)
		case "error":
			t.Fatalf("stream error code=%s account=%q text so far %q", ev.Code, label, sb.String())
		case "done":
			t.Logf("CHAT account=%q reply_len=%d reply=%q", label, sb.Len(), sb.String())
			if sb.Len() == 0 {
				t.Fatal("done with empty reply text")
			}
			return
		}
	}
	t.Fatal("stream iteration cap exceeded")
}
