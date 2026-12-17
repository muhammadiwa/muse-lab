package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- BackupRepository (M6) ---

func (s *Store) CreateBackupRun(ctx context.Context, r *ports.BackupRun) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	r.CreatedAt = time.Now()
	if r.Status == "" {
		r.Status = "succeeded"
	}
	counts, _ := json.Marshal(r.Counts)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO backup_runs (id, workspace_id, created_by, kind, status, counts)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		r.ID, r.WorkspaceID, r.CreatedBy, r.Kind, r.Status, counts)
	return err
}

func (s *Store) ListBackupRunsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[ports.BackupRun], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM backup_runs WHERE workspace_id = $1`,
		workspaceID).Scan(&total); err != nil {
		return domain.PageResult[ports.BackupRun]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, created_by, kind, status, counts, created_at
		FROM backup_runs WHERE workspace_id = $1
		ORDER BY created_at DESC LIMIT $2 OFFSET $3`,
		workspaceID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[ports.BackupRun]{}, err
	}
	defer rows.Close()
	out := []ports.BackupRun{}
	for rows.Next() {
		var r ports.BackupRun
		var counts []byte
		if err := rows.Scan(&r.ID, &r.WorkspaceID, &r.CreatedBy, &r.Kind, &r.Status, &counts, &r.CreatedAt); err != nil {
			return domain.PageResult[ports.BackupRun]{}, err
		}
		r.Counts = map[string]any{}
		_ = json.Unmarshal(counts, &r.Counts)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[ports.BackupRun]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

var _ ports.BackupRepository = (*Store)(nil)
