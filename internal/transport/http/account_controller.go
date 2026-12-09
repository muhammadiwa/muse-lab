package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list, err := s.accounts.List(r.Context(), ws)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := s.enrichAccounts(r, ws, list)
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

// enrichAccounts attaches bound-agent references to each account response.
func (s *Server) enrichAccounts(r *http.Request, ws uuid.UUID, list []domain.MuseAccount) []accountResponse {
	bindings, berr := s.agents.AllBindings(r.Context(), ws)
	agents, aerr := s.agents.List(r.Context(), ws)
	names := map[string]string{}
	if aerr == nil {
		for _, a := range agents {
			names[a.ID.String()] = a.DisplayName
		}
	}
	byAccount := map[string][]boundAgentRef{}
	if berr == nil {
		for _, b := range bindings {
			if !b.Enabled {
				continue
			}
			byAccount[b.AccountID.String()] = append(byAccount[b.AccountID.String()], boundAgentRef{
				ID: b.AgentID.String(), Name: names[b.AgentID.String()],
			})
		}
	}
	out := make([]accountResponse, 0, len(list))
	for i := range list {
		resp := toAccountResponse(&list[i])
		if refs, ok := byAccount[list[i].ID.String()]; ok {
			resp.BoundAgents = refs
		}
		resp.BoundCount = len(resp.BoundAgents)
		out = append(out, resp)
	}
	return out
}

func (s *Server) handleConnectAccount(w http.ResponseWriter, r *http.Request) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	uid, _ := UserID(r.Context())
	var req connectAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	acc, err := s.accounts.Connect(r.Context(), application.ConnectAccountInput{
		WorkspaceID: ws,
		UserID:      uid,
		ProviderKey: req.ProviderKey,
		Credential:  req.Credential,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.accountResponseWithHint(r.Context(), acc))
}

func (s *Server) accountFromURL(w http.ResponseWriter, r *http.Request) (*domain.MuseAccount, uuid.UUID, bool) {
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "accountId"))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return nil, uuid.Nil, false
	}
	acc, err := s.accounts.Get(r.Context(), ws, id)
	if err != nil {
		writeError(w, r, err)
		return nil, uuid.Nil, false
	}
	return acc, ws, true
}

func (s *Server) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	acc, _, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.accountResponseWithHint(r.Context(), acc))
}

func (s *Server) handleAccountHealthCheck(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	updated, err := s.accounts.HealthCheck(r.Context(), ws, acc.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accountResponseWithHint(r.Context(), updated))
}

func (s *Server) handleAccountDisable(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.accounts.Disable(r.Context(), ws, uid, acc.ID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

// accountResponseWithHint builds a single-account response including the safe
// masked hint (fetched from the vault reference).
func (s *Server) accountResponseWithHint(ctx context.Context, a *domain.MuseAccount) accountResponse {
	resp := toAccountResponse(a)
	if a.SecretRefID != nil {
		if hint, err := s.accounts.MaskedHint(ctx, *a.SecretRefID); err == nil && hint != "" {
			resp.MaskedHint = &hint
		}
	}
	return resp
}

func (s *Server) handleAccountReconnect(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req reconnectAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	updated, err := s.accounts.Reconnect(r.Context(), ws, uid, acc.ID, req.Credential)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accountResponseWithHint(r.Context(), updated))
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.accounts.Delete(r.Context(), ws, uid, acc.ID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleAccountDisconnect(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	if err := s.accounts.Disconnect(r.Context(), ws, uid, acc.ID); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "unlinked"})
}

func (s *Server) handleAccountUsage(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	usage, err := s.accounts.Usage(r.Context(), ws, acc.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (s *Server) handleAccountBindings(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	bindings, err := s.accounts.BindingsForAccount(r.Context(), ws, acc.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	agents, _ := s.agents.List(r.Context(), ws)
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID.String()] = a.DisplayName
	}
	out := make([]accountBindingResponse, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, accountBindingResponse{
			AgentID:   b.AgentID.String(),
			AgentName: names[b.AgentID.String()],
			Role:      string(b.Role),
			Enabled:   b.Enabled,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"bindings": out})
}

func (s *Server) handleAccountRotate(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req rotateCredentialRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	updated, err := s.accounts.Rotate(r.Context(), ws, uid, acc.ID, req.Credential)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accountResponseWithHint(r.Context(), updated))
}
