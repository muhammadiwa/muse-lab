package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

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