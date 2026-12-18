package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// APIError is the canonical error envelope (see FINAL_API_SPECIFICATION §1).
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Error     APIError     `json:"error"`
	Details   []fieldError `json:"details,omitempty"`
	RequestID string       `json:"request_id"`
}

type fieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError maps a domain error to an HTTP status and writes the envelope.
// It never leaks secrets, stack traces, or raw provider errors.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := mapError(err)
	if status == http.StatusInternalServerError {
		slog.Error("request failed", "err", err, "request_id", RequestID(r), "path", r.URL.Path)
	}
	writeJSON(w, status, errorBody{
		Error:     APIError{Code: code, Message: msg},
		RequestID: RequestID(r),
	})
}

func mapError(err error) (int, string, string) {
	// ValidationError carries a user-safe, specific message (expression
	// syntax, partial-run prerequisites, pin prerequisites).
	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		return http.StatusUnprocessableEntity, "VALIDATION_ERROR", validationErr.Message
	}
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusUnprocessableEntity, "VALIDATION_ERROR", "Request tidak valid"
	case errors.Is(err, domain.ErrMFARequired):
		return http.StatusUnauthorized, "MFA_REQUIRED", "Kode MFA (TOTP) atau recovery code diperlukan"
	case errors.Is(err, domain.ErrUnauthenticated):
		return http.StatusUnauthorized, "UNAUTHENTICATED", "Autentikasi diperlukan"
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, "FORBIDDEN", "Akses ditolak"
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "NOT_FOUND", "Resource tidak ditemukan"
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, "CONFLICT", "Konflik data"
	case errors.Is(err, domain.ErrProviderUnreachable):
		return http.StatusBadGateway, "PROVIDER_UNREACHABLE", "Gagal menghubungi server muse.ai"
	default:
		return http.StatusInternalServerError, "INTERNAL", "Kesalahan internal"
	}
}

func errInternal() error        { return errors.New("internal") }
func errUnauthenticated() error { return domain.ErrUnauthenticated }
func errReadiness() error       { return errors.New("dependency not ready") }
