package httpapi

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// paginationResponse is the shared list meta block (page/per_page contract).
type paginationResponse struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalItems int `json:"total_items"`
	TotalPages int `json:"total_pages"`
}

func toPaginationResponse(m domain.PageMeta) paginationResponse {
	return paginationResponse{Page: m.Page, PerPage: m.PerPage, TotalItems: m.TotalItems, TotalPages: m.TotalPages}
}

// parsePageQuery reads the shared pagination parameters: ?page= and
// ?per_page=. The legacy ?limit= parameter is accepted as an alias for
// per_page when per_page is absent. Non-numeric or negative values are
// invalid input; the result is normalized (defaults and caps applied).
func parsePageQuery(r *http.Request) (domain.PageRequest, error) {
	q := r.URL.Query()
	req := domain.PageRequest{Page: 1, PerPage: domain.DefaultPerPage}
	if raw := q.Get("page"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			return domain.PageRequest{}, domain.ErrInvalidInput
		}
		req.Page = v
	}
	raw := q.Get("per_page")
	if raw == "" {
		raw = q.Get("limit")
	}
	if raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return domain.PageRequest{}, domain.ErrInvalidInput
		}
		req.PerPage = v
	}
	return req.Normalized(), nil
}

// workspaceFromRequest resolves the tenant. It prefers the X-Workspace-ID
// header, then falls back to the user's single workspace. Returns ErrForbidden
// when the user has no active workspace.
func (s *Server) workspaceFromRequest(r *http.Request) (uuid.UUID, error) {
	uid, ok := UserID(r.Context())
	if !ok {
		return uuid.Nil, errUnauthenticated()
	}

	if raw := r.Header.Get("X-Workspace-ID"); raw != "" {
		if id, err := uuid.Parse(raw); err == nil {
			if _, gerr := s.workspace.GetWorkspace(r.Context(), uid, id); gerr == nil {
				return id, nil
			}
		}
	}

	list, err := s.workspace.ListWorkspaces(r.Context(), uid)
	if err != nil {
		return uuid.Nil, err
	}
	if len(list) == 0 {
		return uuid.Nil, domain.ErrForbidden
	}
	return list[0].ID, nil
}

func firstOrDefault(v, fallback string) string {
	for len(v) > 0 && (v[0] == ' ' || v[0] == '\t') {
		v = v[1:]
	}
	for len(v) > 0 && (v[len(v)-1] == ' ' || v[len(v)-1] == '\t') {
		v = v[:len(v)-1]
	}
	if v == "" {
		return fallback
	}
	return v
}
