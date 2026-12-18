package ports

// OpsStore is the persistence surface the M6 operations use case needs.
// The PostgreSQL Store implements every part; the interface grows with
// each M6 slice (workflows, analytics, notifications, backup).
type OpsStore interface {
	WorkflowRepository
	AnalyticsRepository
	NotificationRepository
	BackupRepository
	AgentRepository
	AccountRepository
	ToolPolicyRepository
	ApprovalRepository
	WorkspaceRepository
	PlatformRepository
}
