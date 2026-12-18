package httpapi

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// M7 transport hardening: security headers, refresh-token cookie,
// client-IP resolution behind a trusted proxy, and rate limiting for
// the public endpoints (login/register/refresh/webhooks).

// HardeningOptions carries the M7 transport settings from config.
// Zero values keep safe defaults for unit constructions: no trusted
// proxy, cookie Secure auto, and rate limits that only bite in
// staging/production (local/test stay convenient for development and
// e2e; explicit per-minute values always win).
type HardeningOptions struct {
	AppEnv                    string
	TrustProxy                bool
	CookieSecure              string // "", "true", "false"
	RateLimitAuthPerMinute    int
	RateLimitWebhookPerMinute int
	RefreshCookieMaxAge       time.Duration
}

func (o HardeningOptions) authPerMinute() int {
	if o.RateLimitAuthPerMinute > 0 {
		return o.RateLimitAuthPerMinute
	}
	if o.AppEnv == "staging" || o.AppEnv == "production" {
		return 20
	}
	return 600
}

// accountPerMinute limits failed logins / registrations per email.
// An explicit RATE_LIMIT_AUTH_PER_MINUTE applies to both dimensions.
func (o HardeningOptions) accountPerMinute() int {
	if o.RateLimitAuthPerMinute > 0 {
		return o.RateLimitAuthPerMinute
	}
	if o.AppEnv == "staging" || o.AppEnv == "production" {
		return 10
	}
	return 600
}

func (o HardeningOptions) webhookPerMinute() int {
	if o.RateLimitWebhookPerMinute > 0 {
		return o.RateLimitWebhookPerMinute
	}
	if o.AppEnv == "staging" || o.AppEnv == "production" {
		return 60
	}
	return 1200
}

// --- Client IP / scheme ---

// clientIP resolves the rate-limit identity. X-Forwarded-For is only
// honoured when a trusted reverse proxy is configured; otherwise the
// header is client-spoofable and ignored.
func (s *Server) clientIP(r *http.Request) string {
	if s.hardening.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if ip := net.ParseIP(first); ip != nil {
				return ip.String()
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// requestIsHTTPS reports whether the client-facing scheme is HTTPS,
// honouring X-Forwarded-Proto only behind a trusted proxy.
func (s *Server) requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if s.hardening.TrustProxy {
		proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]))
		return proto == "https"
	}
	return false
}

// --- Security headers ---

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		// The API serves JSON only; nothing may be framed or loaded.
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		if s.requestIsHTTPS(r) || s.hardening.AppEnv == "production" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// --- Refresh-token cookie ---
//
// The refresh token travels in an HttpOnly cookie (SameSite=Lax, path
// scoped to the auth endpoints) so page JavaScript never holds the
// long-lived credential. The access token stays a short-lived Bearer
// token. API clients may still pass refresh_token in the JSON body.

const refreshCookieName = "muse_refresh"

func (s *Server) cookieSecure(r *http.Request) bool {
	switch s.hardening.CookieSecure {
	case "true":
		return true
	case "false":
		return false
	default: // auto
		return s.requestIsHTTPS(r) || s.hardening.AppEnv == "production"
	}
}

func (s *Server) setRefreshCookie(w http.ResponseWriter, r *http.Request, token string) {
	maxAge := s.hardening.RefreshCookieMaxAge
	if maxAge <= 0 {
		maxAge = 7 * 24 * time.Hour
	}
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    token,
		Path:     "/api/v1/auth",
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/api/v1/auth",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func refreshTokenFromRequest(r *http.Request, bodyToken string) string {
	if strings.TrimSpace(bodyToken) != "" {
		return bodyToken
	}
	if cookie, err := r.Cookie(refreshCookieName); err == nil {
		return cookie.Value
	}
	return ""
}

// --- Rate limiting ---
//
// Fixed-window counters per key. Public endpoints are limited per IP
// (middleware, counts every attempt) and per account/endpoint (handler
// checks: failed logins per email, registrations per email, webhook
// deliveries per workflow). A 429 carries Retry-After and the standard
// error envelope with code RATE_LIMITED.

type rateWindow struct {
	count   int
	resetAt time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	windows map[string]*rateWindow
	now     func() time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{windows: map[string]*rateWindow{}, now: time.Now}
}

// allow records one attempt for key and reports whether it is within
// limit per minute, plus the retry delay when it is not.
func (l *rateLimiter) allow(key string, limit int) (bool, time.Duration) {
	if limit <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	win, ok := l.windows[key]
	if !ok || now.After(win.resetAt) {
		l.windows[key] = &rateWindow{count: 1, resetAt: now.Add(time.Minute)}
		l.pruneLocked(now)
		return true, 0
	}
	if win.count >= limit {
		return false, win.resetAt.Sub(now)
	}
	win.count++
	return true, 0
}

// peek reports whether key is already at the limit without recording.
func (l *rateLimiter) peek(key string, limit int) (bool, time.Duration) {
	if limit <= 0 {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	win, ok := l.windows[key]
	if !ok || l.now().After(win.resetAt) {
		return false, 0
	}
	if win.count >= limit {
		return true, win.resetAt.Sub(l.now())
	}
	return false, 0
}

// record adds one hit (e.g. a failed login) without checking.
func (l *rateLimiter) record(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	win, ok := l.windows[key]
	if !ok || now.After(win.resetAt) {
		l.windows[key] = &rateWindow{count: 1, resetAt: now.Add(time.Minute)}
		l.pruneLocked(now)
		return
	}
	win.count++
}

// clear resets a key (successful login clears the failure counter).
func (l *rateLimiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.windows, key)
}

func (l *rateLimiter) pruneLocked(now time.Time) {
	if len(l.windows) < 4096 {
		return
	}
	for key, win := range l.windows {
		if now.After(win.resetAt) {
			delete(l.windows, key)
		}
	}
}

func writeRateLimited(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	seconds := int(retryAfter.Seconds()) + 1
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	writeJSON(w, http.StatusTooManyRequests, errorBody{
		Error: APIError{
			Code:    "RATE_LIMITED",
			Message: "Terlalu banyak percobaan. Coba lagi setelah " + strconv.Itoa(seconds) + " detik.",
		},
		RequestID: RequestID(r),
	})
}

// rateLimitIPMiddleware limits one public route group per client IP.
// The route path is part of the key, so webhook limits are also per
// workflow endpoint.
func (s *Server) rateLimitIPMiddleware(name string, perMinute func() int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := name + ":ip:" + s.clientIP(r) + ":" + r.URL.Path
			if ok, retry := s.limiter.allow(key, perMinute()); !ok {
				writeRateLimited(w, r, retry)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
