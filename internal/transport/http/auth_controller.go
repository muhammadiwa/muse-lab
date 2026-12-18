package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	if ok, retry := s.limiter.allow("register:account:"+strings.ToLower(strings.TrimSpace(req.Email)), s.hardening.accountPerMinute()); !ok {
		writeRateLimited(w, r, retry)
		return
	}
	res, err := s.auth.Register(r.Context(), application.RegisterInput{
		Email: req.Email, DisplayName: req.DisplayName, Password: req.Password,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	// Provision a single default workspace per user (single-tenant UX).
	if _, perr := s.workspace.CreateWorkspace(r.Context(), application.CreateWorkspaceInput{
		UserID:   res.UserID,
		Name:     firstOrDefault(req.DisplayName, "Workspace"),
		Slug:     "ws-" + strings.ToLower(res.UserID.String()[:8]),
		Timezone: "UTC",
		Locale:   "id-ID",
	}); perr != nil && !errors.Is(perr, domain.ErrConflict) {
		writeError(w, r, perr)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"user_id": res.UserID.String()})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	accountKey := "login:account:" + strings.ToLower(strings.TrimSpace(req.Email))
	if blocked, retry := s.limiter.peek(accountKey, s.hardening.accountPerMinute()); blocked {
		writeRateLimited(w, r, retry)
		return
	}
	sess, err := s.auth.Login(r.Context(), application.LoginInput{Email: req.Email, Password: req.Password, TOTPCode: req.TOTPCode, RecoveryCode: req.RecoveryCode})
	if err != nil {
		if errors.Is(err, domain.ErrUnauthenticated) {
			s.limiter.record(accountKey)
		}
		writeError(w, r, err)
		return
	}
	s.limiter.clear(accountKey)
	s.setRefreshCookie(w, r, sess.RefreshToken)
	u, err := s.auth.UserByID(r.Context(), sess.UserID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authResponse{
		UserID:       sess.UserID.String(),
		AccessToken:  sess.AccessToken,
		AccessExpiry: sess.AccessExpiry.Unix(),
		RefreshToken: sess.RefreshToken,
		User:         userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName},
	})
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	refreshToken := refreshTokenFromRequest(r, req.RefreshToken)
	tokenSum := sha256.Sum256([]byte(refreshToken))
	if ok, retry := s.limiter.allow("refresh:token:"+hex.EncodeToString(tokenSum[:8]), s.hardening.accountPerMinute()); !ok {
		writeRateLimited(w, r, retry)
		return
	}
	res, err := s.auth.Refresh(r.Context(), refreshToken)
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.setRefreshCookie(w, r, res.RefreshToken)
	u, err := s.auth.UserByID(r.Context(), res.UserID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, authResponse{
		UserID:       res.UserID.String(),
		AccessToken:  res.AccessToken,
		AccessExpiry: res.AccessExpiry.Unix(),
		RefreshToken: res.RefreshToken,
		User:         userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName},
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	u, err := s.auth.UserByID(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName})
}

// handleLogout revokes the presented access + refresh tokens server-side
// and clears the refresh cookie. Idempotent: always 200.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	refreshToken := refreshTokenFromRequest(r, req.RefreshToken)
	s.auth.Logout(r.Context(), bearerToken(r), refreshToken)
	s.clearRefreshCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

func (s *Server) handleMFAStatus(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	status, err := s.auth.MFAStatus(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": status.Enabled, "pending": status.Pending,
		"recovery_codes_left": status.RecoveryCodesLeft,
	})
}

func (s *Server) handleMFASetup(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	res, err := s.auth.SetupMFA(r.Context(), uid, req.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"secret": res.Secret, "otpauth_uri": res.OTPAuthURI,
		"message": "Tambahkan secret ini ke aplikasi authenticator, lalu verifikasi dengan kode 6 digit untuk mengaktifkan MFA.",
	})
}

func (s *Server) handleMFAEnable(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	codes, err := s.auth.EnableMFA(r.Context(), uid, req.Code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true, "recovery_codes": codes,
		"message": "Simpan recovery code ini sekarang; hanya ditampilkan sekali dan masing-masing hanya bisa dipakai satu kali.",
	})
}

func (s *Server) handleMFADisable(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req struct {
		Password     string `json:"password"`
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	if err := s.auth.DisableMFA(r.Context(), uid, req.Password, req.Code, req.RecoveryCode); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
}
