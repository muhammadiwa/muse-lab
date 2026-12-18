package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// M7 backup DR history snapshot. Only allowlisted workspace tables are
// exported/imported; secret tables (secret_references, push
// subscriptions with their keys, revoked tokens, MFA) are never part of
// a backup. Identity/generated columns are excluded; rows keep their
// original UUIDs so re-import dedupes via ON CONFLICT DO NOTHING.
var backupHistoryTables = map[string]bool{
	"knowledge_sources":       true,
	"knowledge_chunks":        true,
	"knowledge_source_agents": true,
	"rooms":                   true,
	"room_members":            true,
	"messages":                true,
	"room_relays":             true,
	"room_files":              true,
	"tasks":                   true,
	"task_runs":               true,
	"run_events":              true,
	"workflow_runs":           true,
	"workflow_run_steps":      true,
	"workflow_revisions":      true,
	"approvals":               true,
	"tool_invocations":        true,
	"audit_logs":              true,
	"notifications":           true,
}

func (s *Store) historyColumns(ctx context.Context, table string) ([]string, error) {
	if !backupHistoryTables[table] {
		return nil, domain.ErrInvalidInput
	}
	rows, err := s.pool.Query(ctx, `
		SELECT column_name FROM information_schema.columns
		WHERE table_schema='public' AND table_name=$1
		  AND is_identity='NO' AND is_generated='NEVER'
		ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func historyValueOut(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case [16]byte:
		return uuid.UUID(t).String()
	case uuid.UUID:
		return t.String()
	case []byte:
		if json.Valid(t) {
			var decoded any
			if err := json.Unmarshal(t, &decoded); err == nil {
				return decoded
			}
		}
		return string(t)
	case time.Time:
		return t.Format(time.RFC3339Nano)
	default:
		return v
	}
}

func (s *Store) ExportHistoryRows(ctx context.Context, workspaceID uuid.UUID, table string) ([]map[string]any, error) {
	cols, err := s.historyColumns(ctx, table)
	if err != nil {
		return nil, err
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = `"` + c + `"`
	}
	order := "created_at"
	hasCreated := false
	for _, c := range cols {
		if c == "created_at" {
			hasCreated = true
		}
	}
	if !hasCreated {
		order = cols[0]
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(
		`SELECT %s FROM %s WHERE workspace_id=$1 ORDER BY %s`,
		strings.Join(quoted, ","), table, order), workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c] = historyValueOut(values[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func historyValueIn(v any) any {
	switch t := v.(type) {
	case float64:
		if t == float64(int64(t)) {
			return int64(t)
		}
		return t
	default:
		return v
	}
}

// ImportHistoryRows inserts rows in batches with ON CONFLICT DO
// NOTHING (dedupe by preserved/derived UUID and unique keys). A batch
// that hits a foreign-key violation falls back to row-by-row so only
// the offending rows are counted failed, never the whole table.
func (s *Store) ImportHistoryRows(ctx context.Context, table string, rows []map[string]any) (int, int, error) {
	cols, err := s.historyColumns(ctx, table)
	if err != nil {
		return 0, 0, err
	}
	inserted, failed := 0, 0
	const batchSize = 200
	for start := 0; start < len(rows); start += batchSize {
		end := start + batchSize
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[start:end]
		n, err := s.importHistoryBatch(ctx, table, cols, batch)
		if err == nil {
			inserted += n
			continue
		}
		for _, row := range batch {
			n, err := s.importHistoryBatch(ctx, table, cols, []map[string]any{row})
			if err != nil {
				failed++
				continue
			}
			inserted += n
		}
	}
	return inserted, failed, nil
}

func (s *Store) importHistoryBatch(ctx context.Context, table string, cols []string, rows []map[string]any) (int, error) {
	// Column set = union of keys present, in table column order; rows
	// missing a column get NULL.
	present := map[string]bool{}
	for _, row := range rows {
		for c := range row {
			present[c] = true
		}
	}
	var useCols []string
	for _, c := range cols {
		if present[c] {
			useCols = append(useCols, c)
		}
	}
	if len(useCols) == 0 {
		return 0, domain.ErrInvalidInput
	}
	quoted := make([]string, len(useCols))
	for i, c := range useCols {
		quoted[i] = `"` + c + `"`
	}
	var args []any
	var tuples []string
	for _, row := range rows {
		placeholders := make([]string, len(useCols))
		for i, c := range useCols {
			args = append(args, historyValueIn(row[c]))
			placeholders[i] = fmt.Sprintf("$%d", len(args))
		}
		tuples = append(tuples, "("+strings.Join(placeholders, ",")+")")
	}
	if table == "audit_logs" && len(rows) == 1 {
		// No natural unique key: dedupe on the full event identity so
		// re-importing the same backup does not duplicate the trail.
		idx := map[string]int{}
		for i, c := range useCols {
			idx[c] = i + 1
		}
		placeholders := make([]string, len(useCols))
		for i := range useCols {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
		}
		tag, err := s.pool.Exec(ctx, fmt.Sprintf(
			`INSERT INTO audit_logs (%s) SELECT %s WHERE NOT EXISTS (
				SELECT 1 FROM audit_logs WHERE workspace_id=$%d AND actor_type=$%d
				  AND actor_id=$%d AND action=$%d AND resource_type=$%d
				  AND resource_id=$%d AND created_at=$%d)`,
			strings.Join(quoted, ","), strings.Join(placeholders, ","),
			idx["workspace_id"], idx["actor_type"], idx["actor_id"],
			idx["action"], idx["resource_type"], idx["resource_id"], idx["created_at"]), args...)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	}
	if table == "audit_logs" {
		// Batch audit dedupe via anti-join on event identity.
		colIdx := map[string]int{}
		for i, c := range useCols {
			colIdx[c] = i
		}
		selCols := make([]string, len(useCols))
		for i := range useCols {
			selCols[i] = fmt.Sprintf("v.c%d", i)
		}
		// Casts: workspace_id uuid, created_at timestamptz, rest text/jsonb
		// inferred from the target columns by Postgres for the others via
		// explicit casts on the identity columns only.
		tag, err := s.pool.Exec(ctx, fmt.Sprintf(
			`INSERT INTO audit_logs (%s)
			 SELECT %s FROM (VALUES %s) AS v(%s)
			 WHERE NOT EXISTS (
				SELECT 1 FROM audit_logs a
				WHERE a.workspace_id = v.c%d::uuid AND a.actor_type = v.c%d
				  AND a.actor_id = v.c%d AND a.action = v.c%d
				  AND a.resource_type = v.c%d AND a.resource_id = v.c%d
				  AND a.created_at = v.c%d::timestamptz)`,
			strings.Join(quoted, ","), strings.Join(selCols, ","),
			strings.Join(tuples, ","),
			strings.Join(func() []string {
				names := make([]string, len(useCols))
				for i := range useCols {
					names[i] = fmt.Sprintf("c%d", i)
				}
				return names
			}(), ","),
			colIdx["workspace_id"], colIdx["actor_type"], colIdx["actor_id"],
			colIdx["action"], colIdx["resource_type"], colIdx["resource_id"],
			colIdx["created_at"]), args...)
		if err != nil {
			return 0, err
		}
		return int(tag.RowsAffected()), nil
	}
	tag, err := s.pool.Exec(ctx, fmt.Sprintf(
		`INSERT INTO %s (%s) VALUES %s ON CONFLICT DO NOTHING`,
		table, strings.Join(quoted, ","), strings.Join(tuples, ",")), args...)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s *Store) ListActiveWorkspaces(ctx context.Context) ([]ports.BackupWorkspaceRef, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, slug, created_by FROM workspaces
		WHERE archived_at IS NULL ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ports.BackupWorkspaceRef
	for rows.Next() {
		var ref ports.BackupWorkspaceRef
		var createdBy *uuid.UUID
		if err := rows.Scan(&ref.ID, &ref.Slug, &createdBy); err != nil {
			return nil, err
		}
		if createdBy != nil {
			ref.CreatedBy = *createdBy
		}
		out = append(out, ref)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, rows.Err()
}

// RestoreWorkflowLiveState writes the exact draft version and published
// snapshot from a backup (draft-vs-live DR restore).
func (s *Store) RestoreWorkflowLiveState(ctx context.Context, workspaceID, workflowID uuid.UUID, version int, publishedVersion *int, publishedName *string, publishedSteps []domain.WorkflowStep) error {
	var stepsJSON []byte
	if publishedSteps != nil {
		b, err := json.Marshal(publishedSteps)
		if err != nil {
			return err
		}
		stepsJSON = b
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE workflows SET version=$3, published_version=$4,
			published_name=$5, published_steps=$6, updated_at=now()
		WHERE workspace_id=$1 AND id=$2`,
		workspaceID, workflowID, version, publishedVersion, publishedName, stepsJSON)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
