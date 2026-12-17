package domain

import "time"

// AnalyticsSummary is the M6 usage read model: every number is aggregated
// from live workspace tables over the requested window, nothing is cached
// or estimated.
type AnalyticsSummary struct {
	Days      int
	Since     time.Time
	Generated time.Time

	AccountsTotal      int
	AccountsByStatus   map[string]int
	AvgQuotaPercent    *float64
	AccountsNearLimit  int
	AgentsTotal        int
	AgentsByStatus     map[string]int
	TasksTotal         int
	RunsTotal          int
	RunsByStatus       map[string]int
	RunSuccessRate     *float64 // succeeded / (succeeded+failed), nil when no finished runs
	AvgRunDurationSecs *float64
	WorkflowsTotal     int
	WorkflowsPublished int
	WorkflowRunsByStat map[string]int
	MCPServersTotal    int
	MCPServersByStatus map[string]int
	InvocationsTotal   int
	InvocationsByStat  map[string]int
	InvocationViolates int
	ApprovalsPending   int
	ApprovalsByStatus  map[string]int
	RoomsTotal         int
	MessagesInWindow   int

	DailyRuns   []AnalyticsDay
	AgentRuns   []AnalyticsAgentRuns
	AccountRows []AnalyticsAccount
	TopTools    []AnalyticsToolUse
}

type AnalyticsDay struct {
	Day       string // YYYY-MM-DD
	Succeeded int
	Failed    int
	Other     int
}

type AnalyticsAgentRuns struct {
	AgentID   string
	AgentName string
	Total     int
	Succeeded int
	Failed    int
}

type AnalyticsAccount struct {
	AccountID     string
	Label         string
	ProviderKey   string
	Status        string
	QuotaPercent  *float64
	HealthChecked *time.Time
	BoundAgentCnt int
}

type AnalyticsToolUse struct {
	ToolName  string
	Total     int
	Succeeded int
	Failed    int
	Denied    int
}
