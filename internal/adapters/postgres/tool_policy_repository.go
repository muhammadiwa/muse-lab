package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// --- Approvals ---

func (s *Store) CreateApproval(ctx context.Context, a *domain.Approval) error {
	a.CreatedAt = time.Now()
	a.UpdatedAt = a.CreatedAt
	if a.Status == "" {
		a.Status = domain.ApprovalPending
	}
	if a.RiskLevel == "" {
		a.RiskLevel = domain.RiskMedium
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO approvals (id, workspace_id, resource_type, resource_id,
			requested_by_agent_id, action_summary, risk_level, status, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.WorkspaceID, string(a.ResourceType), a.ResourceID,
		a.RequestedByAgentID, a.ActionSummary, string(a.RiskLevel), string(a.Status), a.ExpiresAt)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetApproval(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Approval, error) {
	row := s.pool.QueryRow(ctx, approvalSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanApproval(row)
}

func (s *Store) GetApprovalByResource(ctx context.Context, workspaceID uuid.UUID, resourceType domain.ApprovalResourceType, resourceID uuid.UUID) (*domain.Approval, error) {
	row := s.pool.QueryRow(ctx, approvalSelect+`
		WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3
		ORDER BY created_at DESC LIMIT 1`, workspaceID, string(resourceType), resourceID)
	return scanApproval(row)
}

func (s *Store) ListApprovals(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string) ([]domain.Approval, error) {
	var conds strings.Builder
	args := []any{workspaceID}
	conds.WriteString(" WHERE workspace_id = $1")
	add := func(col string, v *string) {
		if v == nil || *v == "" {
			return
		}
		args = append(args, *v)
		fmt.Fprintf(&conds, " AND %s = $%d", col, len(args))
	}
	add("status", status)
	add("risk_level", riskLevel)
	add("resource_type", resourceType)
	conds.WriteString(" ORDER BY created_at DESC LIMIT 200")

	rows, err := s.pool.Query(ctx, approvalSelect+conds.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) ListApprovalsPaged(ctx context.Context, workspaceID uuid.UUID, status, riskLevel, resourceType *string, page domain.PageRequest) (domain.PageResult[domain.Approval], error) {
	page = page.Normalized()
	var conds strings.Builder
	args := []any{workspaceID}
	conds.WriteString(" WHERE workspace_id = $1")
	add := func(col string, v *string) {
		if v == nil || *v == "" {
			return
		}
		args = append(args, *v)
		fmt.Fprintf(&conds, " AND %s = $%d", col, len(args))
	}
	add("status", status)
	add("risk_level", riskLevel)
	add("resource_type", resourceType)

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM approvals"+conds.String(), args...).Scan(&total); err != nil {
		return domain.PageResult[domain.Approval]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := approvalSelect + conds.String() + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[domain.Approval]{}, err
	}
	defer rows.Close()
	var out []domain.Approval
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return domain.PageResult[domain.Approval]{}, err
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Approval]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) DecideApproval(ctx context.Context, workspaceID, id, userID uuid.UUID, status domain.ApprovalStatus, note *string) (*domain.Approval, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE approvals
		SET status = $4, decided_by = $3, decision_note = COALESCE($5, decision_note),
		    decided_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status = 'pending'
		RETURNING `+approvalColumns, workspaceID, id, userID, string(status), note)
	a, err := scanApproval(row)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	return a, err
}

func (s *Store) ExpireApproval(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Approval, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE approvals
		SET status = 'expired', decided_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status = 'pending'
		  AND expires_at IS NOT NULL AND expires_at < now()
		RETURNING `+approvalColumns, workspaceID, id)
	a, err := scanApproval(row)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrConflict
	}
	return a, err
}

// CancelPendingApproval closes one pending approval (step timeout)
// without touching sibling approvals of the same run.
func (s *Store) CancelPendingApproval(ctx context.Context, workspaceID, id uuid.UUID, status domain.ApprovalStatus, note string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE approvals
		SET status = $3, decision_note = $4, decided_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2
		  AND status = 'pending' AND $3 IN ('cancelled', 'expired')`,
		workspaceID, id, string(status), note)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// CancelPendingApprovalsByResource closes orphan pending approvals of
// one resource (e.g. a workflow run that was cancelled, timed out, or
// finished) so they cannot be decided later with no effect. Only
// pending rows move; the decision note records the system reason.
func (s *Store) CancelPendingApprovalsByResource(ctx context.Context, workspaceID uuid.UUID, resourceType domain.ApprovalResourceType, resourceID uuid.UUID, status domain.ApprovalStatus, note string) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE approvals
		SET status = $4, decision_note = $5, decided_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND resource_type = $2 AND resource_id = $3
		  AND status = 'pending' AND $4 IN ('cancelled', 'expired')`,
		workspaceID, string(resourceType), resourceID, string(status), note)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

const approvalColumns = `
	id, workspace_id, resource_type, resource_id, requested_by_agent_id,
	action_summary, risk_level, status, decided_by, decision_note,
	expires_at, created_at, decided_at, updated_at`

const approvalSelect = `SELECT ` + approvalColumns + `
	FROM approvals`

func scanApproval(row rowScanner) (*domain.Approval, error) {
	var a domain.Approval
	var resType, risk, status string
	err := row.Scan(&a.ID, &a.WorkspaceID, &resType, &a.ResourceID, &a.RequestedByAgentID,
		&a.ActionSummary, &risk, &status, &a.DecidedBy, &a.DecisionNote,
		&a.ExpiresAt, &a.CreatedAt, &a.DecidedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.ResourceType = domain.ApprovalResourceType(resType)
	a.RiskLevel = domain.RiskLevel(risk)
	a.Status = domain.ApprovalStatus(status)
	return &a, nil
}

// --- MCP servers ---

func (s *Store) CreateMCPServer(ctx context.Context, srv *domain.MCPServer) error {
	srv.CreatedAt = time.Now()
	srv.UpdatedAt = srv.CreatedAt
	if srv.Status == "" {
		srv.Status = domain.MCPServerDraft
	}
	if srv.TimeoutMs <= 0 {
		srv.TimeoutMs = 15000
	}
	egress, _ := json.Marshal(srv.EgressPolicy)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO mcp_servers (id, workspace_id, name, transport, endpoint, secret_ref_id, status, timeout_ms, egress_policy, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		srv.ID, srv.WorkspaceID, srv.Name, string(srv.Transport), srv.Endpoint, srv.SecretRefID,
		string(srv.Status), srv.TimeoutMs, egress, srv.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetMCPServer(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPServer, error) {
	row := s.pool.QueryRow(ctx, mcpServerSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanMCPServer(row)
}

func (s *Store) GetMCPServerByName(ctx context.Context, workspaceID uuid.UUID, name string) (*domain.MCPServer, error) {
	row := s.pool.QueryRow(ctx, mcpServerSelect+` WHERE workspace_id = $1 AND name = $2 AND archived_at IS NULL`, workspaceID, name)
	return scanMCPServer(row)
}

func (s *Store) ListMCPServers(ctx context.Context, workspaceID uuid.UUID) ([]domain.MCPServer, error) {
	rows, err := s.pool.Query(ctx, mcpServerSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MCPServer
	for rows.Next() {
		srv, err := scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *srv)
	}
	return out, rows.Err()
}

func (s *Store) ListMCPServersPaged(ctx context.Context, workspaceID uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.MCPServer], error) {
	page = page.Normalized()
	where := "WHERE workspace_id = $1 AND archived_at IS NULL"
	args := []any{workspaceID}
	if status != "" {
		args = append(args, status)
		where += fmt.Sprintf(" AND status = $%d", len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM mcp_servers "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.MCPServer]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := mcpServerSelect + " " + where + fmt.Sprintf(" ORDER BY created_at ASC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[domain.MCPServer]{}, err
	}
	defer rows.Close()
	var out []domain.MCPServer
	for rows.Next() {
		srv, err := scanMCPServer(rows)
		if err != nil {
			return domain.PageResult[domain.MCPServer]{}, err
		}
		out = append(out, *srv)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.MCPServer]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) UpdateMCPServer(ctx context.Context, workspaceID, id uuid.UUID, name, transport, endpoint, status *string, timeoutMs *int, egressPolicy map[string]any) error {
	var egress []byte
	if egressPolicy != nil {
		egress, _ = json.Marshal(egressPolicy)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_servers
		SET name = COALESCE($3, name),
		    transport = COALESCE($4, transport),
		    endpoint = COALESCE($5, endpoint),
		    status = COALESCE($6, status),
		    timeout_ms = COALESCE($7, timeout_ms),
		    egress_policy = COALESCE($8, egress_policy),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, name, transport, endpoint, status, timeoutMs, egress)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveMCPServer(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_servers
		SET archived_at = now(), status = 'disabled', updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) SetMCPServerSecretRef(ctx context.Context, workspaceID, id uuid.UUID, secretRefID *uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_servers
		SET secret_ref_id = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, secretRefID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) RecordMCPServerProbe(ctx context.Context, workspaceID, id uuid.UUID, status string, at time.Time, errMsg *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_servers
		SET status = $3, last_probe_at = $4, last_probe_error = $5, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL
		  AND status <> 'disabled'
		  AND (last_probe_at IS NULL OR last_probe_at <= $4)`,
		workspaceID, id, status, at, errMsg)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const mcpServerSelect = `
	SELECT id, workspace_id, name, transport, endpoint, secret_ref_id, status, timeout_ms,
	       egress_policy, last_probe_at, last_probe_error, created_by, created_at, updated_at, archived_at
	FROM mcp_servers`

func scanMCPServer(row rowScanner) (*domain.MCPServer, error) {
	var srv domain.MCPServer
	var transport, status string
	var egress []byte
	err := row.Scan(&srv.ID, &srv.WorkspaceID, &srv.Name, &transport, &srv.Endpoint, &srv.SecretRefID,
		&status, &srv.TimeoutMs, &egress, &srv.LastProbeAt, &srv.LastProbeError, &srv.CreatedBy, &srv.CreatedAt, &srv.UpdatedAt, &srv.ArchivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	srv.Transport = domain.MCPTransport(transport)
	srv.Status = domain.MCPServerStatus(status)
	_ = json.Unmarshal(egress, &srv.EgressPolicy)
	if srv.EgressPolicy == nil {
		srv.EgressPolicy = map[string]any{}
	}
	return &srv, nil
}

// --- MCP tools ---

func (s *Store) CreateMCPTool(ctx context.Context, t *domain.MCPTool) error {
	t.CreatedAt = time.Now()
	t.UpdatedAt = t.CreatedAt
	if t.RiskLevel == "" {
		t.RiskLevel = domain.RiskMedium
	}
	inSchema, _ := json.Marshal(t.InputSchema)
	outSchema, _ := json.Marshal(t.OutputSchema)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO mcp_tools (id, workspace_id, server_id, tool_name, description,
			input_schema, output_schema, enabled, risk_level)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		t.ID, t.WorkspaceID, t.ServerID, t.ToolName, t.Description,
		inSchema, outSchema, t.Enabled, string(t.RiskLevel))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if isForeignKeyViolation(err) {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) GetMCPTool(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MCPTool, error) {
	row := s.pool.QueryRow(ctx, mcpToolSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanMCPTool(row)
}

func (s *Store) ListMCPTools(ctx context.Context, workspaceID, serverID uuid.UUID) ([]domain.MCPTool, error) {
	rows, err := s.pool.Query(ctx, mcpToolSelect+`
		WHERE workspace_id = $1 AND server_id = $2 ORDER BY tool_name ASC`, workspaceID, serverID)
	return scanMCPTools(rows, err)
}

func (s *Store) ListMCPToolsPaged(ctx context.Context, workspaceID, serverID uuid.UUID, enabled *bool, page domain.PageRequest) (domain.PageResult[domain.MCPTool], error) {
	page = page.Normalized()
	where := "WHERE workspace_id = $1 AND server_id = $2"
	args := []any{workspaceID, serverID}
	if enabled != nil {
		args = append(args, *enabled)
		where += fmt.Sprintf(" AND enabled = $%d", len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM mcp_tools "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.MCPTool]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := mcpToolSelect + " " + where + fmt.Sprintf(" ORDER BY tool_name ASC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	items, err := scanMCPTools(rows, err)
	if err != nil {
		return domain.PageResult[domain.MCPTool]{}, err
	}
	return domain.NewPageResult(items, page, total), nil
}

func (s *Store) ListMCPToolsByName(ctx context.Context, workspaceID uuid.UUID, toolName string) ([]domain.MCPTool, error) {
	rows, err := s.pool.Query(ctx, mcpToolSelect+`
		WHERE workspace_id = $1 AND tool_name = $2 ORDER BY created_at ASC`, workspaceID, toolName)
	return scanMCPTools(rows, err)
}

func scanMCPTools(rows pgx.Rows, err error) ([]domain.MCPTool, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MCPTool
	for rows.Next() {
		t, err := scanMCPTool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMCPTool(ctx context.Context, workspaceID, id uuid.UUID, enabled *bool, riskLevel, description *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_tools
		SET enabled = COALESCE($3, enabled),
		    risk_level = COALESCE($4, risk_level),
		    description = COALESCE($5, description),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, enabled, riskLevel, description)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMCPToolSchemas(ctx context.Context, workspaceID, id uuid.UUID, description *string, inputSchema, outputSchema map[string]any) error {
	var inB, outB []byte
	if inputSchema != nil {
		inB, _ = json.Marshal(inputSchema)
	}
	if outputSchema != nil {
		outB, _ = json.Marshal(outputSchema)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE mcp_tools
		SET description = COALESCE($3, description),
		    input_schema = COALESCE($4, input_schema),
		    output_schema = COALESCE($5, output_schema),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, description, inB, outB)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListToolBindings(ctx context.Context, workspaceID, toolID uuid.UUID) ([]domain.ToolBindingInfo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.workspace_id, b.agent_version_id, b.tool_id, b.enabled, b.approval_mode, b.limits, b.created_at, b.updated_at,
		       a.id, a.display_name, v.id, v.version_no, COALESCE(a.active_version_id = v.id, false)
		FROM agent_tool_bindings b
		JOIN agent_versions v ON v.id = b.agent_version_id AND v.workspace_id = b.workspace_id
		JOIN agents a ON a.id = v.agent_id AND a.workspace_id = b.workspace_id
		WHERE b.workspace_id = $1 AND b.tool_id = $2
		ORDER BY a.display_name ASC, v.version_no DESC`, workspaceID, toolID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ToolBindingInfo
	for rows.Next() {
		var info domain.ToolBindingInfo
		var mode string
		var limits []byte
		if err := rows.Scan(&info.Binding.WorkspaceID, &info.Binding.AgentVersionID, &info.Binding.ToolID,
			&info.Binding.Enabled, &mode, &limits, &info.Binding.CreatedAt, &info.Binding.UpdatedAt,
			&info.AgentID, &info.AgentName, &info.AgentVersionID, &info.VersionNo, &info.IsActiveVersion); err != nil {
			return nil, err
		}
		info.Binding.ApprovalMode = domain.ApprovalMode(mode)
		_ = json.Unmarshal(limits, &info.Binding.Limits)
		if info.Binding.Limits == nil {
			info.Binding.Limits = map[string]any{}
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

const mcpToolSelect = `
	SELECT id, workspace_id, server_id, tool_name, description,
	       input_schema, output_schema, enabled, risk_level, created_at, updated_at
	FROM mcp_tools`

func scanMCPTool(row rowScanner) (*domain.MCPTool, error) {
	var t domain.MCPTool
	var risk string
	var inSchema, outSchema []byte
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.ServerID, &t.ToolName, &t.Description,
		&inSchema, &outSchema, &t.Enabled, &risk, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.RiskLevel = domain.RiskLevel(risk)
	_ = json.Unmarshal(inSchema, &t.InputSchema)
	_ = json.Unmarshal(outSchema, &t.OutputSchema)
	return &t, nil
}

// --- Version tool bindings ---

func (s *Store) SetVersionTools(ctx context.Context, workspaceID, versionID uuid.UUID, bindings []domain.AgentToolBinding) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_versions WHERE workspace_id=$1 AND id=$2)`,
		workspaceID, versionID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agent_tool_bindings WHERE agent_version_id=$1`, versionID); err != nil {
		return err
	}
	for i := range bindings {
		b := &bindings[i]
		limits, _ := json.Marshal(b.Limits)
		tag, err := tx.Exec(ctx, `
			INSERT INTO agent_tool_bindings (workspace_id, agent_version_id, tool_id, enabled, approval_mode, limits)
			SELECT $1, $2, $3, $4, $5, $6
			WHERE EXISTS (SELECT 1 FROM mcp_tools WHERE workspace_id=$1 AND id=$3)`,
			workspaceID, versionID, b.ToolID, b.Enabled, string(b.ApprovalMode), limits)
		if err != nil {
			if isUniqueViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrInvalidInput
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListVersionTools(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.AgentToolBinding, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, agent_version_id, tool_id, enabled, approval_mode, limits, created_at, updated_at
		FROM agent_tool_bindings
		WHERE workspace_id=$1 AND agent_version_id=$2
		ORDER BY created_at ASC`, workspaceID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentToolBinding
	for rows.Next() {
		var b domain.AgentToolBinding
		var mode string
		var limits []byte
		if err := rows.Scan(&b.WorkspaceID, &b.AgentVersionID, &b.ToolID, &b.Enabled, &mode, &limits, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.ApprovalMode = domain.ApprovalMode(mode)
		_ = json.Unmarshal(limits, &b.Limits)
		if b.Limits == nil {
			b.Limits = map[string]any{}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) ListVersionToolsPaged(ctx context.Context, workspaceID, versionID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AgentToolBinding], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_tool_bindings WHERE workspace_id=$1 AND agent_version_id=$2`,
		workspaceID, versionID).Scan(&total); err != nil {
		return domain.PageResult[domain.AgentToolBinding]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, agent_version_id, tool_id, enabled, approval_mode, limits, created_at, updated_at
		FROM agent_tool_bindings
		WHERE workspace_id=$1 AND agent_version_id=$2
		ORDER BY created_at ASC LIMIT $3 OFFSET $4`, workspaceID, versionID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.AgentToolBinding]{}, err
	}
	defer rows.Close()
	var out []domain.AgentToolBinding
	for rows.Next() {
		var b domain.AgentToolBinding
		var mode string
		var limits []byte
		if err := rows.Scan(&b.WorkspaceID, &b.AgentVersionID, &b.ToolID, &b.Enabled, &mode, &limits, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return domain.PageResult[domain.AgentToolBinding]{}, err
		}
		b.ApprovalMode = domain.ApprovalMode(mode)
		_ = json.Unmarshal(limits, &b.Limits)
		if b.Limits == nil {
			b.Limits = map[string]any{}
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.AgentToolBinding]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

// --- Tool invocations ---

func (s *Store) CreateToolInvocation(ctx context.Context, inv *domain.ToolInvocation) error {
	inv.CreatedAt = time.Now()
	if inv.Status == "" {
		inv.Status = domain.InvocationPending
	}
	input, _ := json.Marshal(inv.InputRedacted)
	output, _ := json.Marshal(inv.OutputRedacted)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tool_invocations (id, workspace_id, run_id, agent_id, tool_id,
			tool_name, tool_call_id, status, input_redacted, output_redacted,
			duration_ms, error_code, violation, approval_id, trace_id, workflow_run_step_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		inv.ID, inv.WorkspaceID, inv.RunID, inv.AgentID, inv.ToolID,
		inv.ToolName, inv.ToolCallID, string(inv.Status), input, output,
		inv.DurationMs, inv.ErrorCode, inv.Violation, inv.ApprovalID, inv.TraceID,
		inv.WorkflowRunStepID)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetToolInvocation(ctx context.Context, workspaceID, id uuid.UUID) (*domain.ToolInvocation, error) {
	row := s.pool.QueryRow(ctx, invocationSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanInvocation(row)
}

func (s *Store) GetInvocationByToolCall(ctx context.Context, workspaceID, runID uuid.UUID, toolCallID string) (*domain.ToolInvocation, error) {
	row := s.pool.QueryRow(ctx, invocationSelect+`
		WHERE workspace_id = $1 AND run_id = $2 AND tool_call_id = $3`, workspaceID, runID, toolCallID)
	return scanInvocation(row)
}

func (s *Store) UpdateInvocation(ctx context.Context, workspaceID, id uuid.UUID, status domain.ToolInvocationStatus, outputRedacted map[string]any, errorCode *string, violation *bool, approvalID *uuid.UUID, durationMs *int64) error {
	var output []byte
	if outputRedacted != nil {
		output, _ = json.Marshal(outputRedacted)
	}
	terminal := status == domain.InvocationSucceeded || status == domain.InvocationFailed ||
		status == domain.InvocationDenied || status == domain.InvocationTimedOut
	tag, err := s.pool.Exec(ctx, `
		UPDATE tool_invocations
		SET status = $3,
		    output_redacted = COALESCE($4, output_redacted),
		    error_code = COALESCE($5, error_code),
		    violation = COALESCE($6, violation),
		    approval_id = COALESCE($7, approval_id),
		    duration_ms = COALESCE($8, duration_ms),
		    finished_at = CASE WHEN $9 THEN now() ELSE finished_at END
		WHERE workspace_id = $1 AND id = $2`,
		workspaceID, id, string(status), output, errorCode, violation, approvalID, durationMs, terminal)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) CountInvocationsForRun(ctx context.Context, workspaceID, runID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tool_invocations
		WHERE workspace_id = $1 AND run_id = $2`, workspaceID, runID).Scan(&n)
	return n, err
}

func (s *Store) CountInvocationsForRunTool(ctx context.Context, workspaceID, runID, toolID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tool_invocations
		WHERE workspace_id = $1 AND run_id = $2 AND tool_id = $3`, workspaceID, runID, toolID).Scan(&n)
	return n, err
}

func (s *Store) ListInvocations(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID) ([]domain.ToolInvocation, error) {
	query := invocationSelect + ` WHERE workspace_id = $1`
	args := []any{workspaceID}
	if runID != nil {
		query += ` AND run_id = $2`
		args = append(args, *runID)
	}
	query += ` ORDER BY created_at DESC LIMIT 200`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ToolInvocation
	for rows.Next() {
		inv, err := scanInvocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

func (s *Store) ListInvocationsPaged(ctx context.Context, workspaceID uuid.UUID, runID *uuid.UUID, status string, page domain.PageRequest) (domain.PageResult[domain.ToolInvocation], error) {
	page = page.Normalized()
	where := " WHERE workspace_id = $1"
	args := []any{workspaceID}
	if runID != nil {
		where += " AND run_id = $2"
		args = append(args, *runID)
	}
	if status != "" {
		args = append(args, status)
		where += fmt.Sprintf(" AND status = $%d", len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM tool_invocations"+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.ToolInvocation]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	query := invocationSelect + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return domain.PageResult[domain.ToolInvocation]{}, err
	}
	defer rows.Close()
	var out []domain.ToolInvocation
	for rows.Next() {
		inv, err := scanInvocation(rows)
		if err != nil {
			return domain.PageResult[domain.ToolInvocation]{}, err
		}
		out = append(out, *inv)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.ToolInvocation]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

const invocationSelect = `
	SELECT id, workspace_id, run_id, agent_id, tool_id, tool_name, tool_call_id,
	       status, input_redacted, output_redacted, duration_ms, error_code,
	       violation, approval_id, trace_id, created_at, finished_at
	FROM tool_invocations`

func scanInvocation(row rowScanner) (*domain.ToolInvocation, error) {
	var inv domain.ToolInvocation
	var status string
	var input, output []byte
	err := row.Scan(&inv.ID, &inv.WorkspaceID, &inv.RunID, &inv.AgentID, &inv.ToolID,
		&inv.ToolName, &inv.ToolCallID, &status, &input, &output, &inv.DurationMs,
		&inv.ErrorCode, &inv.Violation, &inv.ApprovalID, &inv.TraceID, &inv.CreatedAt, &inv.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	inv.Status = domain.ToolInvocationStatus(status)
	_ = json.Unmarshal(input, &inv.InputRedacted)
	_ = json.Unmarshal(output, &inv.OutputRedacted)
	return &inv, nil
}

var (
	_ ports.ApprovalRepository   = (*Store)(nil)
	_ ports.ToolPolicyRepository = (*Store)(nil)
)
