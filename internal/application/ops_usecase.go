package application

import (
	"context"
	"log/slog"
	"sync"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// OpsUseCase is the M6 operations surface: workflows, analytics,
// notifications, and backup/restore. It composes the existing registries
// and runtime instead of duplicating them; workflow steps execute as
// ordinary tasks/runs through RuntimeUseCase.
type OpsUseCase struct {
	store     ports.OpsStore
	agents    *AgentUseCase
	accounts  *AccountUseCase
	runtime   *RuntimeUseCase
	audit     *AuditService
	log       *slog.Logger
	vapidPub  string
	vapidPriv string

	// advanceMu serializes workflow advancement inside this process; the
	// step idempotency keys make a second process safe as well.
	advanceMu sync.Mutex
}

func NewOpsUseCase(
	store ports.OpsStore,
	agents *AgentUseCase,
	accounts *AccountUseCase,
	runtime *RuntimeUseCase,
	audit *AuditService,
	log *slog.Logger,
) *OpsUseCase {
	return &OpsUseCase{store: store, agents: agents, accounts: accounts, runtime: runtime, audit: audit, log: log}
}

// SetVAPIDKeys wires optional Web Push credentials. Without them push
// subscriptions are stored but nothing is sent (foundation only).
func (u *OpsUseCase) SetVAPIDKeys(publicKey, privateKey string) {
	u.vapidPub = publicKey
	u.vapidPriv = privateKey
}

// notifyWorkflowRun is replaced by the notifications slice; kept as a
// no-op seam so workflow terminal handling has one call site.
func (u *OpsUseCase) notifyWorkflowRun(ctx context.Context, run *domain.WorkflowRun, status domain.WorkflowRunStatus, code string) {
}
