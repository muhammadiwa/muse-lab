package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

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
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	filter := domain.AccountListFilter{
		ConnectionStatus: r.URL.Query().Get("connection_status"),
		Query:            r.URL.Query().Get("q"),
		MinPercentUsed:   -1,
	}
	if raw := r.URL.Query().Get("min_used_percent"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 || v > 100 {
			writeError(w, r, domain.ErrInvalidInput)
			return
		}
		filter.MinPercentUsed = v
	}
	res, err := s.accounts.ListPaged(r.Context(), ws, filter, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	summary, serr := s.accounts.Summary(r.Context(), ws)
	if serr != nil {
		writeError(w, r, serr)
		return
	}
	out := s.enrichAccounts(r, ws, res.Items)
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out, "pagination": toPaginationResponse(res.Meta), "summary": summary})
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

// accountResponseWithHint builds a single-account response including the safe
// masked hint (fetched from the vault reference).
func (s *Server) accountResponseWithHint(ctx context.Context, a *domain.MuseAccount) accountResponse {
	resp := toAccountResponse(a)
	if hint := s.accounts.EgressCredentialHint(ctx, a); hint != "" {
		resp.Egress.CredentialHint = &hint
	}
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
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.accounts.BindingsForAccountPaged(r.Context(), ws, acc.ID, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	bindings := res.Items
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
	writeJSON(w, http.StatusOK, map[string]any{"bindings": out, "pagination": toPaginationResponse(res.Meta)})
}

// handleUpdateAccountEgress sets the per-account egress policy (M8-C).
// Proxy credentials in the body are write-only and go to the vault.
func (s *Server) handleUpdateAccountEgress(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	var req updateEgressRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	updated, err := s.accounts.SetEgress(r.Context(), ws, uid, acc.ID, application.EgressInput{
		Mode: req.Mode, Scheme: req.Scheme, Host: req.Host, Port: req.Port,
		Username: req.Username, Password: req.Password, Pinned: req.Pinned,
		ExpectedCountry: req.ExpectedCountry, ExpectedASN: req.ExpectedASN,
		Note: req.Note,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accountResponseWithHint(r.Context(), updated))
}

// handleTestAccountEgress dials out through the account's egress and
// reports the real exit IP + latency, or a fail-closed error.
func (s *Server) handleTestAccountEgress(w http.ResponseWriter, r *http.Request) {
	acc, ws, ok := s.accountFromURL(w, r)
	if !ok {
		return
	}
	uid, _ := UserID(r.Context())
	res, err := s.accounts.TestEgress(r.Context(), ws, uid, acc.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
