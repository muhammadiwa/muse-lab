package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func TestWriteMCPErrorEnvelope(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		notContain string
	}{
		{"client unavailable", application.ErrMCPClientUnavailable, http.StatusServiceUnavailable, "mcp_client_unavailable", ""},
		{"confirm required", application.ErrTestConfirmationRequired, http.StatusForbidden, "approval_required", ""},
		{"not found", domain.ErrNotFound, http.StatusNotFound, "NOT_FOUND", ""},
		{"conflict", domain.ErrConflict, http.StatusConflict, "CONFLICT", ""},
		{"invalid input", domain.ErrInvalidInput, http.StatusUnprocessableEntity, "VALIDATION_ERROR", ""},
		{"upstream generic", fmt.Errorf("dial tcp https://user:pass123@host: connection refused"), http.StatusBadGateway, "mcp_upstream_error", "pass123"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/mcp/servers/x/probe", nil)
		writeMCPError(rec, req, tc.err)
		if rec.Code != tc.wantStatus {
			t.Errorf("%s: status=%d, want %d", tc.name, rec.Code, tc.wantStatus)
		}
		var body errorBody
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatalf("%s: decode envelope: %v", tc.name, err)
		}
		if body.Error.Code != tc.wantCode {
			t.Errorf("%s: code=%q, want %q", tc.name, body.Error.Code, tc.wantCode)
		}
		if tc.notContain != "" && strings.Contains(rec.Body.String(), tc.notContain) {
			t.Errorf("%s: response leaks %q", tc.name, tc.notContain)
		}
	}

	// Wrapped sentinel still maps (errors.Is, not ==).
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp/servers/x/discover", nil)
	writeMCPError(rec, req, fmt.Errorf("wrap: %w", application.ErrMCPClientUnavailable))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("wrapped unavailable: status=%d, want 503", rec.Code)
	}
	if errors.Is(application.ErrMCPClientUnavailable, application.ErrMCPClientUnavailable) != true {
		t.Fatal("sentinel sanity")
	}
}
