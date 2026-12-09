package muse

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

func TestConnectWithIdentityDiscoveryAndExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/check":
			if r.Header.Get("Cookie") == "session=valid" {
				_, _ = w.Write([]byte(`{"ok":true}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "/":
			if r.Method == http.MethodPost && r.Header.Get("Next-Action") == "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
				_, _ = w.Write([]byte("0:[\"ok\"]\n1:{\"email\":\"real.user@muse.ai\"}\n"))
				return
			}
			_, _ = w.Write([]byte(`<html><script src="/_next/static/chunks/app.js"></script></html>`))
		case "/_next/static/chunks/app.js":
			_, _ = w.Write([]byte(`createServerReference)("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","x","fetchUserProfileAction")`))
		}
	}))
	defer srv.Close()

	adapter := New(WithBaseURL(srv.URL))

	meta, err := adapter.Connect(context.Background(), ports.ConnectInput{
		ProviderKey: ProviderKey,
		Credential:  "session=valid",
	})
	if err != nil {
		t.Fatalf("Connect valid failed: %v", err)
	}
	if meta.DisplayIdentity == nil || *meta.DisplayIdentity != "real.user@muse.ai" {
		t.Fatalf("DisplayIdentity = %v, want real.user@muse.ai", meta.DisplayIdentity)
	}

	_, err = adapter.Connect(context.Background(), ports.ConnectInput{
		ProviderKey: ProviderKey,
		Credential:  "session=bad",
	})
	if !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("Connect bad cookie err = %v, want ErrUnauthenticated", err)
	}
}

func TestHealthCheckRSCSubscriptionAndDynamicActionDiscovery(t *testing.T) {
	freshAction := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/check":
			if r.Header.Get("Cookie") == "session=valid" {
				_, _ = w.Write([]byte(`{"ok":true,"email":"real.user@muse.ai"}`))
				return
			}
			w.WriteHeader(http.StatusForbidden)
		case "/":
			if r.Method == http.MethodPost {
				body, _ := io.ReadAll(r.Body)
				if r.Header.Get("Accept") != "text/x-component" || !strings.Contains(string(body), "includeAgreement") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.Header.Get("Next-Action") != freshAction {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte("0:[\"ok\"]\n1:{\"subscription\":{\"subscriptionType\":\"PAID\",\"tier\":{\"name\":\"Pro\"},\"usage\":{\"state\":\"ACTIVE\",\"percentUsed\":64.4,\"quotaStatus\":\"NORMAL\",\"resetsAt\":1893456000},\"topupBalance\":30,\"topupTotal\":100}}\n"))
				return
			}
			_, _ = w.Write([]byte(`<html><script src="/_next/static/chunks/sub.js"></script></html>`))
		case "/_next/static/chunks/sub.js":
			_, _ = w.Write([]byte(`createServerReference)("` + freshAction + `","x","fetchSubscriptionAction")`))
		}
	}))
	defer srv.Close()

	adapter := New(WithBaseURL(srv.URL))
	acc := &domain.MuseAccount{ProviderKey: ProviderKey, Label: "Utama"}

	ctx := ports.WithProviderCredential(context.Background(), "session=valid")
	res, err := adapter.HealthCheck(ctx, acc)
	if err != nil {
		t.Fatalf("HealthCheck err: %v", err)
	}
	if !res.Healthy || res.QuotaPercent == nil || *res.QuotaPercent != 64 {
		t.Fatalf("unexpected HealthResult: %+v", res)
	}
	if res.QuotaText == nil || *res.QuotaText != "64% terpakai" {
		t.Fatalf("expected pure plan value QuotaText, got %v", res.QuotaText)
	}
	if res.DisplayIdentity == nil || *res.DisplayIdentity != "real.user@muse.ai" {
		t.Fatalf("DisplayIdentity = %v, want real.user@muse.ai", res.DisplayIdentity)
	}
	if res.Detail["plan_label"] != "Pro" || res.Detail["plan_used_percent"] != 64 {
		t.Fatalf("unexpected plan detail: %+v", res.Detail)
	}
	if res.Detail["extra_used_percent"] != 70 {
		t.Fatalf("expected topup extra_used_percent 70, got %+v", res.Detail)
	}
	if res.Detail["resets_at"] != int64(1893456000) || res.Detail["state"] != "ACTIVE" {
		t.Fatalf("unexpected resets/state detail: %+v", res.Detail)
	}

	expiredCtx := ports.WithProviderCredential(context.Background(), "session=expired")
	res2, err := adapter.HealthCheck(expiredCtx, acc)
	if err != nil {
		t.Fatalf("HealthCheck expired err: %v", err)
	}
	if res2.Healthy || res2.ErrorCode != "session_expired" {
		t.Fatalf("expected session_expired, got %+v", res2)
	}
}

func TestFetchProfileSkippedForNonDefaultBaseURL(t *testing.T) {
	a := New()
	a.baseURL = "http://127.0.0.1:1"
	prof := a.FetchProfile(context.Background(), "session=valid")
	if prof.Name != "" || prof.Avatar != "" {
		t.Fatalf("expected empty profile for test server, got %+v", prof)
	}
}

func TestExtractIdentityViewerID(t *testing.T) {
	// Real /api/auth/check payloads carry viewer_id instead of email.
	info := map[string]any{"ok": true, "viewer_id": "1399013473304337", "outcome": "validated"}
	if got := extractIdentity(info); got != "1399013473304337" {
		t.Fatalf("extractIdentity = %q, want viewer_id", got)
	}
	nested := map[string]any{"user": map[string]any{"user_id": "42"}}
	if got := extractIdentity(nested); got != "42" {
		t.Fatalf("extractIdentity nested = %q, want 42", got)
	}
	if got := extractIdentity(map[string]any{"ok": true}); got != "" {
		t.Fatalf("extractIdentity unknown = %q, want empty", got)
	}
}
