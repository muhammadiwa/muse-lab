package postgres

import (
	"context"
	"encoding/json"
	"html"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Conversation search (M8-A) ---

// headlineOptions keeps ts_headline output markup-free: StartSel/StopSel
// are control-char sentinels (empty values misparse in Postgres and leak
// ",StopSel=" plus the default </b> into snippets), stripped in Go below,
// so a snippet can never smuggle HTML into the UI. The snippet is still
// HTML-escaped in Go as defense in depth.
const headlineOptions = "StartSel=\u0001,StopSel=\u0002,MaxWords=28,MinWords=8,ShortWord=3,MaxFragments=1,FragmentDelimiter= … "

func (s *Store) SearchConversations(ctx context.Context, workspaceID uuid.UUID, tsQuery, resultType string, roomID *uuid.UUID, limit, offset int) ([]domain.SearchHit, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.pool.Query(ctx, `
		WITH q AS (SELECT to_tsquery('simple', $2) AS tsq)
		SELECT * FROM (
			SELECT 'message'::text AS type, m.id, r.name AS title,
			       ts_headline('simple', m.content, q.tsq, $6) AS snippet,
			       ts_rank_cd(m.search, q.tsq) AS rank, m.created_at,
			       m.room_id, r.name AS room_name,
			       NULL::uuid AS task_id, ''::text AS task_title,
			       m.id AS message_id,
			       COALESCE(a.display_name, '') AS agent_name,
			       NULL::uuid AS workflow_id, NULL::uuid AS workflow_run_id,
			       m.status
			FROM messages m
			JOIN rooms r ON r.id = m.room_id
			LEFT JOIN agents a ON a.id = m.sender_agent_id
			CROSS JOIN q
			WHERE m.workspace_id = $1 AND m.search @@ q.tsq
			  AND ($3 = '' OR $3 = 'message')
			  AND ($4::uuid IS NULL OR m.room_id = $4)
			UNION ALL
			SELECT 'run', tr.id, t.title,
			       ts_headline('simple', coalesce(tr.result_summary, ''), q.tsq, $6),
			       ts_rank_cd(tr.search, q.tsq), tr.created_at,
			       t.room_id, COALESCE(r.name, ''),
			       tr.task_id, t.title,
			       (SELECT mm.id FROM messages mm
			         WHERE mm.workspace_id = $1
			           AND mm.metadata->>'task_id' = tr.task_id::text
			         ORDER BY mm.created_at ASC LIMIT 1),
			       COALESCE(a.display_name, ''),
			       NULL::uuid, tr.workflow_run_id,
			       tr.status
			FROM task_runs tr
			JOIN tasks t ON t.id = tr.task_id
			LEFT JOIN rooms r ON r.id = t.room_id
			LEFT JOIN agents a ON a.id = tr.agent_id
			CROSS JOIN q
			WHERE tr.workspace_id = $1 AND tr.search @@ q.tsq
			  AND tr.result_summary IS NOT NULL AND tr.result_summary <> ''
			  AND ($3 = '' OR $3 = 'run')
			  AND ($4::uuid IS NULL OR t.room_id = $4)
			UNION ALL
			SELECT 'task', t.id, t.title,
			       ts_headline('simple',
			           coalesce(t.title, '') || ' ' || coalesce(t.description, '') || ' ' ||
			           coalesce(t.input->>'prompt', ''), q.tsq, $6),
			       ts_rank_cd(t.search, q.tsq), t.created_at,
			       t.room_id, COALESCE(r.name, ''),
			       t.id, t.title,
			       NULL::uuid,
			       COALESCE(a.display_name, ''),
			       NULL::uuid, NULL::uuid,
			       t.status
			FROM tasks t
			LEFT JOIN rooms r ON r.id = t.room_id
			LEFT JOIN agents a ON a.id = t.assigned_agent_id
			CROSS JOIN q
			WHERE t.workspace_id = $1 AND t.search @@ q.tsq
			  AND ($3 = '' OR $3 = 'task')
			  AND ($4::uuid IS NULL OR t.room_id = $4)
			UNION ALL
			SELECT 'workflow', wrs.id, w.name || ' · ' || wrs.name,
			       ts_headline('simple', coalesce(wrs.result_summary, ''), q.tsq, $6),
			       ts_rank_cd(wrs.search, q.tsq), wrs.created_at,
			       NULL::uuid, '',
			       wrs.task_id, '',
			       NULL::uuid,
			       COALESCE(a.display_name, ''),
			       wr.workflow_id, wrs.workflow_run_id,
			       wrs.status
			FROM workflow_run_steps wrs
			JOIN workflow_runs wr ON wr.id = wrs.workflow_run_id
			JOIN workflows w ON w.id = wr.workflow_id
			LEFT JOIN agents a ON a.id = wrs.agent_id
			CROSS JOIN q
			WHERE wrs.workspace_id = $1 AND wrs.search @@ q.tsq
			  AND wrs.task_run_id IS NULL
			  AND wrs.result_summary IS NOT NULL AND wrs.result_summary <> ''
			  AND ($3 = '' OR $3 = 'workflow')
			  AND $4::uuid IS NULL
		) hits
		ORDER BY rank DESC, created_at DESC, id DESC
		LIMIT $5 OFFSET $7`,
		workspaceID, tsQuery, resultType, roomID, limit, headlineOptions, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.SearchHit{}
	for rows.Next() {
		var h domain.SearchHit
		var rank float64
		if err := rows.Scan(&h.Type, &h.ID, &h.Title, &h.Snippet, &rank, &h.CreatedAt,
			&h.RoomID, &h.RoomName, &h.TaskID, &h.TaskTitle, &h.MessageID,
			&h.AgentName, &h.WorkflowID, &h.WorkflowRunID, &h.Status); err != nil {
			return nil, err
		}
		h.Score = rank / (rank + 1)
		snippet := strings.NewReplacer("\u0001", "", "\u0002", "").Replace(h.Snippet)
		h.Snippet = html.EscapeString(strings.TrimSpace(snippet))
		out = append(out, h)
	}
	return out, rows.Err()
}

// --- Export snapshots (M8-A) ---

func (s *Store) RoomExportSnapshot(ctx context.Context, workspaceID, roomID uuid.UUID) (*domain.RoomExport, error) {
	room, err := scanRoom(s.pool.QueryRow(ctx, roomSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, roomID))
	if err != nil {
		return nil, err
	}
	out := &domain.RoomExport{Room: *room, RelayNames: map[uuid.UUID]string{}}

	// Messages in timeline order with sender display names.
	msgRows, err := s.pool.Query(ctx, `
		SELECT m.id, m.workspace_id, m.room_id, m.thread_id, m.sender_type,
		       m.sender_user_id, m.sender_agent_id, m.content, m.content_format,
		       m.status, m.metadata, m.correlation_id, m.idempotency_key, m.created_at,
		       COALESCE(u.display_name, a.display_name, '')
		FROM messages m
		LEFT JOIN users u ON u.id = m.sender_user_id
		LEFT JOIN agents a ON a.id = m.sender_agent_id
		WHERE m.workspace_id = $1 AND m.room_id = $2
		ORDER BY m.created_at ASC, m.id ASC`, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer msgRows.Close()
	msgIndex := map[uuid.UUID]int{}
	for msgRows.Next() {
		var m domain.Message
		var metadata []byte
		var senderName string
		if err := msgRows.Scan(&m.ID, &m.WorkspaceID, &m.RoomID, &m.ThreadID, &m.SenderType,
			&m.SenderUserID, &m.SenderAgentID, &m.Content, &m.ContentFormat, &m.Status,
			&metadata, &m.CorrelationID, &m.IdempotencyKey, &m.CreatedAt, &senderName); err != nil {
			return nil, err
		}
		m.Metadata = decodeJSONMap(metadata)
		msgIndex[m.ID] = len(out.Messages)
		out.Messages = append(out.Messages, domain.ExportMessage{Message: m, SenderName: senderName})
	}
	if err := msgRows.Err(); err != nil {
		return nil, err
	}

	// Runs of every task dispatched from this room, grouped by the parent
	// message (metadata.task_id) with a task->message fallback via input.
	runRows, err := s.pool.Query(ctx, `
		SELECT tr.id, tr.workspace_id, tr.task_id, tr.agent_id, tr.agent_version_id,
		       tr.parent_run_id, tr.workflow_run_id, tr.run_no, tr.status,
		       tr.started_at, tr.finished_at, tr.lease_owner, tr.lease_expires_at,
		       tr.attempt, tr.input_snapshot, tr.result_summary, tr.error_code,
		       tr.error_detail_redacted, tr.provider_request_id, tr.trace_id, tr.usage,
		       tr.idempotency_key, tr.cancel_requested_at, tr.cancel_requested_by,
		       tr.created_at, tr.updated_at, tr.account_id,
		       COALESCE(a.display_name, ''),
		       COALESCE(t.input->>'message_id', '')
		FROM task_runs tr
		JOIN tasks t ON t.id = tr.task_id
		LEFT JOIN agents a ON a.id = tr.agent_id
		WHERE tr.workspace_id = $1 AND t.room_id = $2
		ORDER BY tr.created_at ASC, tr.run_no ASC`, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer runRows.Close()
	// task_id -> message index, from message metadata.
	taskToMsg := map[string]int{}
	for i := range out.Messages {
		if tid, ok := out.Messages[i].Message.Metadata["task_id"].(string); ok && tid != "" {
			taskToMsg[tid] = i
		}
	}
	for runRows.Next() {
		run, agentName, msgIDStr, err := scanExportRun(runRows)
		if err != nil {
			return nil, err
		}
		idx, ok := taskToMsg[run.TaskID.String()]
		if !ok && msgIDStr != "" {
			if mid, perr := uuid.Parse(msgIDStr); perr == nil {
				idx, ok = msgIndex[mid]
			}
		}
		if !ok {
			continue // run of a room task whose message was deleted; skip honestly
		}
		out.Messages[idx].Runs = append(out.Messages[idx].Runs,
			domain.ExportRun{Run: *run, AgentName: agentName})
	}
	if err := runRows.Err(); err != nil {
		return nil, err
	}

	// Attachments: name + size only in the export; bytes stay behind the
	// existing authenticated file endpoint.
	fileRows, err := s.pool.Query(ctx, `SELECT `+roomFileColumns+`
		FROM room_files WHERE workspace_id = $1 AND room_id = $2 AND message_id IS NOT NULL
		ORDER BY created_at ASC`, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer fileRows.Close()
	for fileRows.Next() {
		f, err := scanRoomFile(fileRows)
		if err != nil {
			return nil, err
		}
		if f.MessageID != nil {
			if idx, ok := msgIndex[*f.MessageID]; ok {
				out.Messages[idx].Attachments = append(out.Messages[idx].Attachments, *f)
			}
		}
	}
	if err := fileRows.Err(); err != nil {
		return nil, err
	}

	relayRows, err := s.pool.Query(ctx, relaySelect+`
		WHERE workspace_id = $1 AND room_id = $2 ORDER BY created_at ASC`, workspaceID, roomID)
	if err != nil {
		return nil, err
	}
	defer relayRows.Close()
	for relayRows.Next() {
		relay, err := scanRelay(relayRows)
		if err != nil {
			return nil, err
		}
		out.Relays = append(out.Relays, *relay)
	}
	if err := relayRows.Err(); err != nil {
		return nil, err
	}
	if len(out.Relays) > 0 {
		nameRows, err := s.pool.Query(ctx, `
			SELECT id, display_name FROM agents WHERE workspace_id = $1`, workspaceID)
		if err == nil {
			defer nameRows.Close()
			for nameRows.Next() {
				var id uuid.UUID
				var name string
				if err := nameRows.Scan(&id, &name); err == nil {
					out.RelayNames[id] = name
				}
			}
		}
	}
	return out, nil
}

func (s *Store) TaskExportSnapshot(ctx context.Context, workspaceID, taskID uuid.UUID) (*domain.TaskExport, error) {
	task, err := s.GetTask(ctx, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	out := &domain.TaskExport{Task: *task}
	if task.RoomID != nil {
		if room, rerr := s.GetRoom(ctx, workspaceID, *task.RoomID); rerr == nil {
			out.RoomName = room.Name
		}
	}
	rows, err := s.pool.Query(ctx, `
		SELECT tr.id, tr.workspace_id, tr.task_id, tr.agent_id, tr.agent_version_id,
		       tr.parent_run_id, tr.workflow_run_id, tr.run_no, tr.status,
		       tr.started_at, tr.finished_at, tr.lease_owner, tr.lease_expires_at,
		       tr.attempt, tr.input_snapshot, tr.result_summary, tr.error_code,
		       tr.error_detail_redacted, tr.provider_request_id, tr.trace_id, tr.usage,
		       tr.idempotency_key, tr.cancel_requested_at, tr.cancel_requested_by,
		       tr.created_at, tr.updated_at, tr.account_id,
		       COALESCE(a.display_name, ''), ''
		FROM task_runs tr
		LEFT JOIN agents a ON a.id = tr.agent_id
		WHERE tr.workspace_id = $1 AND tr.task_id = $2
		ORDER BY tr.run_no ASC, tr.created_at ASC`, workspaceID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		run, agentName, _, err := scanExportRun(rows)
		if err != nil {
			return nil, err
		}
		out.Runs = append(out.Runs, domain.ExportRun{Run: *run, AgentName: agentName})
	}
	return out, rows.Err()
}

func (s *Store) WorkflowRunExportSnapshot(ctx context.Context, workspaceID, runID uuid.UUID) (*domain.WorkflowRunExport, error) {
	run, err := s.GetWorkflowRun(ctx, workspaceID, runID)
	if err != nil {
		return nil, err
	}
	return &domain.WorkflowRunExport{
		Run: *run, WorkflowName: run.WorkflowName, Steps: run.Steps,
	}, nil
}

// scanExportRun scans runColumns plus agent name and a message-id string.
func scanExportRun(row rowScanner) (*domain.TaskRun, string, string, error) {
	var r domain.TaskRun
	var status string
	var snap, usage []byte
	var agentName, msgID string
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.TaskID, &r.AgentID, &r.AgentVersionID,
		&r.ParentRunID, &r.WorkflowRunID, &r.RunNo, &status, &r.StartedAt, &r.FinishedAt,
		&r.LeaseOwner, &r.LeaseExpiresAt, &r.Attempt, &snap, &r.ResultSummary,
		&r.ErrorCode, &r.ErrorDetailRedacted, &r.ProviderRequestID, &r.TraceID, &usage,
		&r.IdempotencyKey, &r.CancelRequestedAt, &r.CancelRequestedBy, &r.CreatedAt, &r.UpdatedAt,
		&r.AccountID, &agentName, &msgID)
	if err != nil {
		return nil, "", "", err
	}
	r.Status = domain.RunStatus(status)
	r.InputSnapshot = decodeJSONMap(snap)
	r.Usage = decodeJSONMap(usage)
	return &r, agentName, msgID, nil
}

func decodeJSONMap(raw []byte) map[string]any {
	out := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

var _ ports.SearchRepository = (*Store)(nil)
