package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

// ComputeConfigHash derives a stable hash over the version's effective config.
func (v *AgentVersion) ComputeConfigHash() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%d|%d|%d",
		v.PersonaName, orEmpty(v.PersonaDescription), v.SystemInstruction,
		v.ProviderKey+"."+v.ModelKey, v.TimeoutSeconds, v.MaxConcurrency,
		intOrZero(v.MaxOutputTokens))
	return hex.EncodeToString(h.Sum(nil))
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func intOrZero(i *int) int {
	if i == nil {
		return 0
	}
	return *i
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

// DashboardCounts aggregates KPI values for the dashboard.
type DashboardCounts struct {
	ActiveAgents      int64
	ConnectedAccounts int64
	TotalAgents       int64
	HealthyAccounts   int64
}
