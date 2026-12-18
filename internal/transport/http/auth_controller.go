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
	sess, err := s.auth.Login(r.Context(), application.LoginInput{Email: req.Email, Password: req.Password})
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
