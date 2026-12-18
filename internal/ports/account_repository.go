package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// AccountHealthUpdate is one health-scheduler state write (M8-B). It is
// applied atomically so status, cooldown, counters, and the next sweep
// time can never disagree.
type AccountHealthUpdate struct {
	Status              domain.ConnectionStatus
	ErrorCode           *string
	Quota               map[string]any // nil keeps the stored snapshot
	NextCheckAt         *time.Time
	CooldownUntil       *time.Time // nil clears the cooldown
	ConsecutiveFailures int
	LastHealthError     *string
}

// AccountRepository persists provider account connections (workspace-scoped).
type AccountRepository interface {
	CreateAccount(ctx context.Context, a *domain.MuseAccount) error
	GetAccount(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error)
	ListAccounts(ctx context.Context, workspaceID uuid.UUID) ([]domain.MuseAccount, error)
	// ListAccountsPaged returns one page of accounts matching filter.
	ListAccountsPaged(ctx context.Context, workspaceID uuid.UUID, filter domain.AccountListFilter, page domain.PageRequest) (domain.PageResult[domain.MuseAccount], error)
	// AccountListSummary counts all accounts in the workspace (KPI cards).
	AccountListSummary(ctx context.Context, workspaceID uuid.UUID) (domain.AccountListSummary, error)
	UpdateAccountStatus(ctx context.Context, workspaceID, id uuid.UUID, status domain.ConnectionStatus, errorCode *string, quota map[string]any) error
	UpdateAccountConnection(ctx context.Context, workspaceID, id uuid.UUID, subjectHash, displayIdentity *string, secretRefID *uuid.UUID) error
	UpdateAccountProfile(ctx context.Context, workspaceID, id uuid.UUID, label, email *string) error
	ArchiveAccount(ctx context.Context, workspaceID, id uuid.UUID) error
	// UpdateAccountEgress persists the per-account egress policy (M8-C).
	UpdateAccountEgress(ctx context.Context, workspaceID, id uuid.UUID, policy domain.EgressPolicy) error

	// M8-B health scheduler.
	// ListAccountsDueForHealthCheck returns accounts across workspaces
	// whose next_check_at is due (or unset), oldest first, capped.
	ListAccountsDueForHealthCheck(ctx context.Context, now time.Time, limit int) ([]domain.MuseAccount, error)
	// ClaimAccountHealthCheck atomically pushes next_check_at forward so
	// a concurrent/restarted sweep does not double-check the account.
	// Returns false when another sweep already claimed it.
	ClaimAccountHealthCheck(ctx context.Context, workspaceID, id uuid.UUID, claimedUntil time.Time) (bool, error)
	UpdateAccountHealth(ctx context.Context, workspaceID, id uuid.UUID, up AccountHealthUpdate) error
}
