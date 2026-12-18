package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// handleBackupExport returns the encrypted workspace backup as a file
// download. The password derives the encryption key (Argon2id) and is
// never stored.
func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	envelope, filename, _, err := s.ops.ExportWorkspace(r.Context(), ws, uid, req.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(envelope)
}

// handleBackupImport merge-imports an encrypted backup envelope (sent as
// the file's text content) into the current workspace.
func (s *Server) handleBackupImport(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
	ws, err := s.workspaceFromRequest(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 72*1024*1024) // DR history backups are larger
	var req struct {
		Password string `json:"password"`
		Content  string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, domain.ErrInvalidInput)
		return
	}
	uid, _ := UserID(r.Context())
	report, err := s.ops.ImportWorkspace(r.Context(), ws, uid, []byte(req.Content), req.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

func (s *Server) handleBackupHistory(w http.ResponseWriter, r *http.Request) {
	if !s.opsOr500(w, r) {
		return
	}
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
	res, err := s.ops.BackupHistory(r.Context(), ws, page)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(res.Items))
	for _, item := range res.Items {
		out = append(out, map[string]any{
			"id": item.ID.String(), "kind": item.Kind, "status": item.Status,
			"counts": item.Counts, "created_at": item.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": out, "pagination": toPaginationResponse(res.Meta)})
}
