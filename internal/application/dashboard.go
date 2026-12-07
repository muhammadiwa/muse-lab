package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// DashboardService aggregates KPI data for the dashboard. All values come
// from the database — never mocked in production responses.
type DashboardService struct {
	store ports.Store
}

func NewDashboardService(store ports.Store) *DashboardService {
	return &DashboardService{store: store}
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

func (s *DashboardService) Summary(ctx context.Context, workspaceID uuid.UUID) (*Summary, error) {
	counts, err := s.store.DashboardCounts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	agents, err := s.store.ListAgents(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	accounts, err := s.store.ListAccounts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	presence := make([]AgentPresence, 0, len(agents))
	for _, a := range agents {
		p := AgentPresence{Agent: a, Status: a.Status}
		if a.ActiveVersionID != nil {
			if v, verr := s.store.GetAgentVersion(ctx, workspaceID, *a.ActiveVersionID); verr == nil {
				p.PersonaName = v.PersonaName
			}
		}
		if bindings, berr := s.store.ListBindings(ctx, workspaceID, a.ID); berr == nil {
			for _, b := range bindings {
				if b.Role == domain.BindingPrimary && b.Enabled {
					for i := range accounts {
						if accounts[i].ID == b.AccountID {
							label := accounts[i].Label
							p.AccountLabel = &label
						}
					}
				}
			}
		}
		presence = append(presence, p)
	}

	return &Summary{Counts: counts, Presence: presence, Accounts: accounts}, nil
}
