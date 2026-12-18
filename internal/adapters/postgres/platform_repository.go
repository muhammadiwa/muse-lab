package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// --- Workspace settings ---

func (s *Store) GetWorkspaceSettings(ctx context.Context, workspaceID uuid.UUID) (*domain.WorkspaceSettings, error) {
	w, err := s.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	st := domain.SettingsFromWorkspace(w)
	return &st, nil
}

func (s *Store) UpdateWorkspaceSettings(ctx context.Context, st *domain.WorkspaceSettings) error {
	settings, err := json.Marshal(st.SettingsMap())
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE workspaces SET name=$2, timezone=$3, locale=$4, settings=$5, updated_at=now()
		WHERE id=$1 AND archived_at IS NULL`,
		st.WorkspaceID, st.Name, st.Timezone, st.Locale, settings)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListDailyScheduledWorkflows(ctx context.Context, workspaceID uuid.UUID) ([]domain.Workflow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, schedule_time FROM workflows
		WHERE workspace_id=$1 AND trigger_type='schedule' AND schedule_kind='daily'
		  AND status='published' AND archived_at IS NULL`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Workflow
	for rows.Next() {
		var w domain.Workflow
		if err := rows.Scan(&w.ID, &w.ScheduleTime); err != nil {
			return nil, err
		}
		w.WorkspaceID = workspaceID
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWorkflowScheduleTimezone(ctx context.Context, workspaceID, workflowID uuid.UUID, timezone string, nextRunAt *time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE workflows SET schedule_timezone=$3, next_run_at=$4, updated_at=now()
		WHERE workspace_id=$1 AND id=$2`, workspaceID, workflowID, timezone, nextRunAt)
	return err
}

// --- Revoke sessions ---

func (s *Store) RevokeWorkspaceSessions(ctx context.Context, workspaceID uuid.UUID) (int, int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `
		UPDATE users SET token_version = token_version + 1, updated_at = now()
		WHERE id IN (SELECT user_id FROM workspace_members
		             WHERE workspace_id=$1 AND status='active')`, workspaceID)
	if err != nil {
		return 0, 0, err
	}
	members := int(tag.RowsAffected())
	tag, err = tx.Exec(ctx, `
		UPDATE muse_accounts SET connection_status='disconnected', updated_at=now()
		WHERE workspace_id=$1 AND archived_at IS NULL
		  AND connection_status IN ('connected','degraded','pending_auth','reconnect_required')`,
		workspaceID)
	if err != nil {
		return 0, 0, err
	}
	accounts := int(tag.RowsAffected())
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	return members, accounts, nil
}

// --- Gateway overview ---

func (s *Store) GatewayOverview(ctx context.Context, ws uuid.UUID) (*domain.GatewayOverview, error) {
	o := &domain.GatewayOverview{AgentsByStatus: map[string]int{}}
	one := func(query string, dest ...any) error {
		return s.pool.QueryRow(ctx, query, ws).Scan(dest...)
	}
	// Agents by status.
	rows, err := s.pool.Query(ctx, `
		SELECT status, count(*) FROM agents
		WHERE workspace_id=$1 AND archived_at IS NULL GROUP BY status`, ws)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		o.AgentsByStatus[st] = n
		o.AgentsTotal += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := one(`SELECT count(*) FROM agents WHERE workspace_id=$1 AND archived_at IS NULL
		AND active_version_id IS NOT NULL AND status IN ('ready','idle','busy')`, &o.AgentsReady); err != nil {
		return nil, err
	}
	if err := one(`SELECT
		(SELECT count(*) FROM rooms WHERE workspace_id=$1 AND status='active' AND archived_at IS NULL),
		(SELECT count(*) FROM task_runs WHERE workspace_id=$1 AND status IN ('queued','validating','running','streaming','waiting_approval')),
		(SELECT count(*) FROM workflow_runs WHERE workspace_id=$1 AND status IN ('queued','running')),
		(SELECT count(*) FROM workflows WHERE workspace_id=$1 AND status='published' AND archived_at IS NULL),
		(SELECT count(*) FROM muse_accounts WHERE workspace_id=$1 AND archived_at IS NULL),
		(SELECT count(*) FROM muse_accounts WHERE workspace_id=$1 AND archived_at IS NULL AND connection_status='connected'),
		(SELECT count(*) FROM mcp_servers WHERE workspace_id=$1 AND archived_at IS NULL),
		(SELECT count(*) FROM mcp_servers WHERE workspace_id=$1 AND archived_at IS NULL AND status='connected'),
		(SELECT count(*) FROM mcp_tools WHERE workspace_id=$1),
		(SELECT count(*) FROM mcp_tools WHERE workspace_id=$1 AND enabled),
		(SELECT count(*) FROM approvals WHERE workspace_id=$1 AND status='pending'),
		(SELECT count(*) FROM room_relays WHERE workspace_id=$1 AND created_at > now() - interval '24 hours'),
		(SELECT count(*) FROM messages WHERE workspace_id=$1 AND created_at > now() - interval '24 hours')`,
		&o.RoomsActive, &o.RunsActive, &o.WorkflowRunsActive, &o.WorkflowsPublished,
		&o.AccountsTotal, &o.AccountsConnected, &o.MCPServersTotal, &o.MCPServersConnected,
		&o.MCPToolsTotal, &o.MCPToolsEnabled, &o.PendingApprovals, &o.Relays24h, &o.Messages24h); err != nil {
		return nil, err
	}
	var avgLatency *float64
	if err := one(`SELECT count(*),
		count(*) FILTER (WHERE status IN ('failed','denied','timed_out')),
		avg(duration_ms) FILTER (WHERE duration_ms IS NOT NULL)
		FROM tool_invocations WHERE workspace_id=$1 AND created_at > now() - interval '24 hours'`,
		&o.Invocations24h, &o.InvocationErrors24h, &avgLatency); err != nil {
		return nil, err
	}
	o.AvgLatencyMs = avgLatency
	if o.Invocations24h > 0 {
		rate := float64(o.InvocationErrors24h) / float64(o.Invocations24h) * 100
		o.ErrorRatePercent = &rate
	}
	// Approval-mode distribution over bindings of active versions + egress.
	if err := one(`SELECT
		count(*) FILTER (WHERE b.approval_mode='always'),
		count(*) FILTER (WHERE b.approval_mode='auto'),
		count(*) FILTER (WHERE b.approval_mode='never')
		FROM agent_tool_bindings b
		JOIN agents a ON a.active_version_id = b.agent_version_id
		WHERE b.workspace_id=$1 AND b.enabled`, &o.BindingsApprovalAlways, &o.BindingsApprovalAuto, &o.BindingsApprovalNever); err != nil {
		return nil, err
	}
	if err := one(`SELECT
		count(*) FILTER (WHERE coalesce((egress_policy->>'allow_local')::boolean, false)),
		count(*) FILTER (WHERE jsonb_typeof(egress_policy->'allowed_hosts')='array'
		                   AND jsonb_array_length(egress_policy->'allowed_hosts') > 0)
		FROM mcp_servers WHERE workspace_id=$1 AND archived_at IS NULL`,
		&o.ServersAllowLocal, &o.ServersWithAllowlist); err != nil {
		return nil, err
	}
	settings, err := s.GetWorkspaceSettings(ctx, ws)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if settings != nil {
		o.DestructiveApproval = settings.MCPDestructiveApproval
	} else {
		o.DestructiveApproval = domain.DefaultWorkspaceSettings().MCPDestructiveApproval
	}

	// Agent registry rows.
	arows, err := s.pool.Query(ctx, `
		SELECT a.id, a.display_name, a.slug, a.status, coalesce(a.role_key,''),
		       coalesce(acc.label,''), (acc.quota_snapshot->>'percent_used')::float8,
		       (SELECT count(*) FROM agent_tool_bindings b
		         JOIN mcp_tools t ON t.id=b.tool_id AND t.enabled
		        WHERE b.agent_version_id=a.active_version_id AND b.enabled),
		       a.last_heartbeat_at
		FROM agents a
		LEFT JOIN agent_account_bindings bind
		  ON bind.agent_id=a.id AND bind.enabled AND bind.binding_role='primary'
		LEFT JOIN muse_accounts acc ON acc.id=bind.account_id
		WHERE a.workspace_id=$1 AND a.archived_at IS NULL
		ORDER BY a.display_name LIMIT 100`, ws)
	if err != nil {
		return nil, err
	}
	defer arows.Close()
	for arows.Next() {
		var r domain.GatewayAgentRow
		if err := arows.Scan(&r.ID, &r.Name, &r.Slug, &r.Status, &r.RoleKey,
			&r.AccountLabel, &r.QuotaPercent, &r.ToolsEnabled, &r.LastHeartbeatAt); err != nil {
			return nil, err
		}
		o.Agents = append(o.Agents, r)
	}
	if err := arows.Err(); err != nil {
		return nil, err
	}

	// Sessions: active rooms, active runs, active workflow runs, accounts.
	srows, err := s.pool.Query(ctx, `
		(SELECT 'room', id, name, status,
		        (SELECT count(*) FROM room_members m WHERE m.room_id=rooms.id AND m.is_active)::text || ' agent',
		        updated_at
		   FROM rooms WHERE workspace_id=$1 AND status='active' AND archived_at IS NULL)
		UNION ALL
		(SELECT 'run', r.id, coalesce(a.display_name,'agent'), r.status, 'task run', r.updated_at
		   FROM task_runs r LEFT JOIN agents a ON a.id=r.agent_id
		  WHERE r.workspace_id=$1 AND r.status IN ('queued','validating','running','streaming','waiting_approval'))
		UNION ALL
		(SELECT 'workflow_run', wr.id, coalesce(w.name,'workflow'), wr.status, wr.trigger_source, wr.updated_at
		   FROM workflow_runs wr LEFT JOIN workflows w ON w.id=wr.workflow_id
		  WHERE wr.workspace_id=$1 AND wr.status IN ('queued','running'))
		UNION ALL
		(SELECT 'account', id, label, connection_status, provider_key, updated_at
		   FROM muse_accounts WHERE workspace_id=$1 AND archived_at IS NULL)
		ORDER BY 6 DESC LIMIT 60`, ws)
	if err != nil {
		return nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var r domain.GatewaySessionRow
		if err := srows.Scan(&r.Kind, &r.ID, &r.Name, &r.Status, &r.Detail, &r.UpdatedAt); err != nil {
			return nil, err
		}
		o.Sessions = append(o.Sessions, r)
	}
	if err := srows.Err(); err != nil {
		return nil, err
	}

	// MCP connections.
	mrows, err := s.pool.Query(ctx, `
		SELECT srv.id, srv.name, srv.transport, srv.status, coalesce(srv.endpoint,''),
		       (SELECT count(*) FROM mcp_tools t WHERE t.server_id=srv.id),
		       (SELECT count(*) FROM mcp_tools t WHERE t.server_id=srv.id AND t.enabled),
		       (SELECT count(*) FROM tool_invocations i JOIN mcp_tools t ON t.id=i.tool_id
		         WHERE t.server_id=srv.id AND i.created_at > now() - interval '24 hours'),
		       (SELECT count(*) FROM tool_invocations i JOIN mcp_tools t ON t.id=i.tool_id
		         WHERE t.server_id=srv.id AND i.created_at > now() - interval '24 hours'
		           AND i.status IN ('failed','denied','timed_out')),
		       (SELECT avg(i.duration_ms) FROM tool_invocations i JOIN mcp_tools t ON t.id=i.tool_id
		         WHERE t.server_id=srv.id AND i.created_at > now() - interval '24 hours'
		           AND i.duration_ms IS NOT NULL),
		       srv.last_probe_at,
		       coalesce((srv.egress_policy->>'allow_local')::boolean, false),
		       coalesce(srv.egress_policy->'allowed_hosts', '[]'::jsonb)
		FROM mcp_servers srv
		WHERE srv.workspace_id=$1 AND srv.archived_at IS NULL
		ORDER BY srv.name LIMIT 100`, ws)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var r domain.GatewayMCPRow
		var hostsRaw []byte
		if err := mrows.Scan(&r.ID, &r.Name, &r.Transport, &r.Status, &r.Endpoint,
			&r.ToolsTotal, &r.ToolsEnabled, &r.Invocations24h, &r.Errors24h,
			&r.AvgLatencyMs, &r.LastProbeAt, &r.AllowLocal, &hostsRaw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(hostsRaw, &r.AllowedHosts)
		o.MCPServers = append(o.MCPServers, r)
	}
	return o, mrows.Err()
}

// --- Knowledge ---

const knowledgeSourceSelect = `
	SELECT src.id, src.workspace_id, src.name, src.source_type, src.collection,
	       src.description, src.content, src.status, src.query_hits,
	       (SELECT count(*) FROM knowledge_query_hits h
	         WHERE h.source_id=src.id AND h.created_at > now() - interval '24 hours'),
	       src.last_indexed_at, src.created_at, src.updated_at,
	       (SELECT count(*) FROM knowledge_chunks c WHERE c.source_id=src.id)
	FROM knowledge_sources src`

func scanKnowledgeSource(row rowScanner) (*domain.KnowledgeSource, error) {
	var src domain.KnowledgeSource
	err := row.Scan(&src.ID, &src.WorkspaceID, &src.Name, &src.SourceType, &src.Collection,
		&src.Description, &src.Content, &src.Status, &src.QueryHits, &src.QueryHits24h,
		&src.LastIndexedAt, &src.CreatedAt, &src.UpdatedAt, &src.ChunkCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &src, nil
}

func (s *Store) attachKnowledgeAgents(ctx context.Context, src *domain.KnowledgeSource) error {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.display_name FROM knowledge_source_agents ksa
		JOIN agents a ON a.id=ksa.agent_id
		WHERE ksa.source_id=$1 ORDER BY a.display_name`, src.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	src.AgentIDs = []uuid.UUID{}
	src.AgentNames = []string{}
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		src.AgentIDs = append(src.AgentIDs, id)
		src.AgentNames = append(src.AgentNames, name)
	}
	return rows.Err()
}

func insertKnowledgeChunks(ctx context.Context, tx pgx.Tx, ws, sourceID uuid.UUID, chunks []domain.KnowledgeChunk) error {
	for _, c := range chunks {
		if _, err := tx.Exec(ctx, `
			INSERT INTO knowledge_chunks (workspace_id, source_id, chunk_index, heading, content, token_estimate)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			ws, sourceID, c.ChunkIndex, c.Heading, c.Content, c.TokenEstimate); err != nil {
			return err
		}
	}
	return nil
}

func replaceKnowledgeAgents(ctx context.Context, tx pgx.Tx, ws, sourceID uuid.UUID, agentIDs []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM knowledge_source_agents WHERE source_id=$1`, sourceID); err != nil {
		return err
	}
	for _, aid := range agentIDs {
		tag, err := tx.Exec(ctx, `
			INSERT INTO knowledge_source_agents (workspace_id, source_id, agent_id)
			SELECT $1,$2,id FROM agents WHERE id=$3 AND workspace_id=$1 AND archived_at IS NULL
			ON CONFLICT DO NOTHING`, ws, sourceID, aid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrInvalidInput
		}
	}
	return nil
}

func (s *Store) CreateKnowledgeSource(ctx context.Context, src *domain.KnowledgeSource, chunks []domain.KnowledgeChunk) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `
		INSERT INTO knowledge_sources
		  (id, workspace_id, name, source_type, collection, description, content, status, last_indexed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'indexed',now())`,
		src.ID, src.WorkspaceID, src.Name, src.SourceType, src.Collection,
		src.Description, src.Content); err != nil {
		return err
	}
	if err := insertKnowledgeChunks(ctx, tx, src.WorkspaceID, src.ID, chunks); err != nil {
		return err
	}
	if err := replaceKnowledgeAgents(ctx, tx, src.WorkspaceID, src.ID, src.AgentIDs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListKnowledgeSources(ctx context.Context, ws uuid.UUID, sourceType, status string) ([]domain.KnowledgeSource, error) {
	rows, err := s.pool.Query(ctx, knowledgeSourceSelect+`
		WHERE src.workspace_id=$1
		  AND ($2='' OR src.source_type=$2)
		  AND ($3='' OR src.status=$3)
		ORDER BY src.updated_at DESC LIMIT 200`, ws, sourceType, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeSource{}
	for rows.Next() {
		src, err := scanKnowledgeSource(rows)
		if err != nil {
			return nil, err
		}
		src.Content = "" // list view never ships full bodies
		out = append(out, *src)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.attachKnowledgeAgents(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) GetKnowledgeSource(ctx context.Context, ws, id uuid.UUID) (*domain.KnowledgeSource, error) {
	src, err := scanKnowledgeSource(s.pool.QueryRow(ctx,
		knowledgeSourceSelect+` WHERE src.workspace_id=$1 AND src.id=$2`, ws, id))
	if err != nil {
		return nil, err
	}
	if err := s.attachKnowledgeAgents(ctx, src); err != nil {
		return nil, err
	}
	return src, nil
}

func (s *Store) UpdateKnowledgeSource(ctx context.Context, src *domain.KnowledgeSource) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `
		UPDATE knowledge_sources SET name=$3, source_type=$4, collection=$5,
		       description=$6, status=$7,
		       archived_at = CASE WHEN $7='archived' THEN coalesce(archived_at, now()) ELSE NULL END,
		       updated_at=now()
		WHERE workspace_id=$1 AND id=$2`,
		src.WorkspaceID, src.ID, src.Name, src.SourceType, src.Collection, src.Description, src.Status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	if err := replaceKnowledgeAgents(ctx, tx, src.WorkspaceID, src.ID, src.AgentIDs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ReplaceKnowledgeChunks(ctx context.Context, ws, sourceID uuid.UUID, chunks []domain.KnowledgeChunk) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `DELETE FROM knowledge_chunks WHERE workspace_id=$1 AND source_id=$2`, ws, sourceID); err != nil {
		return err
	}
	if err := insertKnowledgeChunks(ctx, tx, ws, sourceID, chunks); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE knowledge_sources SET last_indexed_at=now(), updated_at=now()
		WHERE workspace_id=$1 AND id=$2`, ws, sourceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *Store) DeleteKnowledgeSource(ctx context.Context, ws, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM knowledge_sources WHERE workspace_id=$1 AND id=$2`, ws, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListKnowledgeChunks(ctx context.Context, ws, sourceID uuid.UUID, limit int) ([]domain.KnowledgeChunk, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.source_id, src.name, c.chunk_index, c.heading, c.content, c.token_estimate
		FROM knowledge_chunks c JOIN knowledge_sources src ON src.id=c.source_id
		WHERE c.workspace_id=$1 AND c.source_id=$2
		ORDER BY c.chunk_index LIMIT $3`, ws, sourceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeChunk{}
	for rows.Next() {
		var c domain.KnowledgeChunk
		if err := rows.Scan(&c.ID, &c.SourceID, &c.SourceName, &c.ChunkIndex,
			&c.Heading, &c.Content, &c.TokenEstimate); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SearchKnowledge(ctx context.Context, ws uuid.UUID, tsQuery string, sourceID, agentID *uuid.UUID, topK int) ([]domain.KnowledgeChunk, error) {
	if topK <= 0 || topK > 20 {
		topK = 5
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.source_id, src.name, c.chunk_index, c.heading, c.content, c.token_estimate,
		       ts_rank_cd(c.search, q) AS rank
		FROM knowledge_chunks c
		JOIN knowledge_sources src ON src.id=c.source_id AND src.status='indexed'
		CROSS JOIN to_tsquery('simple', $2) q
		WHERE c.workspace_id=$1 AND c.search @@ q
		  AND ($3::uuid IS NULL OR c.source_id=$3)
		  AND ($4::uuid IS NULL OR EXISTS (
		        SELECT 1 FROM knowledge_source_agents ksa
		        WHERE ksa.source_id=c.source_id AND ksa.agent_id=$4))
		ORDER BY rank DESC, c.chunk_index ASC
		LIMIT $5`, ws, tsQuery, sourceID, agentID, topK)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeChunk{}
	for rows.Next() {
		var c domain.KnowledgeChunk
		var rank float64
		if err := rows.Scan(&c.ID, &c.SourceID, &c.SourceName, &c.ChunkIndex,
			&c.Heading, &c.Content, &c.TokenEstimate, &rank); err != nil {
			return nil, err
		}
		// Normalize unbounded ts_rank_cd into a 0..1 relevance score.
		c.Score = rank / (rank + 1)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) RecordKnowledgeQuery(ctx context.Context, ws uuid.UUID, sourceID, agentID *uuid.UUID, query string, hitSourceIDs []uuid.UUID, hitCount int, durationMs float64, origin string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `
		INSERT INTO knowledge_queries (workspace_id, source_id, agent_id, query, hit_count, duration_ms, origin)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, ws, sourceID, agentID, query, hitCount, durationMs, origin); err != nil {
		return err
	}
	for _, sid := range hitSourceIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO knowledge_query_hits (workspace_id, source_id) VALUES ($1,$2)`, ws, sid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE knowledge_sources SET query_hits = query_hits + 1 WHERE id=$1`, sid); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) KnowledgeStats(ctx context.Context, ws uuid.UUID) (*domain.KnowledgeStats, error) {
	st := &domain.KnowledgeStats{ByType: map[string]int{}}
	if err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM knowledge_sources WHERE workspace_id=$1 AND status='indexed'),
		(SELECT count(*) FROM agent_skills WHERE workspace_id=$1 AND status='active'),
		(SELECT count(*) FROM knowledge_chunks c JOIN knowledge_sources src ON src.id=c.source_id
		  WHERE c.workspace_id=$1 AND src.status='indexed'),
		(SELECT avg(duration_ms) FROM knowledge_queries WHERE workspace_id=$1),
		(SELECT count(*) FROM knowledge_queries WHERE workspace_id=$1)`,
		ws).Scan(&st.TotalSources, &st.SkillsActive, &st.IndexedChunks,
		&st.AvgRetrievalMs, &st.RetrievalQueries); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT source_type, count(*) FROM knowledge_sources
		WHERE workspace_id=$1 AND status='indexed' GROUP BY source_type`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		st.ByType[t] = n
	}
	return st, rows.Err()
}

func (s *Store) AgentHasKnowledge(ctx context.Context, ws, agentID uuid.UUID) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM knowledge_source_agents ksa
		               JOIN knowledge_sources src ON src.id=ksa.source_id AND src.status='indexed'
		               WHERE ksa.workspace_id=$1 AND ksa.agent_id=$2)`, ws, agentID).Scan(&ok)
	return ok, err
}
