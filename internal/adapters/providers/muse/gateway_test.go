package muse

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

type gatewayFake struct {
	authStatus   int
	leaseBodies  map[string]int // vmType -> HTTP status; default 200 assigned
	notaryToken  string
	tokenMissing bool
	leaseCalls   atomic.Int32
	tokenCalls   atomic.Int32
}

func (f *gatewayFake) handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("/api/auth/check", func(w http.ResponseWriter, r *http.Request) {
		if f.authStatus != 0 && f.authStatus != http.StatusOK {
			write(w, f.authStatus, map[string]any{"ok": false})
			return
		}
		write(w, http.StatusOK, map[string]any{"ok": true, "viewer_id": "viewer-1"})
	})
	mux.HandleFunc("/api/hatch/vm/wake", func(w http.ResponseWriter, r *http.Request) {
		write(w, http.StatusOK, map[string]any{})
	})
	mux.HandleFunc("/api/hatch/lease-vm", func(w http.ResponseWriter, r *http.Request) {
		f.leaseCalls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		vmType, _ := body["vmType"].(string)
		if st, ok := f.leaseBodies[vmType]; ok && st != http.StatusOK {
			write(w, st, map[string]any{"status": "error"})
			return
		}
		write(w, http.StatusOK, map[string]any{
			"status": "assigned", "gatewayUrl": "wss://gw.example/ws",
			"vmName": "vm-1", "vmId": "id-1",
		})
	})
	mux.HandleFunc("/api/hatch/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls.Add(1)
		body := map[string]any{}
		if !f.tokenMissing {
			body["token"] = "gw-token"
		}
		if f.notaryToken != "" {
			body["notary_token"] = f.notaryToken
		}
		write(w, http.StatusOK, body)
	})
	mux.HandleFunc("/api/hatch/noise-notary-token", func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{}
		if f.notaryToken != "" {
			body["notaryToken"] = f.notaryToken
		}
		write(w, http.StatusOK, body)
	})
	return mux
}

func newGatewayAdapter(t *testing.T, f *gatewayFake) (*Adapter, string) {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return New(WithBaseURL(srv.URL)), srv.URL
}

func TestFetchGatewayCredsReadyAndCached(t *testing.T) {
	f := &gatewayFake{notaryToken: "notary-abc"}
	a, _ := newGatewayAdapter(t, f)
	ctx := context.Background()

	creds, outcome, err := a.FetchGatewayCreds(ctx, "cookie-1")
	if err != nil || outcome != GatewayReady {
		t.Fatalf("outcome = %s err=%v, want ready", outcome, err)
	}
	if creds.VMID != "id-1" || creds.VMName != "vm-1" || creds.GatewayURL != "wss://gw.example/ws" || creds.AuthToken != "gw-token" {
		t.Fatalf("creds = %+v", creds)
	}
	if creds.NotaryToken == nil || *creds.NotaryToken != "notary-abc" || creds.CVM {
		t.Fatalf("notary = %v cvm=%v", creds.NotaryToken, creds.CVM)
	}
	leasesAfterFirst := f.leaseCalls.Load()
	if _, outcome, err := a.FetchGatewayCreds(ctx, "cookie-1"); err != nil || outcome != GatewayReady {
		t.Fatalf("cached outcome = %s err=%v", outcome, err)
	}
	if f.leaseCalls.Load() != leasesAfterFirst {
		t.Fatal("second fetch hit network instead of cache")
	}
	// Different cookie must not share the cache entry.
	if _, _, err := a.FetchGatewayCreds(ctx, "cookie-2"); err != nil {
		t.Fatalf("second cookie: %v", err)
	}
	if f.leaseCalls.Load() <= leasesAfterFirst {
		t.Fatal("different cookie incorrectly served from cache")
	}
}

func TestFetchGatewayCredsOutcomes(t *testing.T) {
	ctx := context.Background()

	t.Run("auth 401 needs auth", func(t *testing.T) {
		a, _ := newGatewayAdapter(t, &gatewayFake{authStatus: http.StatusUnauthorized})
		if _, outcome, _ := a.FetchGatewayCreds(ctx, "c"); outcome != GatewayNeedsAuth {
			t.Fatalf("outcome = %s, want needs_auth", outcome)
		}
	})

	t.Run("lease falls through to hatch_vm", func(t *testing.T) {
		f := &gatewayFake{leaseBodies: map[string]int{"standard": http.StatusInternalServerError}}
		a, _ := newGatewayAdapter(t, f)
		if _, outcome, err := a.FetchGatewayCreds(ctx, "c"); err != nil || outcome != GatewayReady {
			t.Fatalf("outcome = %s err=%v, want ready via hatch_vm", outcome, err)
		}
		if f.leaseCalls.Load() != 2 {
			t.Fatalf("lease calls = %d, want 2", f.leaseCalls.Load())
		}
	})

	t.Run("lease never assigned is retryable", func(t *testing.T) {
		f := &gatewayFake{leaseBodies: map[string]int{"standard": 503, "hatch_vm": 503}}
		a, _ := newGatewayAdapter(t, f)
		if _, outcome, _ := a.FetchGatewayCreds(ctx, "c"); outcome != GatewayRetryable {
			t.Fatalf("outcome = %s, want retryable", outcome)
		}
	})

	t.Run("cvm delegation token unsupported", func(t *testing.T) {
		f := &gatewayFake{notaryToken: "delegation.abc123"}
		a, _ := newGatewayAdapter(t, f)
		creds, outcome, _ := a.FetchGatewayCreds(ctx, "c")
		if outcome != GatewayUnsupportedCVM || !creds.CVM {
			t.Fatalf("outcome = %s cvm=%v, want unsupported_cvm/true", outcome, creds.CVM)
		}
	})

	t.Run("missing token permanent", func(t *testing.T) {
		f := &gatewayFake{tokenMissing: true}
		a, _ := newGatewayAdapter(t, f)
		if _, outcome, _ := a.FetchGatewayCreds(ctx, "c"); outcome != GatewayPermanent {
			t.Fatalf("outcome = %s, want permanent", outcome)
		}
	})
}

func TestCVMMarkers(t *testing.T) {
	if !IsCVMNotaryToken("delegation.xyz") || IsCVMNotaryToken("notary.xyz") || IsCVMNotaryToken("") {
		t.Fatal("IsCVMNotaryToken misclassified")
	}
	if !Msg2Confidential([]byte{0x01, 0x02, 'c', 'o', 'n', 'f', 'i', 'd', 'e', 'n', 't', 'i', 'a', 'l'}) {
		t.Fatal("Msg2Confidential missed marker")
	}
	if Msg2Confidential([]byte("ordinary handshake payload")) {
		t.Fatal("Msg2Confidential false positive")
	}
}

func TestExecuteGatewayGates(t *testing.T) {
	ctx := context.Background()

	nextCode := func(t *testing.T, a *Adapter, withCred bool) string {
		t.Helper()
		c := ctx
		if withCred {
			c = ports.WithProviderCredential(c, "cookie-x")
		}
		stream, err := a.Execute(c, ports.ExecuteRequest{UserPrompt: "halo"})
		if err != nil {
			t.Fatalf("Execute err = %v, want stream", err)
		}
		ev, err := stream.Next(c)
		if err != nil {
			t.Fatalf("Next err = %v", err)
		}
		if ev.Kind != "error" {
			t.Fatalf("event kind = %s, want error", ev.Kind)
		}
		return ev.Code
	}

	aNoCred, _ := newGatewayAdapter(t, &gatewayFake{})
	if code := nextCode(t, aNoCred, false); code != "missing_credential" {
		t.Fatalf("no-cred code = %s", code)
	}

	aCVM, _ := newGatewayAdapter(t, &gatewayFake{notaryToken: "delegation.zzz"})
	if code := nextCode(t, aCVM, true); code != "unsupported_cvm" {
		t.Fatalf("cvm code = %s, want unsupported_cvm", code)
	}

	aReady, _ := newGatewayAdapter(t, &gatewayFake{notaryToken: "notary-ok"})
	// Ready creds proceed to the Noise dial, which cannot resolve the
	// fake gateway host in tests: honest transient transport failure.
	if code := nextCode(t, aReady, true); code != "provider_unavailable" {
		t.Fatalf("ready code = %s, want provider_unavailable (dial fails in fake env)", code)
	}

	aRetry, _ := newGatewayAdapter(t, &gatewayFake{leaseBodies: map[string]int{"standard": 503, "hatch_vm": 503}})
	if code := nextCode(t, aRetry, true); code != "provider_unavailable" {
		t.Fatalf("retryable code = %s, want provider_unavailable (transient marker)", code)
	}

	// S705 kill switch: ready creds but execution disabled.
	fOff := &gatewayFake{notaryToken: "notary-ok"}
	srvOff := httptest.NewServer(fOff.handler())
	defer srvOff.Close()
	aOff := New(WithBaseURL(srvOff.URL), WithNoiseEnabled(false))
	if code := nextCode(t, aOff, true); code != "noise_disabled" {
		t.Fatalf("kill-switch code = %s, want noise_disabled", code)
	}
}
