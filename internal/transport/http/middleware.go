package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

type ctxKey string

const (
	ctxRequestID ctxKey = "request_id"
	ctxUserID    ctxKey = "user_id"
)

// RequestID returns the request id from context.
func RequestID(r *http.Request) string {
	if v, ok := r.Context().Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

// UserID returns the authenticated user id from context.
func UserID(ctx context.Context) (uuid.UUID, bool) {
	v, ok := ctx.Value(ctxUserID).(uuid.UUID)
	return v, ok
}

func withRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxRequestID, id)
}

func withUserID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, ctxUserID, id)
}

// requestIDMiddleware injects a request id (from client X-Request-ID or a new
// UUID) and records it on the response header.
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 128 {
			id = uuid.NewString()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(withRequestID(r.Context(), id)))
	})
}

// loggerMiddleware emits a structured log line per request (no bodies/secret).
func loggerMiddleware(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"request_id", RequestID(r),
				"remote", r.RemoteAddr,
			)
			next.ServeHTTP(w, r)
		})
	}
}

// recovererMiddleware catches panics and returns 500 without leaking internals.
func recovererMiddleware(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered", "err", rec, "request_id", RequestID(r))
					writeError(w, r, errInternal())
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// corsMiddleware enforces the exact allowlisted origins.
func corsMiddleware(origins []string) func(http.Handler) http.Handler {
	allowed := map[string]struct{}{}
	for _, o := range origins {
		allowed[o] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				if _, ok := allowed[origin]; ok {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Workspace-ID, X-Request-ID, Idempotency-Key")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
					// Refresh-token cookie: credentialed requests only from
					// allowlisted origins (never with a wildcard origin).
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// authMiddleware validates the Bearer token and injects the user id.
type authMiddleware struct {
	tokens ports.TokenManager
	// checkSession validates the token_version claim against the stored
	// user row so revoked sessions die immediately. Nil skips the check
	// (unit constructions without a user store).
	checkSession func(ctx context.Context, userID uuid.UUID, version int, tokenID string) bool
}

func (m *authMiddleware) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeError(w, r, errUnauthenticated())
			return
		}
		claims, err := m.tokens.Verify(r.Context(), token)
		if err != nil {
			writeError(w, r, errUnauthenticated())
			return
		}
		if m.checkSession != nil && !m.checkSession(r.Context(), claims.UserID, claims.Version, claims.TokenID) {
			writeError(w, r, errUnauthenticated())
			return
		}
		ctx := withUserID(r.Context(), claims.UserID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[len("Bearer "):])
}
