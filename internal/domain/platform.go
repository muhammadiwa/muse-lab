package domain

import (
	"time"

	"github.com/google/uuid"
)

// WorkspaceSettings is the typed view over workspaces.settings (jsonb) plus
// the name/timezone/locale columns. Every field is enforced somewhere real:
// timezone drives workflow schedules, strategy drives account selection,
// destructive approval gates the MCP tool gateway, quota alert creates
// notifications, retention days drives the notification purge default.
// Locale is a stored preference only (the UI is Indonesian today) and is
// labelled as such.
type WorkspaceSettings struct {
	WorkspaceID               uuid.UUID
	Name                      string
	Slug                      string
	Timezone                  string
	Locale                    string
	MultiAccountStrategy      string // manual | quota_priority
	MCPDestructiveApproval    bool
	QuotaAlertEnabled         bool
	QuotaAlertThreshold       int // percent 1..100
	NotificationRetentionDays int
	// M8-B: periodic account health-check intervals (seconds) and the
	// per-run failover account cap.
	HealthCheckLightSeconds int // auth-only check, frequent
	HealthCheckFullSeconds  int // quota+profile check, rare
	FailoverMaxAccounts     int // total accounts one run may try
}

// DefaultWorkspaceSettings returns the defaults applied when a key has
// never been saved. Destructive-tool approval defaults ON (matching the
// Stitch design); quota alert defaults ON at 80%.
func DefaultWorkspaceSettings() WorkspaceSettings {
	return WorkspaceSettings{
		Timezone:                  "Asia/Jakarta",
		Locale:                    "id-ID",
		MultiAccountStrategy:      "manual",
		MCPDestructiveApproval:    true,
		QuotaAlertEnabled:         true,
		QuotaAlertThreshold:       80,
		NotificationRetentionDays: 90,
		HealthCheckLightSeconds:   300,
		HealthCheckFullSeconds:    3600,
		FailoverMaxAccounts:       2,
	}
}

// SettingsFromWorkspace parses the typed settings out of a workspace row.
func SettingsFromWorkspace(w *Workspace) WorkspaceSettings {
	s := DefaultWorkspaceSettings()
	s.WorkspaceID = w.ID
	s.Name = w.Name
	s.Slug = w.Slug
	if w.Timezone != "" {
		s.Timezone = w.Timezone
	}
	if w.Locale != "" {
		s.Locale = w.Locale
	}
	m := w.Settings
	if v, ok := m["multi_account_strategy"].(string); ok && (v == "manual" || v == "quota_priority") {
		s.MultiAccountStrategy = v
	}
	if v, ok := m["mcp_destructive_approval"].(bool); ok {
		s.MCPDestructiveApproval = v
	}
	if v, ok := m["quota_alert_enabled"].(bool); ok {
		s.QuotaAlertEnabled = v
	}
	if v, ok := m["quota_alert_threshold"].(float64); ok && v >= 1 && v <= 100 {
		s.QuotaAlertThreshold = int(v)
	}
	if v, ok := m["notification_retention_days"].(float64); ok && v >= 1 && v <= 3650 {
		s.NotificationRetentionDays = int(v)
	}
	if v, ok := m["health_check_light_seconds"].(float64); ok && v >= 10 && v <= 86400 {
		s.HealthCheckLightSeconds = int(v)
	}
	if v, ok := m["health_check_full_seconds"].(float64); ok && v >= 60 && v <= 604800 {
		s.HealthCheckFullSeconds = int(v)
	}
	if v, ok := m["failover_max_accounts"].(float64); ok && v >= 1 && v <= 5 {
		s.FailoverMaxAccounts = int(v)
	}
	return s
}

// SettingsMap renders the jsonb payload persisted on the workspace row.
func (s WorkspaceSettings) SettingsMap() map[string]any {
	return map[string]any{
		"multi_account_strategy":      s.MultiAccountStrategy,
		"mcp_destructive_approval":    s.MCPDestructiveApproval,
		"quota_alert_enabled":         s.QuotaAlertEnabled,
		"quota_alert_threshold":       s.QuotaAlertThreshold,
		"notification_retention_days": s.NotificationRetentionDays,
		"health_check_light_seconds":  s.HealthCheckLightSeconds,
		"health_check_full_seconds":   s.HealthCheckFullSeconds,
		"failover_max_accounts":       s.FailoverMaxAccounts,
	}
}

// Knowledge source types (Stitch 08 filters minus Agent Skills, which is
// its own existing feature and is only counted/linked here).
const (
	KnowledgeDocument = "document"
	KnowledgePlaybook = "playbook"
	KnowledgeDataset  = "dataset"
	KnowledgeSOP      = "sop"
)

func KnowledgeTypeValid(t string) bool {
	switch t {
	case KnowledgeDocument, KnowledgePlaybook, KnowledgeDataset, KnowledgeSOP:
		return true
	}
	return false
}

// KnowledgeSource is one ingested document/playbook/dataset/SOP.
type KnowledgeSource struct {
	ID            uuid.UUID
	WorkspaceID   uuid.UUID
	Name          string
	SourceType    string
	Collection    string
	Description   string
	Content       string
	Status        string // indexed | archived
	ChunkCount    int
	QueryHits     int64
	QueryHits24h  int64
	LastIndexedAt *time.Time
	AgentIDs      []uuid.UUID
	AgentNames    []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// KnowledgeChunk is one indexed slice of a source.
type KnowledgeChunk struct {
	ID            uuid.UUID
	SourceID      uuid.UUID
	SourceName    string
	ChunkIndex    int
	Heading       string
	Content       string
	TokenEstimate int
	Score         float64 // normalized full-text relevance 0..1 (search only)
}

// KnowledgeStats aggregates the knowledge header cards from real rows.
type KnowledgeStats struct {
	TotalSources     int
	SkillsActive     int
	IndexedChunks    int
	AvgRetrievalMs   *float64 // nil until a retrieval has been measured
	RetrievalQueries int
	ByType           map[string]int
}

// GatewayOverview is the real state of the in-process gateway components
// (Stitch 04 adapted: modular monolith, no invented uptime/latency).
type GatewayOverview struct {
	AgentsTotal         int
	AgentsReady         int // ready/idle/busy with an active version
	AgentsByStatus      map[string]int
	RoomsActive         int
	RunsActive          int // queued/running/parked task runs
	WorkflowRunsActive  int
	WorkflowsPublished  int
	AccountsTotal       int
	AccountsConnected   int
	MCPServersTotal     int
	MCPServersConnected int
	MCPToolsTotal       int
	MCPToolsEnabled     int
	Invocations24h      int
	InvocationErrors24h int
	ErrorRatePercent    *float64 // nil when no invocations in 24h
	AvgLatencyMs        *float64 // nil when no measured invocation duration
	PendingApprovals    int
	Relays24h           int
	Messages24h         int
	// Policy panel (real, enforced).
	DestructiveApproval    bool
	BindingsApprovalAlways int
	BindingsApprovalAuto   int
	BindingsApprovalNever  int
	ServersAllowLocal      int
	ServersWithAllowlist   int
	Agents                 []GatewayAgentRow
	Sessions               []GatewaySessionRow
	MCPServers             []GatewayMCPRow
}

type GatewayAgentRow struct {
	ID              uuid.UUID
	Name            string
	Slug            string
	Status          string
	RoleKey         string
	AccountLabel    string
	QuotaPercent    *float64
	ToolsEnabled    int
	LastHeartbeatAt *time.Time
}

type GatewaySessionRow struct {
	Kind      string // room | run | workflow_run | account
	ID        uuid.UUID
	Name      string
	Status    string
	Detail    string
	UpdatedAt time.Time
}

type GatewayMCPRow struct {
	ID             uuid.UUID
	Name           string
	Transport      string
	Status         string
	Endpoint       string
	ToolsTotal     int
	ToolsEnabled   int
	Invocations24h int
	Errors24h      int
	AvgLatencyMs   *float64
	LastProbeAt    *time.Time
	AllowLocal     bool
	AllowedHosts   []string
}
