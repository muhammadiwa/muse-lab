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

// --- AccountRepository ---

func (s *Store) CreateAccount(ctx context.Context, a *domain.MuseAccount) error {
	a.CreatedAt = time.Now()
	a.UpdatedAt = a.CreatedAt
	_, err := s.pool.Exec(ctx, `
		INSERT INTO muse_accounts
			(id, workspace_id, provider_key, label, external_subject_hash, display_identity,
			 secret_ref_id, connection_status, created_by, email, egress_policy)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		a.ID, a.WorkspaceID, a.ProviderKey, a.Label, a.ExternalSubjectHash, a.DisplayIdentity,
		a.SecretRefID, string(a.ConnectionStatus), a.CreatedBy, a.Email, a.Egress.ToMap())
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetAccount(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	row := s.pool.QueryRow(ctx, accountSelect+` WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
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

func (s *Store) ListAccountsPaged(ctx context.Context, workspaceID uuid.UUID, filter domain.AccountListFilter, page domain.PageRequest) (domain.PageResult[domain.MuseAccount], error) {
	page = page.Normalized()
	where := `workspace_id = $1 AND archived_at IS NULL AND ($2 = '' OR connection_status = $2)`
	args := []any{workspaceID, filter.ConnectionStatus}
	if filter.MinPercentUsed >= 0 {
		args = append(args, filter.MinPercentUsed)
		where += fmt.Sprintf(" AND (quota_snapshot->>'percent_used')::numeric >= $%d", len(args))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, "%"+q+"%")
		where += fmt.Sprintf(" AND (label ILIKE $%d OR email ILIKE $%d OR display_identity ILIKE $%d)", len(args), len(args), len(args))
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM muse_accounts WHERE `+where, args...).Scan(&total); err != nil {
		return domain.PageResult[domain.MuseAccount]{}, err
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := s.pool.Query(ctx, accountSelect+
		" WHERE "+where+fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return domain.PageResult[domain.MuseAccount]{}, err
	}
	defer rows.Close()
	var out []domain.MuseAccount
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return domain.PageResult[domain.MuseAccount]{}, err
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return domain.PageResult[domain.MuseAccount]{}, err
	}
	return domain.NewPageResult(out, page, total), nil
}

func (s *Store) AccountListSummary(ctx context.Context, workspaceID uuid.UUID) (domain.AccountListSummary, error) {
	var sum domain.AccountListSummary
	var avg *int64
	if err := s.pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE connection_status = 'connected'),
			count(*) FILTER (WHERE (quota_snapshot->>'percent_used')::numeric >= 80),
			COALESCE(round(avg((quota_snapshot->>'percent_used')::numeric))::bigint, NULL)
		FROM muse_accounts
		WHERE workspace_id = $1 AND archived_at IS NULL`, workspaceID).
		Scan(&sum.Total, &sum.Connected, &sum.NearLimit, &avg); err != nil {
		return domain.AccountListSummary{}, err
	}
	if avg != nil {
		v := int(*avg)
		sum.AvgQuotaPercent = &v
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM agent_account_bindings b
		JOIN muse_accounts a ON a.id = b.account_id
		WHERE b.workspace_id = $1 AND b.enabled AND a.archived_at IS NULL`, workspaceID).
		Scan(&sum.BoundAgents); err != nil {
		return domain.AccountListSummary{}, err
	}
	return sum, nil
}

func (s *Store) UpdateAccountStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.ConnectionStatus, errorCode *string, quota map[string]any) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = $3,
		    last_error_code = $4::text,
		    last_error_at = CASE WHEN $4::text IS NULL THEN last_error_at ELSE now() END,
		    quota_snapshot = COALESCE($5, quota_snapshot),
		    health_checked_at = now(),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, string(status), errorCode, quota)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateAccountConnection(ctx context.Context, workspaceID, id uuid.UUID, subjectHash, displayIdentity *string, secretRefID *uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET external_subject_hash = COALESCE($3, external_subject_hash),
		    display_identity = COALESCE($4, display_identity),
		    secret_ref_id = COALESCE($5, secret_ref_id),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, subjectHash, displayIdentity, secretRefID)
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

func (s *Store) UpdateAccountProfile(ctx context.Context, workspaceID, id uuid.UUID, label, email *string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET label = COALESCE($3, label),
		    email = COALESCE($4, email),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, label, email)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ArchiveAccount(ctx context.Context, workspaceID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = 'archived',
		    archived_at = now(),
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`, workspaceID, id)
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
	       quota_snapshot, created_by, archived_at, created_at, updated_at, email,
	       next_check_at, cooldown_until, consecutive_failures, last_health_error,
	       egress_policy
	FROM muse_accounts`

func scanAccount(row rowScanner) (*domain.MuseAccount, error) {
	var a domain.MuseAccount
	var status string
	var quota []byte
	var egress []byte
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.ProviderKey, &a.Label, &a.ExternalSubjectHash,
		&a.DisplayIdentity, &a.SecretRefID, &status, &a.HealthCheckedAt, &a.LastErrorCode,
		&a.LastErrorAt, &quota, &a.CreatedBy, &a.ArchivedAt, &a.CreatedAt, &a.UpdatedAt, &a.Email,
		&a.NextCheckAt, &a.CooldownUntil, &a.ConsecutiveFailures, &a.LastHealthError,
		&egress)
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
	// Egress policy is sanitized on read: only allowlisted keys survive,
	// so nothing secret-shaped planted in the column can leak onward.
	a.Egress = domain.DirectEgress()
	if len(egress) > 0 && string(egress) != "null" {
		var m map[string]any
		if json.Unmarshal(egress, &m) == nil {
			a.Egress = domain.EgressPolicyFromMap(m)
		}
	}
	return &a, nil
}

// --- M8-B health scheduler ---

// Unhealthy accounts sort first so a newly degraded account is rechecked
// promptly even when many healthy accounts are also due.
func (s *Store) ListAccountsDueForHealthCheck(ctx context.Context, now time.Time, limit int) ([]domain.MuseAccount, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, accountSelect+`
		WHERE archived_at IS NULL
		  AND connection_status IN ('connected','degraded','reconnect_required')
		  AND (next_check_at IS NULL OR next_check_at <= $1)
		ORDER BY CASE connection_status
		           WHEN 'degraded' THEN 0
		           WHEN 'reconnect_required' THEN 1
		           ELSE 2 END,
		         next_check_at ASC NULLS FIRST, created_at ASC
		LIMIT $2`, now, limit)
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

func (s *Store) ClaimAccountHealthCheck(ctx context.Context, workspaceID, id uuid.UUID, claimedUntil time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET next_check_at = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL
		  AND connection_status IN ('connected','degraded','reconnect_required')
		  AND (next_check_at IS NULL OR next_check_at <= now())`,
		workspaceID, id, claimedUntil)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *Store) UpdateAccountHealth(ctx context.Context, workspaceID, id uuid.UUID, up ports.AccountHealthUpdate) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET connection_status = $3,
		    last_error_code = $4::text,
		    last_error_at = CASE WHEN $4::text IS NULL THEN last_error_at ELSE now() END,
		    quota_snapshot = COALESCE($5, quota_snapshot),
		    health_checked_at = now(),
		    next_check_at = $6,
		    cooldown_until = $7,
		    consecutive_failures = $8,
		    last_health_error = $9::text,
		    updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, string(up.Status), up.ErrorCode, up.Quota,
		up.NextCheckAt, up.CooldownUntil, up.ConsecutiveFailures, up.LastHealthError)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

var _ ports.AccountRepository = (*Store)(nil)

// UpdateAccountEgress persists the sanitized egress policy (M8-C). The
// map form carries metadata + vault reference only, never credentials.
func (s *Store) UpdateAccountEgress(ctx context.Context, workspaceID, id uuid.UUID, policy domain.EgressPolicy) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE muse_accounts
		SET egress_policy = $3, updated_at = now()
		WHERE workspace_id = $1 AND id = $2 AND archived_at IS NULL`,
		workspaceID, id, policy.ToMap())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
