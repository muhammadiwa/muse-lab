package application

import (
	"log/slog"
	"sync"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// OpsUseCase is the M6 operations surface: workflows, analytics,
// notifications, and backup/restore. It composes the existing registries
// and runtime instead of duplicating them; workflow steps execute as
// ordinary tasks/runs through RuntimeUseCase.
type OpsUseCase struct {
	store    ports.OpsStore
	agents   *AgentUseCase
	accounts *AccountUseCase
	runtime  *RuntimeUseCase
	audit    *AuditService
	// vault/secrets store the GitHub trigger HMAC secret envelope-
	// encrypted (same pattern as MCP server credentials).
	vault     ports.Vault
	secrets   ports.SecretRepository
	files     ports.FileStore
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

// SetSecretVault wires the envelope vault used for GitHub trigger
// secrets. Without it the GitHub trigger cannot be enabled.
func (u *OpsUseCase) SetSecretVault(vault ports.Vault, secrets ports.SecretRepository) {
	u.vault = vault
	u.secrets = secrets
}

// SetVAPIDKeys wires optional Web Push credentials. Even with them,
// subscriptions are only stored: no push sender is implemented yet, so
// nothing is sent (foundation only).
func (u *OpsUseCase) SetVAPIDKeys(publicKey, privateKey string) {
	u.vapidPub = publicKey
	u.vapidPriv = privateKey
}

// SetFileStore wires the room attachment byte store for backup DR
// (nil exports room file metadata without bytes, with a warning).
func (u *OpsUseCase) SetFileStore(fs ports.FileStore) { u.files = fs }
