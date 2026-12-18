package application

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var agentSlugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// AgentUseCase manages agents, immutable versions, skills, account bindings,
// and single-turn test executions (EP-01/S105). Full task dispatch arrives in
// EP-03; TestAgent is the only execution path for now.
type AgentUseCase struct {
	agents    ports.AgentRepository
	accounts  ports.AccountRepository
	secrets   ports.SecretRepository
	vault     ports.Vault
	providers map[string]ports.ProviderAdapter
	audit     *AuditService
	settings  WorkspaceSettingsReader
}

func NewAgentUseCase(
	agents ports.AgentRepository,
	accounts ports.AccountRepository,
	secrets ports.SecretRepository,
	vault ports.Vault,
	audit *AuditService,
	providers ...ports.ProviderAdapter,
) *AgentUseCase {
	reg := make(map[string]ports.ProviderAdapter)
	for _, p := range providers {
		if p != nil {
			reg[p.ProviderKey()] = p
		}
	}
	return &AgentUseCase{
		agents: agents, accounts: accounts, secrets: secrets,
		vault: vault, providers: reg, audit: audit,
	}
}

func (u *AgentUseCase) providerFor(key string) (ports.ProviderAdapter, error) {
	if p, ok := u.providers[key]; ok {
		return p, nil
	}
	return nil, errors.New("provider tidak didukung")
}

type CreateAgentInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Slug        string
	DisplayName string
	Description string
	RoleKey     string
}

func (u *AgentUseCase) Create(ctx context.Context, in CreateAgentInput) (*domain.Agent, error) {
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	name := strings.TrimSpace(in.DisplayName)
	if name == "" || slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
		return nil, domain.ErrInvalidInput
	}
	a := &domain.Agent{
		ID:          uuid.New(),
		WorkspaceID: in.WorkspaceID,
		Slug:        slug,
		DisplayName: name,
		RoleKey:     nilIfEmpty(in.RoleKey),
		Description: nilIfEmpty(in.Description),
		Status:      domain.AgentDraft,
		CreatedBy:   &in.UserID,
	}
	if err := u.agents.CreateAgent(ctx, a); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "agent.created",
		ResourceType: "agent", ResourceID: a.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"slug": slug},
	})
	return a, nil
}

func (u *AgentUseCase) List(ctx context.Context, workspaceID uuid.UUID) ([]domain.Agent, error) {
	return u.agents.ListAgents(ctx, workspaceID)
}

// ListPaged returns one filtered page of agents for the list endpoint.
func (u *AgentUseCase) ListPaged(ctx context.Context, workspaceID uuid.UUID, filter domain.AgentListFilter, page domain.PageRequest) (domain.PageResult[domain.Agent], error) {
	return u.agents.ListAgentsPaged(ctx, workspaceID, filter, page)
}

func (u *AgentUseCase) Get(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Agent, error) {
	return u.agents.GetAgent(ctx, workspaceID, id)
}

type UpdateAgentInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	AgentID     uuid.UUID
	Slug        *string
	DisplayName *string
	Description *string
	RoleKey     *string
}

// Update patches mutable agent fields (S101). Slug changes are validated and
// uniqueness is enforced by the workspace-scoped unique index.
func (u *AgentUseCase) Update(ctx context.Context, in UpdateAgentInput) (*domain.Agent, error) {
	a, err := u.agents.GetAgent(ctx, in.WorkspaceID, in.AgentID)
	if err != nil {
		return nil, err
	}
	if a.ArchivedAt != nil {
		return nil, domain.ErrConflict
	}
	if in.Slug != nil {
		slug := strings.ToLower(strings.TrimSpace(*in.Slug))
		if slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
			return nil, domain.ErrInvalidInput
		}
		in.Slug = &slug
	}
	if in.DisplayName != nil {
		name := strings.TrimSpace(*in.DisplayName)
		if name == "" {
			return nil, domain.ErrInvalidInput
		}
		in.DisplayName = &name
	}
	if in.Description != nil {
		in.Description = nilIfEmpty(*in.Description)
	}
	if in.RoleKey != nil {
		in.RoleKey = nilIfEmpty(*in.RoleKey)
	}
	if err := u.agents.UpdateAgent(ctx, in.WorkspaceID, in.AgentID, in.Slug, in.DisplayName, in.Description, in.RoleKey); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "agent.updated",
		ResourceType: "agent", ResourceID: in.AgentID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return u.agents.GetAgent(ctx, in.WorkspaceID, in.AgentID)
}

// SetStatus applies a lifecycle pause/resume transition (S801). Only
// disabled (pause) and ready (resume) are accepted over this API; other
// presence states remain runtime-driven. Illegal transitions per
// AgentStatus.CanTransition surface as ErrConflict and are audited.
func (u *AgentUseCase) SetStatus(ctx context.Context, workspaceID, userID, agentID uuid.UUID, status string) (*domain.Agent, error) {
	next := domain.AgentStatus(strings.TrimSpace(status))
	if next != domain.AgentDisabled && next != domain.AgentReady {
		return nil, domain.ErrInvalidInput
	}
	a, err := u.agents.GetAgent(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if a.ArchivedAt != nil || !a.Status.CanTransition(next) {
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &workspaceID,
			ActorType:   "user", ActorID: userID.String(), Action: "agent.status.change_denied",
			ResourceType: "agent", ResourceID: agentID.String(), Result: "denied",
			TraceID:  TraceIDFrom(ctx),
			Metadata: map[string]any{"from": string(a.Status), "to": string(next)},
		})
		return nil, domain.ErrConflict
	}
	if a.Status == next {
		return a, nil
	}
	if err := u.agents.UpdateAgentStatus(ctx, workspaceID, agentID, next); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.status.changed",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"from": string(a.Status), "to": string(next)},
	})
	return u.agents.GetAgent(ctx, workspaceID, agentID)
}

// Archive soft-archives an agent (S101): archived_at is set and list views
// exclude it; explicit Get still returns it with status archived.
func (u *AgentUseCase) Archive(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	a, err := u.agents.GetAgent(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if a.ArchivedAt != nil || !a.Status.CanTransition(domain.AgentArchived) {
		return domain.ErrConflict
	}
	if err := u.agents.ArchiveAgent(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.archived",
		ResourceType: "agent", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"from_status": string(a.Status)},
	})
	return nil
}

type CloneAgentInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	SourceID    uuid.UUID
	Slug        string
	DisplayName string
}

// Clone creates a draft copy of an agent with its latest config copied as a
// new draft version. Account bindings are never copied (S101): the clone must
// be bound explicitly after re-validating account authorization.
func (u *AgentUseCase) Clone(ctx context.Context, in CloneAgentInput) (*domain.Agent, error) {
	src, err := u.agents.GetAgent(ctx, in.WorkspaceID, in.SourceID)
	if err != nil {
		return nil, err
	}
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
		return nil, domain.ErrInvalidInput
	}
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		name = strings.TrimSpace(src.DisplayName) + " (copy)"
	}
	clone := &domain.Agent{
		ID:          uuid.New(),
		WorkspaceID: in.WorkspaceID,
		Slug:        slug,
		DisplayName: name,
		Description: src.Description,
		RoleKey:     src.RoleKey,
		Status:      domain.AgentDraft,
		CreatedBy:   &in.UserID,
	}
	if err := u.agents.CreateAgent(ctx, clone); err != nil {
		return nil, err
	}
	versions, err := u.agents.ListAgentVersions(ctx, in.WorkspaceID, src.ID)
	if err != nil {
		return nil, err
	}
	if len(versions) > 0 {
		var srcVer *domain.AgentVersion
		if src.ActiveVersionID != nil {
			for i := range versions {
				if versions[i].ID == *src.ActiveVersionID {
					srcVer = &versions[i]
					break
				}
			}
		}
		if srcVer == nil {
			srcVer = &versions[0] // ListAgentVersions is version_no DESC.
		}
		nv := &domain.AgentVersion{
			ID:                uuid.New(),
			WorkspaceID:       in.WorkspaceID,
			AgentID:           clone.ID,
			VersionNo:         1,
			PersonaName:       srcVer.PersonaName,
			SystemInstruction: srcVer.SystemInstruction,
			ProviderKey:       srcVer.ProviderKey,
			ModelKey:          srcVer.ModelKey,
			Temperature:       srcVer.Temperature,
			MaxOutputTokens:   srcVer.MaxOutputTokens,
			TimeoutSeconds:    srcVer.TimeoutSeconds,
			MaxConcurrency:    srcVer.MaxConcurrency,
			FallbackPolicy:    clonePolicy(srcVer.FallbackPolicy),
			ToolPolicy:        clonePolicy(srcVer.ToolPolicy),
			ContextPolicy:     clonePolicy(srcVer.ContextPolicy),
			CreatedBy:         &in.UserID,
		}
		nv.ConfigHash = nv.ComputeConfigHash()
		if err := u.agents.CreateAgentVersion(ctx, nv); err != nil {
			return nil, err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "agent.cloned",
		ResourceType: "agent", ResourceID: clone.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"source_id": src.ID.String()},
	})
	return clone, nil
}

func clonePolicy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

type CreateVersionInput struct {
	WorkspaceID       uuid.UUID
	UserID            uuid.UUID
	AgentID           uuid.UUID
	PersonaName       string
	SystemInstruction string
	ProviderKey       string
	ModelKey          string
	Temperature       *float64
	MaxOutputTokens   *int
	TimeoutSeconds    int
	MaxConcurrency    int
	FallbackPolicy    map[string]any
	ToolPolicy        map[string]any
	ContextPolicy     map[string]any
}

// CreateVersion appends a new immutable version for the agent. Version
// numbering is max(existing)+1 with retry on unique conflict so concurrent
// creates surface ErrConflict only after retries, never a raw 500 (S102).
func (u *AgentUseCase) CreateVersion(ctx context.Context, in CreateVersionInput) (*domain.AgentVersion, error) {
	if strings.TrimSpace(in.PersonaName) == "" || strings.TrimSpace(in.SystemInstruction) == "" {
		return nil, domain.ErrInvalidInput
	}
	if _, err := u.agents.GetAgent(ctx, in.WorkspaceID, in.AgentID); err != nil {
		return nil, err
	}
	fallback := in.FallbackPolicy
	if fallback == nil {
		fallback = map[string]any{}
	}
	tool := in.ToolPolicy
	if tool == nil {
		tool = map[string]any{}
	}
	contextPol := in.ContextPolicy
	if contextPol == nil {
		contextPol = map[string]any{"max_messages": 30}
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		existing, err := u.agents.ListAgentVersions(ctx, in.WorkspaceID, in.AgentID)
		if err != nil {
			return nil, err
		}
		maxNo := 0
		for _, ev := range existing {
			if ev.VersionNo > maxNo {
				maxNo = ev.VersionNo
			}
		}
		v := &domain.AgentVersion{
			ID:                uuid.New(),
			WorkspaceID:       in.WorkspaceID,
			AgentID:           in.AgentID,
			VersionNo:         maxNo + 1,
			PersonaName:       strings.TrimSpace(in.PersonaName),
			SystemInstruction: in.SystemInstruction,
			ProviderKey:       orDefault(in.ProviderKey, "muse"),
			ModelKey:          orDefault(in.ModelKey, "muse-default"),
			Temperature:       in.Temperature,
			MaxOutputTokens:   in.MaxOutputTokens,
			TimeoutSeconds:    orInt(in.TimeoutSeconds, 900),
			MaxConcurrency:    orInt(in.MaxConcurrency, 1),
			FallbackPolicy:    fallback,
			ToolPolicy:        tool,
			ContextPolicy:     contextPol,
			CreatedBy:         &in.UserID,
		}
		v.ConfigHash = v.ComputeConfigHash()
		if err := u.agents.CreateAgentVersion(ctx, v); err != nil {
			lastErr = err
			if errors.Is(err, domain.ErrConflict) {
				continue
			}
			return nil, err
		}
		u.audit.Record(ctx, &ports.AuditEvent{
			WorkspaceID: &in.WorkspaceID,
			ActorType:   "user", ActorID: in.UserID.String(), Action: "agent.version_created",
			ResourceType: "agent", ResourceID: in.AgentID.String(), Result: "success",
			TraceID:  TraceIDFrom(ctx),
			Metadata: map[string]any{"version_id": v.ID.String(), "version_no": v.VersionNo, "provider_key": v.ProviderKey},
		})
		return v, nil
	}
	return nil, lastErr
}

func (u *AgentUseCase) Versions(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AgentVersion, error) {
	return u.agents.ListAgentVersions(ctx, workspaceID, agentID)
}

func (u *AgentUseCase) VersionsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AgentVersion], error) {
	return u.agents.ListAgentVersionsPaged(ctx, workspaceID, agentID, page)
}

// Publish freezes a version as the agent's active configuration.
func (u *AgentUseCase) Publish(ctx context.Context, workspaceID, userID, agentID, versionID uuid.UUID) error {
	a, err := u.agents.GetAgent(ctx, workspaceID, agentID)
	if err != nil {
		return err
	}
	if a.ArchivedAt != nil || !a.Status.CanTransition(domain.AgentReady) {
		return domain.ErrConflict
	}
	if err := u.agents.PublishAgentVersion(ctx, workspaceID, agentID, versionID); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.version_published",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx), Metadata: map[string]any{"version_id": versionID.String()},
	})
	return nil
}

type BindingInput struct {
	AccountID uuid.UUID
	Role      domain.BindingRole
	Priority  int
	Enabled   *bool // nil means enabled
}

// SetBindings replaces an agent's account bindings, enforcing at most one
// enabled primary binding and workspace-scoped accounts (S201). On conflict
// nothing is written: validation completes before ReplaceBindings runs.
func (u *AgentUseCase) SetBindings(ctx context.Context, workspaceID, userID, agentID uuid.UUID, inputs []BindingInput) error {
	primaries := 0
	bindings := make([]domain.AccountBinding, 0, len(inputs))
	for _, in := range inputs {
		if _, err := u.accounts.GetAccount(ctx, workspaceID, in.AccountID); err != nil {
			return err
		}
		role := in.Role
		if role == "" {
			role = domain.BindingFallback
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		if role == domain.BindingPrimary && enabled {
			primaries++
		}
		bindings = append(bindings, domain.AccountBinding{
			AccountID: in.AccountID, Role: role, Priority: in.Priority, Enabled: enabled,
		})
	}
	if primaries > 1 {
		return domain.ErrConflict
	}
	if err := u.agents.ReplaceBindings(ctx, workspaceID, agentID, bindings); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.bindings_updated",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"count": len(bindings)},
	})
	return nil
}

// CredentialForAccount decrypts one account's stored credential for
// transient provider use (e.g. pushing an approval decision back to
// the provider). The plaintext never leaves the caller stack.
// CredentialAndCallContext returns the account credential plus a ctx
// carrying the account + resolved egress (M8-C), for provider calls
// made outside the worker (approval sentinel). Fail-closed: an
// unresolvable proxy rides in the ctx as EgressErr.
func (u *AgentUseCase) CredentialAndCallContext(ctx context.Context, workspaceID, accountID uuid.UUID) (context.Context, string, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, accountID)
	if err != nil {
		return ctx, "", err
	}
	cred, err := u.credentialForAccount(ctx, acc)
	if err != nil {
		return ctx, "", err
	}
	return providerCallContext(ctx, u.secrets, u.vault, acc), cred, nil
}

func (u *AgentUseCase) CredentialForAccount(ctx context.Context, workspaceID, accountID uuid.UUID) (string, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, accountID)
	if err != nil {
		return "", err
	}
	if acc.SecretRefID == nil {
		return "", domain.ErrNotFound
	}
	stored, err := u.secrets.GetSecretRef(ctx, *acc.SecretRefID)
	if err != nil {
		return "", err
	}
	plain, err := u.vault.Decrypt(stored.EncryptedCiphertext, stored.WrappedDataKey)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Heartbeat records agent presence (S903). It intentionally does not
// audit: heartbeats are high-frequency telemetry, and presence reads
// derive freshness from last_heartbeat_at instead.
func (u *AgentUseCase) Heartbeat(ctx context.Context, workspaceID, agentID uuid.UUID) (*domain.Agent, error) {
	a, err := u.agents.GetAgent(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if a.ArchivedAt != nil {
		return nil, domain.ErrConflict
	}
	if err := u.agents.TouchAgentHeartbeat(ctx, workspaceID, agentID); err != nil {
		return nil, err
	}
	return u.agents.GetAgent(ctx, workspaceID, agentID)
}

// SetSettingsReader wires workspace settings (multi-account strategy).
func (u *AgentUseCase) SetSettingsReader(r WorkspaceSettingsReader) { u.settings = r }

// ResolveBinding picks the account to execute against. One definition of
// usable (M8-B): connected, or degraded past its cooldown; accounts in
// cooldown or with exhausted quota are skipped while an alternative
// exists. Manual strategy (default, S201): usable first, then enabled
// primary, then fallback by priority. Quota-priority strategy (Settings):
// usable first, then lowest measured quota usage (unknown quota last),
// then primary/priority. When nothing is usable the best-ranked account
// is still returned so the worker gate fails honestly
// (account_not_connected / quota_exhausted) instead of no_binding.
func (u *AgentUseCase) ResolveBinding(ctx context.Context, workspaceID, agentID uuid.UUID) (*domain.AccountBinding, *domain.MuseAccount, error) {
	return u.ResolveBindingExcluding(ctx, workspaceID, agentID, nil)
}

// ResolveBindingExcluding is ResolveBinding with an exclusion set (M8-B
// failover: accounts already tried in this run are never re-picked).
func (u *AgentUseCase) ResolveBindingExcluding(ctx context.Context, workspaceID, agentID uuid.UUID, exclude map[uuid.UUID]bool) (*domain.AccountBinding, *domain.MuseAccount, error) {
	all, err := u.agents.ListBindings(ctx, workspaceID, agentID)
	if err != nil {
		return nil, nil, err
	}
	type candidate struct {
		binding domain.AccountBinding
		account *domain.MuseAccount
		quota   float64
		hasQ    bool
		// rank: 0 usable, 1 usable but quota exhausted, 2 not usable
		// (cooldown / degraded-in-cooldown / reconnect / disconnected).
		rank int
	}
	now := time.Now()
	cands := make([]candidate, 0, len(all))
	for _, b := range all {
		if !b.Enabled || exclude[b.AccountID] {
			continue
		}
		acc, aerr := u.accounts.GetAccount(ctx, workspaceID, b.AccountID)
		if aerr != nil {
			continue
		}
		c := candidate{binding: b, account: acc, rank: 2}
		if acc.UsableForRun(now) {
			if acc.QuotaExhausted() {
				c.rank = 1
			} else {
				c.rank = 0
			}
		}
		if acc.QuotaSnapshot != nil {
			switch v := acc.QuotaSnapshot["percent_used"].(type) {
			case float64:
				c.quota, c.hasQ = v, true
			case int:
				c.quota, c.hasQ = float64(v), true
			}
		}
		cands = append(cands, c)
	}
	if len(cands) == 0 {
		return nil, nil, domain.ErrNotFound
	}
	strategy := "manual"
	if u.settings != nil {
		if st, serr := u.settings.GetWorkspaceSettings(ctx, workspaceID); serr == nil {
			strategy = st.MultiAccountStrategy
		}
	}
	manualLess := func(i, j int) bool {
		pi, pj := cands[i].binding.Role == domain.BindingPrimary, cands[j].binding.Role == domain.BindingPrimary
		if pi != pj {
			return pi
		}
		if cands[i].binding.Priority != cands[j].binding.Priority {
			return cands[i].binding.Priority < cands[j].binding.Priority
		}
		return cands[i].binding.CreatedAt.Before(cands[j].binding.CreatedAt)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		if strategy == "quota_priority" {
			if cands[i].hasQ != cands[j].hasQ {
				return cands[i].hasQ
			}
			if cands[i].hasQ && cands[i].quota != cands[j].quota {
				return cands[i].quota < cands[j].quota
			}
		}
		return manualLess(i, j)
	})
	return &cands[0].binding, cands[0].account, nil
}

func (u *AgentUseCase) Bindings(ctx context.Context, workspaceID, agentID uuid.UUID) ([]domain.AccountBinding, error) {
	return u.agents.ListBindings(ctx, workspaceID, agentID)
}

func (u *AgentUseCase) BindingsPaged(ctx context.Context, workspaceID, agentID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.AccountBinding], error) {
	return u.agents.ListBindingsPaged(ctx, workspaceID, agentID, page)
}

// AllBindings returns every binding in the workspace (for list enrichment).
func (u *AgentUseCase) AllBindings(ctx context.Context, workspaceID uuid.UUID) ([]domain.AccountBinding, error) {
	return u.agents.ListBindingsForWorkspace(ctx, workspaceID)
}

// --- Skills (S103) ---

type CreateSkillInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Name        string
	Slug        string
	Description string
	ContentRef  string
}

// validateContentRef enforces the non-executable reference policy: stored
// content references only, never URLs, absolute paths, or script files.
func validateContentRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 512 {
		return false
	}
	if strings.Contains(ref, "://") || strings.HasPrefix(ref, "/") || strings.Contains(ref, "..") {
		return false
	}
	lower := strings.ToLower(ref)
	for _, ext := range []string{".sh", ".bash", ".zsh", ".exe", ".bin", ".dll", ".so", ".py", ".js", ".mjs", ".ts"} {
		if strings.HasSuffix(lower, ext) {
			return false
		}
	}
	return true
}

func (u *AgentUseCase) CreateSkill(ctx context.Context, in CreateSkillInput) (*domain.Skill, error) {
	name := strings.TrimSpace(in.Name)
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if name == "" || slug == "" || len(slug) > 64 || !agentSlugRe.MatchString(slug) {
		return nil, domain.ErrInvalidInput
	}
	if !validateContentRef(in.ContentRef) {
		return nil, domain.ErrInvalidInput
	}
	sk := &domain.Skill{
		ID:          uuid.New(),
		WorkspaceID: in.WorkspaceID,
		Name:        name,
		Slug:        slug,
		Description: nilIfEmpty(in.Description),
		ContentRef:  strings.TrimSpace(in.ContentRef),
		Version:     1,
		Status:      domain.SkillDraft,
	}
	if err := u.agents.CreateSkill(ctx, sk); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "skill.created",
		ResourceType: "skill", ResourceID: sk.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return sk, nil
}

func (u *AgentUseCase) GetSkill(ctx context.Context, workspaceID, id uuid.UUID) (*domain.Skill, error) {
	return u.agents.GetSkill(ctx, workspaceID, id)
}

func (u *AgentUseCase) ListSkills(ctx context.Context, workspaceID uuid.UUID) ([]domain.Skill, error) {
	return u.agents.ListSkills(ctx, workspaceID)
}

func (u *AgentUseCase) ListSkillsPaged(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.Skill], error) {
	return u.agents.ListSkillsPaged(ctx, workspaceID, page)
}

type UpdateSkillInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	SkillID     uuid.UUID
	Name        *string
	Description *string
	ContentRef  *string
	Status      *string
	Version     *int
}

func (u *AgentUseCase) UpdateSkill(ctx context.Context, in UpdateSkillInput) (*domain.Skill, error) {
	sk, err := u.agents.GetSkill(ctx, in.WorkspaceID, in.SkillID)
	if err != nil {
		return nil, err
	}
	if sk.Status == domain.SkillArchived {
		return nil, domain.ErrConflict
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, domain.ErrInvalidInput
		}
		in.Name = &name
	}
	if in.ContentRef != nil {
		if !validateContentRef(*in.ContentRef) {
			return nil, domain.ErrInvalidInput
		}
		ref := strings.TrimSpace(*in.ContentRef)
		in.ContentRef = &ref
	}
	if in.Status != nil {
		switch domain.SkillStatus(*in.Status) {
		case domain.SkillDraft, domain.SkillActive, domain.SkillArchived:
		default:
			return nil, domain.ErrInvalidInput
		}
	}
	if in.Version != nil && *in.Version <= 0 {
		return nil, domain.ErrInvalidInput
	}
	if err := u.agents.UpdateSkill(ctx, in.WorkspaceID, in.SkillID, in.Name, in.Description, in.ContentRef, in.Status, in.Version); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "skill.updated",
		ResourceType: "skill", ResourceID: in.SkillID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return u.agents.GetSkill(ctx, in.WorkspaceID, in.SkillID)
}

func (u *AgentUseCase) ArchiveSkill(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	if _, err := u.agents.GetSkill(ctx, workspaceID, id); err != nil {
		return err
	}
	if err := u.agents.ArchiveSkill(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "skill.archived",
		ResourceType: "skill", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

type VersionSkillInput struct {
	SkillID uuid.UUID
	Enabled *bool
	Config  map[string]any
}

// SetVersionSkills replaces the skill bindings of one version. Published
// (active) versions are immutable and reject binding changes (S102/S103).
func (u *AgentUseCase) SetVersionSkills(ctx context.Context, workspaceID, userID, agentID, versionID uuid.UUID, inputs []VersionSkillInput) ([]domain.VersionSkill, error) {
	a, err := u.agents.GetAgent(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	ver, err := u.agents.GetAgentVersion(ctx, workspaceID, versionID)
	if err != nil {
		return nil, err
	}
	if ver.AgentID != agentID {
		return nil, domain.ErrInvalidInput
	}
	if a.ActiveVersionID != nil && *a.ActiveVersionID == versionID {
		return nil, domain.ErrConflict
	}
	bindings := make([]domain.VersionSkill, 0, len(inputs))
	for _, in := range inputs {
		if _, err := u.agents.GetSkill(ctx, workspaceID, in.SkillID); err != nil {
			return nil, err
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		cfg := in.Config
		if cfg == nil {
			cfg = map[string]any{}
		}
		bindings = append(bindings, domain.VersionSkill{
			AgentVersionID: versionID, SkillID: in.SkillID, Enabled: enabled, Config: cfg,
		})
	}
	if err := u.agents.SetVersionSkills(ctx, workspaceID, versionID, bindings); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "skill.bound",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"version_id": versionID.String(), "count": len(bindings)},
	})
	return u.agents.ListVersionSkills(ctx, workspaceID, versionID)
}

func (u *AgentUseCase) ListVersionSkills(ctx context.Context, workspaceID, versionID uuid.UUID) ([]domain.VersionSkill, error) {
	return u.agents.ListVersionSkills(ctx, workspaceID, versionID)
}

func (u *AgentUseCase) ListVersionSkillsPaged(ctx context.Context, workspaceID, versionID uuid.UUID, page domain.PageRequest) (domain.PageResult[domain.VersionSkill], error) {
	return u.agents.ListVersionSkillsPaged(ctx, workspaceID, versionID, page)
}

// --- Single-turn test execution (S105) ---

type TestAgentResult struct {
	Events []ports.ExecutionEvent
	Usage  map[string]any
}

// TestAgent executes one prompt through the agent's active version and
// resolved account binding without creating a permanent task. Events are
// drained to completion (capped) and returned with the final usage.
func (u *AgentUseCase) TestAgent(ctx context.Context, workspaceID, userID, agentID uuid.UUID, prompt string) (*TestAgentResult, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, domain.ErrInvalidInput
	}
	a, err := u.agents.GetAgent(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	if a.ArchivedAt != nil || a.ActiveVersionID == nil {
		return nil, domain.ErrConflict
	}
	version, err := u.agents.GetAgentVersion(ctx, workspaceID, *a.ActiveVersionID)
	if err != nil {
		return nil, err
	}
	_, acc, err := u.ResolveBinding(ctx, workspaceID, agentID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Validation error naming the real cause: no usable binding.
			return nil, domain.ErrInvalidInput
		}
		return nil, err
	}
	if acc.SecretRefID == nil {
		return nil, domain.ErrInvalidInput
	}
	plain, derr := u.credentialForAccount(ctx, acc)
	if derr != nil {
		return nil, derr
	}
	provider, err := u.providerFor(acc.ProviderKey)
	if err != nil {
		return nil, err
	}
	timeout := version.TimeoutSeconds
	if timeout <= 0 || timeout > 120 {
		timeout = 120
	}
	ectx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	ectx = providerCallContext(ectx, u.secrets, u.vault, acc)
	if plain != "" {
		ectx = ports.WithProviderCredential(ectx, plain)
	}
	stream, err := provider.Execute(ectx, ports.ExecuteRequest{
		AgentVersion:   version,
		SystemPrompt:   version.SystemInstruction,
		UserPrompt:     prompt,
		TimeoutSeconds: timeout,
	})
	if err != nil {
		return nil, err
	}
	result := &TestAgentResult{}
	for len(result.Events) < 500 {
		ev, nerr := stream.Next(ectx)
		if nerr != nil {
			break
		}
		result.Events = append(result.Events, ev)
		if ev.Usage != nil {
			result.Usage = ev.Usage
		}
		if ev.Kind == "done" || ev.Kind == "error" {
			break
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "agent.tested",
		ResourceType: "agent", ResourceID: agentID.String(), Result: "success",
		TraceID:  TraceIDFrom(ctx),
		Metadata: map[string]any{"provider_key": acc.ProviderKey, "events": len(result.Events)},
	})
	return result, nil
}

func nilIfEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func orInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}
