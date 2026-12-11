package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      *int           `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

func fakeMCPServer(t *testing.T, sse bool, seenAuth *string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if seenAuth != nil {
			*seenAuth = r.Header.Get("Authorization")
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		w.Header().Set("Mcp-Session-Id", "sess-1")
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			}
		case "tools/list":
			result = map[string]any{"tools": []any{
				map[string]any{
					"name":        "threads_post",
					"description": "Publish thread",
					"inputSchema": map[string]any{
						"type":     "object",
						"required": []any{"text"},
						"properties": map[string]any{
							"text": map[string]any{"type": "string", "maxLength": 500},
						},
					},
				},
			}}
		case "tools/call":
			result = map[string]any{
				"content": []any{map[string]any{"type": "text", "text": "posted"}},
			}
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": -32601, "message": "method not found"},
			})
			return
		}
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			_, _ = w.Write([]byte("event: message\ndata: " + string(payload) + "\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestProbeListCallJSON(t *testing.T) {
	var auth string
	srv := fakeMCPServer(t, false, &auth)
	c := New()
	target := ports.MCPTarget{
		Endpoint: srv.URL + "/mcp", Transport: "streamable_http", TimeoutMs: 5000,
		Headers: map[string]string{"Authorization": "Bearer test-secret"}, AllowPrivate: true,
	}
	pr, err := c.Probe(context.Background(), target)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if pr.ServerName != "fake-mcp" || pr.ProtocolVersion != "2025-03-26" {
		t.Fatalf("unexpected probe result: %+v", pr)
	}
	if auth != "Bearer test-secret" {
		t.Fatalf("auth header not sent, got %q", auth)
	}
	tools, err := c.ListTools(context.Background(), target)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "threads_post" {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	if tools[0].InputSchema == nil {
		t.Fatalf("input schema missing")
	}
	out, err := c.CallTool(context.Background(), target, "threads_post", map[string]any{"text": "halo"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if out["text"] != "posted" {
		t.Fatalf("unexpected call output: %+v", out)
	}
}

func TestCallToolSSE(t *testing.T) {
	srv := fakeMCPServer(t, true, nil)
	c := New()
	target := ports.MCPTarget{Endpoint: srv.URL + "/mcp", Transport: "streamable_http", TimeoutMs: 5000, AllowPrivate: true}
	out, err := c.CallTool(context.Background(), target, "threads_post", map[string]any{"text": "halo"})
	if err != nil {
		t.Fatalf("call sse: %v", err)
	}
	if out["text"] != "posted" {
		t.Fatalf("unexpected sse output: %+v", out)
	}
}

func TestEgressBlocksPrivateWithoutAllow(t *testing.T) {
	srv := fakeMCPServer(t, false, nil)
	c := New()
	target := ports.MCPTarget{Endpoint: srv.URL + "/mcp", Transport: "streamable_http", TimeoutMs: 5000, AllowPrivate: false}
	_, err := c.Probe(context.Background(), target)
	if err == nil || !strings.Contains(err.Error(), "egress_blocked") {
		t.Fatalf("expected egress block, got %v", err)
	}
}

func TestProbeTimeoutSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{}})
	}))
	t.Cleanup(srv.Close)
	c := New()
	target := ports.MCPTarget{Endpoint: srv.URL + "/mcp", Transport: "streamable_http", TimeoutMs: 50, AllowPrivate: true}
	_, err := c.Probe(context.Background(), target)
	if !errors.Is(err, ports.ErrMCPTimeout) {
		t.Fatalf("expected ErrMCPTimeout, got %v", err)
	}
}

func TestUnsupportedTransport(t *testing.T) {
	c := New()
	target := ports.MCPTarget{Endpoint: "https://example.com/mcp", Transport: "stdio", TimeoutMs: 1000}
	_, err := c.Probe(context.Background(), target)
	if err == nil || !strings.Contains(err.Error(), "transport_tidak_didukung") {
		t.Fatalf("expected unsupported transport, got %v", err)
	}
}
