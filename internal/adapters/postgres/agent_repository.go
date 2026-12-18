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

// --- AgentRepository ---

func (s *Store) CreateAgent(ctx context.Context, a *domain.Agent) error {
	a.CreatedAt = time.Now()
	a.UpdatedAt = a.CreatedAt
	if a.Status == "" {
		a.Status = domain.AgentDraft
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agents (id, workspace_id, slug, display_name, description, avatar_key, role_key, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.WorkspaceID, a.Slug, a.DisplayName, a.Description, a.AvatarKey, a.RoleKey, string(a.Status), a.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetAgent(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Agent, error) {
	row := s.pool.QueryRow(ctx, agentSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanAgent(row)
}

func (s *Store) UpdateAgent(ctx context.Context, workspaceID, id uuid.UUID, slug, displayName, description, roleKey *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET slug = COALESCE($3, slug),
		    display_name = COALESCE($4, display_name),
		    description = COALESCE($5, description),
		    role_key = COALESCE($6, role_key),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, slug, displayName, description, roleKey)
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

func (s *Store) UpdateAgentStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.AgentStatus) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET status = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, string(status))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) TouchAgentHeartbeat(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET last_heartbeat_at = now(), updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveAgent(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agents
		SET archived_at = now(), status = 'archived', updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListAgents(ctx context.Context, workspaceID uuid.UUID) ([]domain.Agent, error) {
	rows, err := s.pool.Query(ctx, agentSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL
		ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// agentStatusFilter maps UI filter keys to stored agent statuses.
func agentStatusFilter(status string) []string {
	switch strings.TrimSpace(status) {
	case "":
		return nil
	case "online":
		// Published/active agents, including degraded/error ones that
		// need attention; otherwise they vanish from every tab count.
		return []string{"ready", "idle", "busy", "degraded", "error"}
	case "paused":
		return []string{"disabled"}
	case "draft":
		return []string{"draft"}
	default:
		return []string{status}
	}
}

func (s *Store) ListAgentsPaged(ctx context.Context, workspaceID uuid.UUID, filter domain.AgentListFilter, page domain.PageRequest) (domain.PageResult[domain.Agent], error) {
	page = page.Normalized()
	where := "workspace_id = $1 AND archived_at IS NULL"
	args := []any{workspaceID}
	if statuses := agentStatusFilter(filter.Status); len(statuses) > 0 {
		args = append(args, statuses)
		where += fmt.Sprintf(" AND status = ANY($%d)", len(args))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, "%"+q+"%")
		where += fmt.Sprintf(" AND (display_name ILIKE $%d OR slug ILIKE $%d)", len(args), len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM agents WHERE "+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.Agent]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := s.pool.Query(ctx, agentSelect+" WHERE "+where+
		fmt.Sprintf(" ORDER BY created_at ASC LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return domain.PageResult[domain.Agent]{}, err
	}
	defer rows.Close()
	var out []domain.Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return domain.PageResult[domain.Agent]{}, err
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Agent]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

const agentSelect = `
	SELECT id, workspace_id, slug, display_name, description, avatar_key, role_key,
	       status, active_version_id, created_by, archived_at, created_at, updated_at,
	       last_heartbeat_at
	FROM agents`

func scanAgent(row rowScanner) (*domain.Agent, error) {
	var a domain.Agent
	var status string
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.Slug, &a.DisplayName, &a.Description, &a.AvatarKey,
		&a.RoleKey, &status, &a.ActiveVersionID, &a.CreatedBy, &a.ArchivedAt, &a.CreatedAt, &a.UpdatedAt,
		&a.LastHeartbeatAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Status = domain.AgentStatus(status)
	return &a, nil
}

// --- AgentVersion ---

func (s *Store) CreateAgentVersion(ctx context.Context, v *domain.AgentVersion) error {
	v.CreatedAt = time.Now()
	fb, _ := json.Marshal(v.FallbackPolicy)
	tp, _ := json.Marshal(v.ToolPolicy)
	cp, _ := json.Marshal(v.ContextPolicy)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_versions
			(id, workspace_id, agent_id, version_no, persona_name,
			 system_instruction, provider_key, model_key, temperature, max_output_tokens,
			 timeout_seconds, max_concurrency, fallback_policy, tool_policy, context_policy,
			 config_hash, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		v.ID, v.WorkspaceID, v.AgentID, v.VersionNo, v.PersonaName,
		v.SystemInstruction, v.ProviderKey, v.ModelKey, v.Temperature, v.MaxOutputTokens,
		v.TimeoutSeconds, v.MaxConcurrency, fb, tp, cp, v.ConfigHash, v.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetAgentVersion(ctx context.Context, workspaceID, id uuid.UUID) (*domain.AgentVersion, error) {
	row := s.pool.QueryRow(ctx, versionSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanVersion(row)
}

func (s *Store) ListAgentVersions(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AgentVersion, error) {
	rows, err := s.pool.Query(ctx, versionSelect+`
		WHERE workspace_id = $1 AND agent_id = $2 ORDER BY version_no DESC`, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentVersion
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (s *Store) ListAgentVersionsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AgentVersion], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_versions WHERE workspace_id=$1 AND agent_id=$2`,
		workspaceID, agentID).Scan(&total); err != nil {
		return domain.PageResult[domain.AgentVersion]{}, err
	}
	rows, err := s.pool.Query(ctx, versionSelect+`
		WHERE workspace_id = $1 AND agent_id = $2 ORDER BY version_no DESC LIMIT $3 OFFSET $4`,
		workspaceID, agentID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.AgentVersion]{}, err
	}
	defer rows.Close()
	var out []domain.AgentVersion
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return domain.PageResult[domain.AgentVersion]{}, err
		}
		out = append(out, *v)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.AgentVersion]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) PublishAgentVersion(ctx context.Context, workspaceID, agentID, versionID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var owner uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT agent_id FROM agent_versions WHERE workspace_id=$1 AND id=$2`,
		workspaceID, versionID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	if owner != agentID {
		return domain.ErrInvalidInput
	}

	tag, err := tx.Exec(ctx, `
		UPDATE agents SET active_version_id = $3, status = 'ready', updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, agentID, versionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit(ctx)
}

const versionSelect = `
	SELECT id, workspace_id, agent_id, version_no, persona_name,
	       system_instruction, provider_key, model_key, temperature, max_output_tokens,
	       timeout_seconds, max_concurrency, fallback_policy, tool_policy, context_policy,
	       config_hash, created_by, created_at
	FROM agent_versions`

func scanVersion(row rowScanner) (*domain.AgentVersion, error) {
	var v domain.AgentVersion
	var fb, tp, cp []byte
	err := row.Scan(&v.ID, &v.WorkspaceID, &v.AgentID, &v.VersionNo, &v.PersonaName,
		&v.SystemInstruction, &v.ProviderKey, &v.ModelKey,
		&v.Temperature, &v.MaxOutputTokens, &v.TimeoutSeconds, &v.MaxConcurrency,
		&fb, &tp, &cp, &v.ConfigHash, &v.CreatedBy, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(fb, &v.FallbackPolicy)
	_ = json.Unmarshal(tp, &v.ToolPolicy)
	_ = json.Unmarshal(cp, &v.ContextPolicy)
	return &v, nil
}

// --- Bindings ---

func (s *Store) ReplaceBindings(ctx context.Context, workspaceID, agentID uuid.UUID, bindings []domain.AccountBinding) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM agent_account_bindings WHERE workspace_id=$1 AND agent_id=$2`,
		workspaceID, agentID); err != nil {
		return err
	}
	for i := range bindings {
		b := &bindings[i]
		b.ID = uuid.New()
		b.WorkspaceID = workspaceID
		b.AgentID = agentID
		b.CreatedAt = time.Now()
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_account_bindings (id, workspace_id, agent_id, account_id, binding_role, priority, enabled)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			b.ID, b.WorkspaceID, b.AgentID, b.AccountID, string(b.Role), b.Priority, b.Enabled); err != nil {
			if isUniqueViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListBindings(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AccountBinding, error) {
	rows, err := s.pool.Query(ctx, bindingSelect+` WHERE workspace_id=$1 AND agent_id=$2
		ORDER BY binding_role ASC, priority ASC`, workspaceID, agentID)
	return scanBindings(rows, err)
}

func (s *Store) ListBindingsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AccountBinding], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_account_bindings WHERE workspace_id=$1 AND agent_id=$2`,
		workspaceID, agentID).Scan(&total); err != nil {
		return domain.PageResult[domain.AccountBinding]{}, err
	}
	rows, err := s.pool.Query(ctx, bindingSelect+` WHERE workspace_id=$1 AND agent_id=$2
		ORDER BY binding_role ASC, priority ASC LIMIT $3 OFFSET $4`, workspaceID, agentID, page.PerPage, page.Offset())
	items, err := scanBindings(rows, err)
	if err != nil {
		return domain.PageResult[domain.AccountBinding]{}, err
	}
	return domain.NewPageResult(items, page, total), nil
}

func (s *Store) ListBindingsForWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]domain.AccountBinding, error) {
	rows, err := s.pool.Query(ctx, bindingSelect+` WHERE workspace_id=$1
		ORDER BY binding_role ASC, priority ASC`, workspaceID)
	return scanBindings(rows, err)
}

const bindingSelect = `
	SELECT id, workspace_id, agent_id, account_id, binding_role, priority, enabled, created_at
	FROM agent_account_bindings`

func scanBindings(rows pgx.Rows, err error) ([]domain.AccountBinding, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AccountBinding
	for rows.Next() {
		var b domain.AccountBinding
		var role string
		if err := rows.Scan(&b.ID, &b.WorkspaceID, &b.AgentID, &b.AccountID, &role, &b.Priority, &b.Enabled, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.Role = domain.BindingRole(role)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) ListBindingsForAccount(ctx context.Context, workspaceID, accountID uuid.UUID) ([]domain.AccountBinding, error) {
	rows, err := s.pool.Query(ctx, bindingSelect+` WHERE workspace_id=$1 AND account_id=$2
		ORDER BY binding_role ASC, priority ASC`, workspaceID, accountID)
	return scanBindings(rows, err)
}

func (s *Store) ListBindingsForAccountPaged(ctx context.Context, workspaceID, accountID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AccountBinding], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_account_bindings WHERE workspace_id=$1 AND account_id=$2`,
		workspaceID, accountID).Scan(&total); err != nil {
		return domain.PageResult[domain.AccountBinding]{}, err
	}
	rows, err := s.pool.Query(ctx, bindingSelect+` WHERE workspace_id=$1 AND account_id=$2
		ORDER BY binding_role ASC, priority ASC LIMIT $3 OFFSET $4`, workspaceID, accountID, page.PerPage, page.Offset())
	items, err := scanBindings(rows, err)
	if err != nil {
		return domain.PageResult[domain.AccountBinding]{}, err
	}
	return domain.NewPageResult(items, page, total), nil
}

// --- Skills ---

func (s *Store) CreateSkill(ctx context.Context, sk *domain.Skill) error {
	sk.CreatedAt = time.Now()
	sk.UpdatedAt = sk.CreatedAt
	if sk.Status == "" {
		sk.Status = domain.SkillDraft
	}
	if sk.Version <= 0 {
		sk.Version = 1
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_skills (id, workspace_id, name, slug, description, content_ref, version, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		sk.ID, sk.WorkspaceID, sk.Name, sk.Slug, sk.Description, sk.ContentRef, sk.Version, string(sk.Status))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetSkill(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Skill, error) {
	row := s.pool.QueryRow(ctx, skillSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanSkill(row)
}

func (s *Store) ListSkills(ctx context.Context, workspaceID uuid.UUID) ([]domain.Skill, error) {
	rows, err := s.pool.Query(ctx, skillSelect+`
		WHERE workspace_id = $1 AND status <> 'archived'
		ORDER BY created_at ASC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Skill
	for rows.Next() {
		sk, err := scanSkill(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sk)
	}
	return out, rows.Err()
}

func (s *Store) ListSkillsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Skill], error) {
	page = page.Normalized()
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_skills WHERE workspace_id=$1 AND status <> 'archived'`,
		workspaceID).Scan(&total); err != nil {
		return domain.PageResult[domain.Skill]{}, err
	}
	rows, err := s.pool.Query(ctx, skillSelect+`
		WHERE workspace_id = $1 AND status <> 'archived'
		ORDER BY created_at ASC LIMIT $2 OFFSET $3`, workspaceID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.Skill]{}, err
	}
	defer rows.Close()
	var out []domain.Skill
	for rows.Next() {
		sk, err := scanSkill(rows)
		if err != nil {
			return domain.PageResult[domain.Skill]{}, err
		}
		out = append(out, *sk)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.Skill]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) UpdateSkill(ctx context.Context, workspaceID, id uuid.UUID, name, description, contentRef, status *string, version *int) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_skills
		SET name = COALESCE($3, name),
		    description = COALESCE($4, description),
		    content_ref = COALESCE($5, content_ref),
		    status = COALESCE($6, status),
		    version = COALESCE($7, version),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status <> 'archived'`,
		workspaceID, id, name, description, contentRef, status, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveSkill(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE agent_skills
		SET status = 'archived', updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND status <> 'archived'`, workspaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) SetVersionSkills(ctx context.Context, workspaceID, versionID uuid.UUID, skills []domain.VersionSkill) error {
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
	if _, err := tx.Exec(ctx, `DELETE FROM agent_version_skills WHERE agent_version_id=$1`, versionID); err != nil {
		return err
	}
	for i := range skills {
		vs := &skills[i]
		cfg, _ := json.Marshal(vs.Config)
		tag, err := tx.Exec(ctx, `
			INSERT INTO agent_version_skills (agent_version_id, skill_id, enabled, config)
			SELECT $1, $2, $3, $4
			WHERE EXISTS (SELECT 1 FROM agent_skills WHERE workspace_id=$5 AND id=$2 AND status <> 'archived')`,
			versionID, vs.SkillID, vs.Enabled, cfg, workspaceID)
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

func (s *Store) ListVersionSkills(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.VersionSkill, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT avs.agent_version_id, avs.skill_id, avs.enabled, avs.config, s.name, s.slug, s.status, s.description
		FROM agent_version_skills avs
		JOIN agent_versions v ON v.id = avs.agent_version_id
		JOIN agent_skills s ON s.id = avs.skill_id
		WHERE v.workspace_id=$1 AND avs.agent_version_id=$2
		ORDER BY s.name ASC`, workspaceID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.VersionSkill
	for rows.Next() {
		var vs domain.VersionSkill
		var cfg []byte
		var status string
		if err := rows.Scan(&vs.AgentVersionID, &vs.SkillID, &vs.Enabled, &cfg, &vs.SkillName, &vs.SkillSlug, &status, &vs.SkillDescription); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(cfg, &vs.Config)
		vs.SkillStatus = domain.SkillStatus(status)
		out = append(out, vs)
	}
	return out, rows.Err()
}

func (s *Store) ListVersionSkillsPaged(ctx context.Context, workspaceID, versionID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.VersionSkill], error) {
	page = page.Normalized()
	const from = `
		FROM agent_version_skills avs
		JOIN agent_versions v ON v.id = avs.agent_version_id
		JOIN agent_skills s ON s.id = avs.skill_id
		WHERE v.workspace_id=$1 AND avs.agent_version_id=$2`
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) "+from, workspaceID, versionID).Scan(&total); err != nil {
		return domain.PageResult[domain.VersionSkill]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT avs.agent_version_id, avs.skill_id, avs.enabled, avs.config, s.name, s.slug, s.status, s.description`+from+`
		ORDER BY s.name ASC LIMIT $3 OFFSET $4`, workspaceID, versionID, page.PerPage, page.Offset())
	if err != nil {
		return domain.PageResult[domain.VersionSkill]{}, err
	}
	defer rows.Close()
	var out []domain.VersionSkill
	for rows.Next() {
		var vs domain.VersionSkill
		var cfg []byte
		var status string
		if err := rows.Scan(&vs.AgentVersionID, &vs.SkillID, &vs.Enabled, &cfg, &vs.SkillName, &vs.SkillSlug, &status, &vs.SkillDescription); err != nil {
			return domain.PageResult[domain.VersionSkill]{}, err
		}
		_ = json.Unmarshal(cfg, &vs.Config)
		vs.SkillStatus = domain.SkillStatus(status)
		out = append(out, vs)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.VersionSkill]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

const skillSelect = `
	SELECT id, workspace_id, name, slug, description, content_ref, version, status, created_at, updated_at
	FROM agent_skills`

func scanSkill(row rowScanner) (*domain.Skill, error) {
	var sk domain.Skill
	var status string
	err := row.Scan(&sk.ID, &sk.WorkspaceID, &sk.Name, &sk.Slug, &sk.Description, &sk.ContentRef,
		&sk.Version, &status, &sk.CreatedAt, &sk.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sk.Status = domain.SkillStatus(status)
	return &sk, nil
}

var _ ports.AgentRepository = (*Store)(nil)
