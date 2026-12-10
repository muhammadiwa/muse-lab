package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	var req createWorkspaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	ws, err := s.workspace.CreateWorkspace(r.Context(), application.CreateWorkspaceInput{
		UserID: uid, Name: req.Name, Slug: req.Slug, Timezone: req.Timezone, Locale: req.Locale,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug, Role: string(domain.RoleOwner)})
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	page, err := parsePageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.workspace.ListWorkspacesPaged(r.Context(), uid, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	list := res.Items
	out := make([]workspaceResponse, 0, len(list))
	for _, ws := range list {
		out = append(out, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": out, "pagination": toPaginationResponse(res.Meta)})
}

func (s *Server) handleGetWorkspace(w http.ResponseWriter, r *http.Request) {
	uid, ok := UserID(r.Context())
	if !ok {
		writeError(w, r, errUnauthenticated())
		return
	}
	id, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "workspaceId")))
	if err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	ws, err := s.workspace.GetWorkspace(r.Context(), uid, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, workspaceResponse{ID: ws.ID.String(), Name: ws.Name, Slug: ws.Slug})
}
