package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// DashboardUseCase aggregates KPI data, agent presence, and the activity feed.
type DashboardUseCase struct {
	repository ports.DashboardRepository
	agents     ports.AgentRepository
	accounts   ports.AccountRepository
}

func NewDashboardUseCase(repository ports.DashboardRepository, agents ports.AgentRepository, accounts ports.AccountRepository) *DashboardUseCase {
	return &DashboardUseCase{repository: repository, agents: agents, accounts: accounts}
}

type AgentPresence struct {
	Agent        domain.Agent
	PersonaName  string
	Status       domain.AgentStatus
	AccountLabel *string
}

type Summary struct {
	Counts   domain.DashboardCounts
	Presence []AgentPresence
	Accounts []domain.MuseAccount
}

// Summary composes registry counts, per-agent presence, and accounts.
func (u *DashboardUseCase) Summary(ctx context.Context, workspaceID uuid.UUID) (*Summary, error) {
	counts, err := u.repository.DashboardCounts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	agents, err := u.agents.ListAgents(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	accounts, err := u.accounts.ListAccounts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	bindings, _ := u.agents.ListBindingsForWorkspace(ctx, workspaceID)

	accByID := map[string]*domain.MuseAccount{}
	for i := range accounts {
		accByID[accounts[i].ID.String()] = &accounts[i]
	}
	primary := map[string]string{}
	for _, b := range bindings {
		if b.Enabled && b.Role == domain.BindingPrimary {
			primary[b.AgentID.String()] = b.AccountID.String()
		}
	}

	presence := make([]AgentPresence, 0, len(agents))
	for _, a := range agents {
		p := AgentPresence{Agent: a, Status: a.Status}
		if a.ActiveVersionID != nil {
			if v, verr := u.agents.GetAgentVersion(ctx, workspaceID, *a.ActiveVersionID); verr == nil {
				p.PersonaName = v.PersonaName
			}
		}
		if accID, ok := primary[a.ID.String()]; ok {
			if acc := accByID[accID]; acc != nil {
				label := acc.Label
				p.AccountLabel = &label
			}
		}
		presence = append(presence, p)
	}

	return &Summary{Counts: counts, Presence: presence, Accounts: accounts}, nil
}

// Activity returns the recent audit-derived activity feed for a workspace.
func (u *DashboardUseCase) Activity(ctx context.Context, workspaceID uuid.UUID, limit int) ([]ports.AuditRow, error) {
	return u.repository.ListRecentAudit(ctx, workspaceID, limit)
}

// AuditPaged returns one filtered page of the workspace audit log.
func (u *DashboardUseCase) AuditPaged(ctx context.Context, workspaceID uuid.UUID, filter ports.AuditFilter, page domain.PageRequest) (domain.PageResult[ports.AuditRow], error) {
	return u.repository.ListAuditPaged(ctx, workspaceID, filter, page)
}
