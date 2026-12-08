package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// workspaceFromRequest resolves the tenant from X-Workspace-ID and verifies
// membership. Returns ErrForbidden when the user is not an active member.
func (s *Server) workspaceFromRequest(r *http.Request) (uuid.UUID, error) {
	uid, ok := UserID(r.Context())
	if !ok {
		return uuid.Nil, errUnauthenticated()
	}
	id, err := uuid.Parse(r.Header.Get("X-Workspace-ID"))
	if err != nil {
		return uuid.Nil, domain.ErrInvalidInput
	}
	if _, err := s.workspace.GetWorkspace(r.Context(), uid, id); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}
