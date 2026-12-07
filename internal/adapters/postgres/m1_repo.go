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

// --- Secrets ---

func (s *Store) CreateSecretRef(ctx context.Context, r *domain.SecretRef) error {
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO secret_references
			(id, workspace_id, provider, vault_key, secret_type, encrypted_ciphertext,
			 wrapped_data_key, kek_fingerprint, masked_hint, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		r.ID, r.WorkspaceID, r.Provider, r.VaultKey, r.SecretType,
		r.EncryptedCiphertext, r.WrappedDataKey, r.KekFingerprint, r.MaskedHint, r.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetSecretRef(ctx context.Context, id uuid.UUID) (*domain.SecretRef, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, provider, vault_key, secret_type, encrypted_ciphertext,
		       wrapped_data_key, kek_fingerprint, masked_hint, created_by, revoked_at, created_at, updated_at
		FROM secret_references WHERE id = $1`, id)
	var r domain.SecretRef
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.Provider, &r.VaultKey, &r.SecretType,
		&r.EncryptedCiphertext, &r.WrappedDataKey, &r.KekFingerprint, &r.MaskedHint,
		&r.CreatedBy, &r.RevokedAt, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// --- Accounts ---

func (s *Store) CreateAccount(ctx context.Context, a *domain.MuseAccount) error {
	a.CreatedAt = time.Now()
	a.UpdatedAt = a.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO muse_accounts
			(id, workspace_id, provider_key, label, external_subject_hash, display_identity,
			 secret_ref_id, connection_status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		a.ID, a.WorkspaceID, a.ProviderKey, a.Label, a.ExternalSubjectHash, a.DisplayIdentity,
		a.SecretRefID, string(a.ConnectionStatus), a.CreatedBy)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetAccount(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	row := s.pool.QueryRow(ctx, accountSelect+` WHERE workspace_id = $1 AND id = $2`, workspaceID, id)
	return scanAccount(row)
}

func (s *Store) ListAccounts(ctx context.Context, workspaceID uuid.UUID) ([]domain.MuseAccount, error) {
	rows, err := s.pool.Query(ctx, accountSelect+`
		WHERE workspace_id = $1 AND archived_at IS NULL
		ORDER BY created_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MuseAccount
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAccountStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.ConnectionStatus, errorCode *string, quota map[string]any) error {
	quotaJSON, _ := json.Marshal(quota)
	if quota == nil {
		quotaJSON = nil
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = $3,
		    last_error_code = $4,
		    last_error_at = CASE WHEN $4 IS NULL THEN last_error_at ELSE now() END,
		    quota_snapshot = COALESCE($5, quota_snapshot),
		    health_checked_at = now(),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, string(status), errorCode, quotaJSON)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

const accountSelect = `
	SELECT id, workspace_id, provider_key, label, external_subject_hash, display_identity,
	       secret_ref_id, connection_status, health_checked_at, last_error_code, last_error_at,
	       quota_snapshot, created_by, archived_at, created_at, updated_at
	FROM muse_accounts`

func scanAccount(row rowScanner) (*domain.MuseAccount, error) {
	var a domain.MuseAccount
	var status string
	var quota []byte
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.ProviderKey, &a.Label, &a.ExternalSubjectHash,
		&a.DisplayIdentity, &a.SecretRefID, &status, &a.HealthCheckedAt, &a.LastErrorCode,
		&a.LastErrorAt, &quota, &a.CreatedBy, &a.ArchivedAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.ConnectionStatus = domain.ConnectionStatus(status)
	if len(quota) > 0 && string(quota) != "null" {
		_ = json.Unmarshal(quota, &a.QuotaSnapshot)
	}
	return &a, nil
}

// --- Agents ---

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

const agentSelect = `
	SELECT id, workspace_id, slug, display_name, description, avatar_key, role_key,
	       status, active_version_id, created_by, archived_at, created_at, updated_at
	FROM agents`

func scanAgent(row rowScanner) (*domain.Agent, error) {
	var a domain.Agent
	var status string
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.Slug, &a.DisplayName, &a.Description, &a.AvatarKey,
		&a.RoleKey, &status, &a.ActiveVersionID, &a.CreatedBy, &a.ArchivedAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Status = domain.AgentStatus(status)
	return &a, nil
}

// --- Agent versions ---

func (s *Store) CreateAgentVersion(ctx context.Context, v *domain.AgentVersion) error {
	v.CreatedAt = time.Now()
	fb, _ := json.Marshal(v.FallbackPolicy)
	tp, _ := json.Marshal(v.ToolPolicy)
	cp, _ := json.Marshal(v.ContextPolicy)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_versions
			(id, workspace_id, agent_id, version_no, persona_name, persona_description,
			 system_instruction, provider_key, model_key, temperature, max_output_tokens,
			 timeout_seconds, max_concurrency, fallback_policy, tool_policy, context_policy,
			 config_hash, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		v.ID, v.WorkspaceID, v.AgentID, v.VersionNo, v.PersonaName, v.PersonaDescription,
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
	SELECT id, workspace_id, agent_id, version_no, persona_name, persona_description,
	       system_instruction, provider_key, model_key, temperature, max_output_tokens,
	       timeout_seconds, max_concurrency, fallback_policy, tool_policy, context_policy,
	       config_hash, created_by, created_at
	FROM agent_versions`

func scanVersion(row rowScanner) (*domain.AgentVersion, error) {
	var v domain.AgentVersion
	var fb, tp, cp []byte
	err := row.Scan(&v.ID, &v.WorkspaceID, &v.AgentID, &v.VersionNo, &v.PersonaName,
		&v.PersonaDescription, &v.SystemInstruction, &v.ProviderKey, &v.ModelKey,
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
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, agent_id, account_id, binding_role, priority, enabled, created_at
		FROM agent_account_bindings
		WHERE workspace_id=$1 AND agent_id=$2
		ORDER BY binding_role ASC, priority ASC`, workspaceID, agentID)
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

// --- Dashboard ---

func (s *Store) DashboardCounts(ctx context.Context, workspaceID uuid.UUID) (domain.DashboardCounts, error) {
	var c domain.DashboardCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('ready','idle','busy')),
			COUNT(*),
			0, 0
		FROM agents WHERE workspace_id = $1 AND archived_at IS NULL`, workspaceID).
		Scan(&c.ActiveAgents, &c.TotalAgents, &c.ConnectedAccounts, &c.HealthyAccounts)
	if err != nil {
		return c, err
	}
	err = s.pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE connection_status IN ('connected','degraded')),
			COUNT(*) FILTER (WHERE connection_status = 'connected')
		FROM muse_accounts WHERE workspace_id = $1 AND archived_at IS NULL`, workspaceID).
		Scan(&c.ConnectedAccounts, &c.HealthyAccounts)
	return c, err
}
