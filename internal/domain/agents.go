package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AgentStatus is the lifecycle state of an agent.
type AgentStatus string

const (
	AgentDraft    AgentStatus = "draft"
	AgentReady    AgentStatus = "ready"
	AgentIdle     AgentStatus = "idle"
	AgentBusy     AgentStatus = "busy"
	AgentDegraded AgentStatus = "degraded"
	AgentError    AgentStatus = "error"
	AgentDisabled AgentStatus = "disabled"
	AgentArchived AgentStatus = "archived"
)

// CanTransition reports whether the agent entity may move to next.
// Runtime presence (idle/busy/degraded/error) is driven by EP-03 worker
// heartbeats; archived is terminal. Same-state is allowed (idempotent).
func (s AgentStatus) CanTransition(next AgentStatus) bool {
	if s == next {
		return true
	}
	switch s {
	case AgentDraft:
		return next == AgentReady || next == AgentArchived
	case AgentReady:
		return next == AgentIdle || next == AgentDisabled || next == AgentArchived
	case AgentIdle:
		return next == AgentBusy || next == AgentDegraded || next == AgentError || next == AgentDisabled || next == AgentArchived
	case AgentBusy:
		return next == AgentIdle || next == AgentDegraded || next == AgentError || next == AgentDisabled
	case AgentDegraded:
		return next == AgentIdle || next == AgentError || next == AgentDisabled || next == AgentArchived
	case AgentError:
		return next == AgentIdle || next == AgentDisabled || next == AgentArchived
	case AgentDisabled:
		return next == AgentReady || next == AgentIdle || next == AgentArchived
	}
	return false
}

// HeartbeatFreshWindow bounds how long a heartbeat proves presence
// (S903): a busy agent whose last heartbeat is older than this is no
// longer reported busy.
const HeartbeatFreshWindow = 90 * time.Second

// Presence reports the agent's effective presence at now. Only the busy
// state depends on heartbeat freshness; every other status passes
// through unchanged (pause/resume and lifecycle remain explicit).
func (a *Agent) Presence(now time.Time) AgentStatus {
	if a.Status != AgentBusy {
		return a.Status
	}
	if a.LastHeartbeatAt != nil && now.Sub(*a.LastHeartbeatAt) <= HeartbeatFreshWindow {
		return AgentBusy
	}
	return AgentIdle
}

// Agent is a versioned worker identity within a workspace.
type Agent struct {
	ID              uuid.UUID
	WorkspaceID     uuid.UUID
	Slug            string
	DisplayName     string
	Description     *string
	AvatarKey       *string
	RoleKey         *string
	Status          AgentStatus
	ActiveVersionID *uuid.UUID
	CreatedBy       *uuid.UUID
	ArchivedAt      *time.Time
	LastHeartbeatAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AgentVersion is an immutable configuration snapshot of an agent.
type AgentVersion struct {
	ID                 uuid.UUID
	WorkspaceID        uuid.UUID
	AgentID            uuid.UUID
	VersionNo          int
	PersonaName        string
	PersonaDescription *string
	SystemInstruction  string
	ProviderKey        string
	ModelKey           string
	Temperature        *float64
	MaxOutputTokens    *int
	TimeoutSeconds     int
	MaxConcurrency     int
	FallbackPolicy     map[string]any
	ToolPolicy         map[string]any
	ContextPolicy      map[string]any
	ConfigHash         string
	CreatedBy          *uuid.UUID
	CreatedAt          time.Time
}

// ComputeConfigHash derives a stable hash over the version's full effective
// config, including temperature and every policy document (S102).
func (v *AgentVersion) ComputeConfigHash() string {
	cfg := map[string]any{
		"persona_name":        v.PersonaName,
		"persona_description": v.PersonaDescription,
		"system_instruction":  v.SystemInstruction,
		"provider_key":        v.ProviderKey,
		"model_key":           v.ModelKey,
		"temperature":         v.Temperature,
		"max_output_tokens":   v.MaxOutputTokens,
		"timeout_seconds":     v.TimeoutSeconds,
		"max_concurrency":     v.MaxConcurrency,
		"fallback_policy":     normPolicy(v.FallbackPolicy),
		"tool_policy":         normPolicy(v.ToolPolicy),
		"context_policy":      normPolicy(v.ContextPolicy),
	}
	b, _ := json.Marshal(cfg)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func normPolicy(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// BindingRole distinguishes primary vs fallback account bindings.
type BindingRole string

const (
	BindingPrimary  BindingRole = "primary"
	BindingFallback BindingRole = "fallback"
)

// AccountBinding links an agent to a provider account.
type AccountBinding struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	AgentID     uuid.UUID
	AccountID   uuid.UUID
	Role        BindingRole
	Priority    int
	Enabled     bool
	CreatedAt   time.Time
}

// SkillStatus is the lifecycle of a skill definition.
type SkillStatus string

const (
	SkillDraft    SkillStatus = "draft"
	SkillActive   SkillStatus = "active"
	SkillArchived SkillStatus = "archived"
)

// Skill is a workspace-scoped, non-executable content reference that can be
// bound to agent versions (S103). ContentRef points at stored content; it is
// never code executed directly.
type Skill struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Name        string
	Slug        string
	Description *string
	ContentRef  string
	Version     int
	Status      SkillStatus
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// VersionSkill binds a skill to one immutable agent version.
type VersionSkill struct {
	AgentVersionID uuid.UUID
	SkillID        uuid.UUID
	Enabled        bool
	Config         map[string]any
	SkillName      string
	SkillSlug      string
	SkillStatus    SkillStatus
	// SkillDescription mirrors agent_skills.description for prompt context.
	SkillDescription *string
}

// DashboardCounts aggregates KPI values for the dashboard.
type DashboardCounts struct {
	ActiveAgents      int64
	ConnectedAccounts int64
	TotalAgents       int64
	HealthyAccounts   int64
}
