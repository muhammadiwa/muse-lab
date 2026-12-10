package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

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
}
