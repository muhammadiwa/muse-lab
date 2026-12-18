package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func hardeningServer(opts HardeningOptions) *Server {
	s := &Server{limiter: newRateLimiter()}
	s.SetHardening(opts)
	return s
}

func TestRateLimiterWindow(t *testing.T) {
	l := newRateLimiter()
	now := time.Unix(1_700_000_000, 0)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if ok, _ := l.allow("k", 3); !ok {
			t.Fatalf("attempt %d blocked early", i+1)
		}
	}
	ok, retry := l.allow("k", 3)
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("4th attempt ok=%v retry=%v, want blocked with retry<=1m", ok, retry)
	}
	if blocked, _ := l.peek("k", 3); !blocked {
		t.Fatal("peek should report blocked at limit")
	}
	now = now.Add(61 * time.Second)
	if ok, _ := l.allow("k", 3); !ok {
		t.Fatal("attempt after window reset blocked")
	}
	l.record("fail")
	l.record("fail")
	if blocked, _ := l.peek("fail", 2); !blocked {
		t.Fatal("recorded failures should block at limit")
	}
	l.clear("fail")
	if blocked, _ := l.peek("fail", 2); blocked {
		t.Fatal("clear should reset the failure counter")
	}
}

func TestRateLimitIPMiddleware429(t *testing.T) {
	s := hardeningServer(HardeningOptions{AppEnv: "production", RateLimitAuthPerMinute: 2})
	handler := s.rateLimitIPMiddleware("auth", s.hardening.authPerMinute)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	for i := 1; i <= 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = "203.0.113.7:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if i <= 2 && rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i, rec.Code)
		}
		if i == 3 {
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("request 3 status = %d, want 429", rec.Code)
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("429 without Retry-After")
			}
			if !strings.Contains(rec.Body.String(), "RATE_LIMITED") {
				t.Fatalf("429 body = %s, want RATE_LIMITED envelope", rec.Body.String())
			}
		}
	}
	// A different IP has its own budget.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "203.0.113.8:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("other IP status = %d, want 200", rec.Code)
	}
	// Webhook path keying: another workflow endpoint is independent.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/hooks/workflows/abc", nil)
	req.RemoteAddr = "203.0.113.7:1234"
	rec = httptest.NewRecorder()
	s.rateLimitIPMiddleware("webhook", func() int { return 2 })(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) })).ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("webhook other endpoint status = %d, want 202", rec.Code)
	}
}

func TestClientIPTrustProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.2:9999"
	req.Header.Set("X-Forwarded-For", "198.51.100.9, 10.0.0.1")
	untrusted := hardeningServer(HardeningOptions{})
	if got := untrusted.clientIP(req); got != "10.0.0.2" {
		t.Fatalf("untrusted clientIP = %s, want RemoteAddr (XFF spoofable)", got)
	}
	trusted := hardeningServer(HardeningOptions{TrustProxy: true})
	if got := trusted.clientIP(req); got != "198.51.100.9" {
		t.Fatalf("trusted clientIP = %s, want first XFF hop", got)
	}
}

func TestSecurityHeadersAndCookie(t *testing.T) {
	s := hardeningServer(HardeningOptions{AppEnv: "production", TrustProxy: true})
	handler := s.securityHeadersMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			s.setRefreshCookie(w, r, "refresh-token-value")
			w.WriteHeader(http.StatusOK)
		}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	for header, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "no-referrer",
		"Cache-Control":             "no-store",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %q, want frame-ancestors 'none'", csp)
	}
	cookie := rec.Header().Get("Set-Cookie")
	for _, want := range []string{"muse_refresh=", "HttpOnly", "Secure", "SameSite=Lax", "Path=/api/v1/auth"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("Set-Cookie %q missing %q", cookie, want)
		}
	}
	// Local HTTP dev: no Secure flag (browser would drop the cookie),
	// no HSTS.
	local := hardeningServer(HardeningOptions{AppEnv: "local"})
	rec = httptest.NewRecorder()
	local.securityHeadersMiddleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			local.setRefreshCookie(w, r, "refresh-token-value")
		})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil))
	if strings.Contains(rec.Header().Get("Set-Cookie"), "Secure") {
		t.Errorf("local cookie must not be Secure: %s", rec.Header().Get("Set-Cookie"))
	}
	if rec.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS sent over plain local HTTP")
	}
}

func TestRateLimitDefaultsByEnv(t *testing.T) {
	prod := HardeningOptions{AppEnv: "production"}
	if prod.authPerMinute() != 20 || prod.accountPerMinute() != 10 || prod.webhookPerMinute() != 60 {
		t.Fatalf("production defaults auth=%d account=%d webhook=%d, want 20/10/60",
			prod.authPerMinute(), prod.accountPerMinute(), prod.webhookPerMinute())
	}
	local := HardeningOptions{AppEnv: "local"}
	if local.authPerMinute() < 600 || local.webhookPerMinute() < 600 {
		t.Fatal("local defaults must stay convenient for dev/e2e")
	}
	explicit := HardeningOptions{AppEnv: "local", RateLimitAuthPerMinute: 3}
	if explicit.authPerMinute() != 3 || explicit.accountPerMinute() != 3 {
		t.Fatal("explicit limit must win in every env")
	}
}
