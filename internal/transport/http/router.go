package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Server wires HTTP controllers to application use cases and dependencies.
type Server struct {
	auth      *application.AuthUseCase
	workspace *application.WorkspaceUseCase
	accounts  *application.AccountUseCase
	agents    *application.AgentUseCase
	runtime   *application.RuntimeUseCase
	dashboard *application.DashboardUseCase
	ops       *application.OpsUseCase
	search    *application.SearchUseCase
	tokens    ports.TokenManager
	ready     func(ctx context.Context) error
	log       *slog.Logger
	hardening HardeningOptions
	limiter   *rateLimiter
}

// NewServer constructs the HTTP controller set. `ready` reports dependency
// health for /readyz (postgres ping).
func NewServer(
	auth *application.AuthUseCase,
	workspace *application.WorkspaceUseCase,
	accounts *application.AccountUseCase,
	agents *application.AgentUseCase,
	runtime *application.RuntimeUseCase,
	dashboard *application.DashboardUseCase,
	tokens ports.TokenManager,
	log *slog.Logger,
	ready func(ctx context.Context) error,
) *Server {
	return &Server{
		auth: auth, workspace: workspace, accounts: accounts,
		agents: agents, runtime: runtime, dashboard: dashboard, tokens: tokens, log: log, ready: ready,
		limiter: newRateLimiter(),
	}
}

// SetOps wires the M6 operations use case (workflows, analytics,
// notifications, backup). Optional so existing constructions keep working;
// M6 handlers answer 500 until it is set.
func (s *Server) SetOps(ops *application.OpsUseCase) { s.ops = ops }

// SetSearch wires the M8-A conversation search + export use case.
func (s *Server) SetSearch(search *application.SearchUseCase) { s.search = search }

// SetHardening applies the M7 transport settings (trusted proxy, cookie
// Secure mode, public-endpoint rate limits) from config.
func (s *Server) SetHardening(opts HardeningOptions) { s.hardening = opts }

// Handler returns the fully wired router with middleware.
func (s *Server) Handler(corsOrigins []string) http.Handler {
	r := chi.NewRouter()
	am := &authMiddleware{tokens: s.tokens, checkSession: s.auth.CheckSession}

	r.Use(requestIDMiddleware)
	r.Use(loggerMiddleware(s.log))
	r.Use(recovererMiddleware(s.log))
	r.Use(s.securityHeadersMiddleware)
	r.Use(corsMiddleware(corsOrigins))

	r.Get("/healthz", s.handleLiveness)
	r.Get("/readyz", s.handleReadiness)

	r.Route("/api/v1", func(api chi.Router) {
		authLimit := s.rateLimitIPMiddleware("auth", s.hardening.authPerMinute)
		webhookLimit := s.rateLimitIPMiddleware("webhook", s.hardening.webhookPerMinute)
		api.With(authLimit).Post("/auth/register", s.handleRegister)
		api.With(authLimit).Post("/auth/login", s.handleLogin)
		api.With(authLimit).Post("/auth/refresh", s.handleRefresh)
		api.With(authLimit).Post("/auth/logout", s.handleLogout)
		// Public workflow webhook trigger: authenticated by the
		// per-workflow secret, not a user session.
		api.With(webhookLimit).Post("/hooks/workflows/{workflowId}", s.handleWorkflowWebhook)
		// Public GitHub trigger: authenticated by HMAC-SHA256 signature.
		api.With(webhookLimit).Post("/hooks/github/{workflowId}", s.handleGitHubWebhook)
		// WebSocket upgrade authenticates via single-use ticket (S402),
		// so it lives outside the bearer-protected group.
		api.Get("/ws", s.handleWS)

		api.Group(func(protected chi.Router) {
			protected.Use(am.handler)
			protected.Get("/me", s.handleMe)
			protected.Patch("/me", s.handleUpdateMe)
			protected.Post("/me/password", s.handleChangePassword)
			protected.Get("/me/mfa", s.handleMFAStatus)
			protected.Post("/me/mfa/setup", s.handleMFASetup)
			protected.Post("/me/mfa/enable", s.handleMFAEnable)
			protected.Post("/me/mfa/disable", s.handleMFADisable)

			protected.Get("/gateway/overview", s.handleGatewayOverview)
			protected.Get("/knowledge", s.handleListKnowledge)
			protected.Post("/knowledge", s.handleCreateKnowledge)
			protected.Post("/knowledge/upload", s.handleUploadKnowledge)
			protected.Post("/knowledge/search", s.handleSearchKnowledge)
			protected.Get("/knowledge/{sourceId}", s.handleGetKnowledge)
			protected.Patch("/knowledge/{sourceId}", s.handleUpdateKnowledge)
			protected.Delete("/knowledge/{sourceId}", s.handleDeleteKnowledge)
			protected.Post("/knowledge/{sourceId}/reindex", s.handleReindexKnowledge)
			protected.Get("/settings", s.handleGetSettings)
			protected.Patch("/settings", s.handleUpdateSettings)
			protected.Post("/settings/revoke-sessions", s.handleRevokeSessions)
			protected.Get("/workspaces", s.handleListWorkspaces)
			protected.Post("/workspaces", s.handleCreateWorkspace)
			protected.Get("/workspaces/{workspaceId}", s.handleGetWorkspace)

			protected.Get("/accounts", s.handleListAccounts)
			protected.Post("/accounts/connect", s.handleConnectAccount)
			protected.Get("/accounts/{accountId}", s.handleGetAccount)
			protected.Delete("/accounts/{accountId}", s.handleDeleteAccount)
			protected.Post("/accounts/{accountId}/health-check", s.handleAccountHealthCheck)
			protected.Post("/accounts/{accountId}/reconnect", s.handleAccountReconnect)
			protected.Post("/accounts/{accountId}/disconnect", s.handleAccountDisconnect)
			protected.Get("/accounts/{accountId}/usage", s.handleAccountUsage)
			protected.Get("/accounts/{accountId}/bindings", s.handleAccountBindings)
			protected.Put("/accounts/{accountId}/egress", s.handleUpdateAccountEgress)
			protected.Post("/accounts/{accountId}/egress/test", s.handleTestAccountEgress)

			protected.Get("/agents", s.handleListAgents)
			protected.Post("/agents", s.handleCreateAgent)
			protected.Get("/agents/{agentId}", s.handleGetAgent)
			protected.Patch("/agents/{agentId}", s.handleUpdateAgent)
			protected.Delete("/agents/{agentId}", s.handleDeleteAgent)
			protected.Post("/agents/{agentId}/clone", s.handleCloneAgent)
			protected.Post("/agents/{agentId}/test", s.handleTestAgent)
			protected.Post("/agents/{agentId}/versions", s.handleCreateAgentVersion)
			protected.Get("/agents/{agentId}/versions", s.handleListAgentVersions)
			protected.Post("/agents/{agentId}/publish", s.handlePublishAgent)
			protected.Put("/agents/{agentId}/accounts", s.handleSetBindings)
			protected.Put("/agents/{agentId}/skills", s.handleSetAgentSkills)
			protected.Post("/agents/{agentId}/status", s.handleSetAgentStatus)
			protected.Post("/agents/{agentId}/heartbeat", s.handleAgentHeartbeat)
			protected.Get("/agents/{agentId}/accounts", s.handleListAgentAccounts)
			protected.Get("/agents/{agentId}/versions/{versionId}", s.handleGetAgentVersion)
			protected.Get("/agents/{agentId}/tools", s.handleListAgentTools)
			protected.Get("/agents/{agentId}/skills", s.handleListAgentSkills)
			protected.Get("/agents/{agentId}/tasks", s.handleListAgentTasks)
			protected.Get("/agents/{agentId}/logs", s.handleListAgentLogs)
			protected.Get("/agents/{agentId}/metrics", s.handleGetAgentMetrics)

			protected.Post("/tasks", s.handleCreateTask)
			protected.Get("/tasks/{taskId}", s.handleGetTask)
			protected.Post("/tasks/{taskId}/run", s.handleStartTaskRun)
			protected.Get("/tasks/{taskId}/runs", s.handleListTaskRuns)
			protected.Get("/runs/{runId}", s.handleGetRun)
			protected.Get("/runs/{runId}/events", s.handleListRunEvents)
			protected.Post("/runs/{runId}/cancel", s.handleCancelRun)
			protected.Post("/runs/{runId}/retry", s.handleRetryRun)
			protected.Post("/ws/ticket", s.handleIssueWSTicket)

			protected.Get("/approvals", s.handleListApprovals)
			protected.Get("/approvals/{approvalId}", s.handleGetApproval)
			protected.Patch("/approvals/{approvalId}", s.handleDecideApproval)

			protected.Post("/mcp/servers", s.handleCreateMCPServer)
			protected.Get("/mcp/servers", s.handleListMCPServers)
			protected.Get("/mcp/servers/{serverId}", s.handleGetMCPServer)
			protected.Patch("/mcp/servers/{serverId}", s.handleUpdateMCPServer)
			protected.Delete("/mcp/servers/{serverId}", s.handleDeleteMCPServer)
			protected.Get("/mcp/servers/{serverId}/tools", s.handleListMCPTools)
			protected.Post("/mcp/servers/{serverId}/tools", s.handleCreateMCPTool)
			protected.Patch("/mcp/tools/{toolId}", s.handleUpdateMCPTool)
			protected.Post("/mcp/servers/{serverId}/probe", s.handleProbeMCPServer)
			protected.Post("/mcp/servers/{serverId}/discover", s.handleDiscoverMCPServer)
			protected.Post("/mcp/servers/{serverId}/discover/apply", s.handleApplyDiscovery)
			protected.Put("/mcp/servers/{serverId}/secret", s.handleRotateMCPSecret)
			protected.Post("/mcp/servers/{serverId}/tools/{toolId}/test", s.handleTestMCPTool)
			protected.Get("/mcp/tools/{toolId}/bindings", s.handleListToolBindings)
			protected.Get("/mcp/invocations", s.handleListInvocations)
			protected.Put("/agents/{agentId}/tools", s.handleSetAgentTools)

			protected.Post("/rooms", s.handleCreateRoom)
			protected.Get("/rooms", s.handleListRooms)
			protected.Get("/rooms/{roomId}", s.handleGetRoom)
			protected.Patch("/rooms/{roomId}", s.handleUpdateRoom)
			protected.Delete("/rooms/{roomId}", s.handleDeleteRoom)
			protected.Put("/rooms/{roomId}/members", s.handleSetRoomMembers)
			protected.Post("/rooms/{roomId}/messages", s.handlePostMessage)
			protected.Post("/rooms/{roomId}/files", s.handleUploadRoomFile)
			protected.Get("/rooms/{roomId}/files/{fileId}", s.handleGetRoomFile)
			protected.Get("/rooms/{roomId}/messages", s.handleListMessages)
			protected.Post("/rooms/{roomId}/messages/{messageId}/reply", s.handleReplyMessage)
			protected.Get("/rooms/{roomId}/activity", s.handleRoomActivity)
			protected.Post("/rooms/{roomId}/relay", s.handlePostRelay)
			protected.Get("/tasks/{taskId}/orchestration", s.handleGetOrchestration)

			protected.Get("/skills", s.handleListSkills)
			protected.Post("/skills", s.handleCreateSkill)
			protected.Get("/skills/{skillId}", s.handleGetSkill)
			protected.Patch("/skills/{skillId}", s.handleUpdateSkill)
			protected.Delete("/skills/{skillId}", s.handleDeleteSkill)

			protected.Post("/workflows", s.handleCreateWorkflow)
			protected.Post("/workflows/from-template", s.handleCreateWorkflowFromTemplate)
			protected.Get("/workflows", s.handleListWorkflows)
			protected.Get("/workflows/{workflowId}", s.handleGetWorkflow)
			protected.Patch("/workflows/{workflowId}", s.handleUpdateWorkflow)
			protected.Delete("/workflows/{workflowId}", s.workflowStatusHandler(domain.WorkflowArchived))
			protected.Post("/workflows/{workflowId}/publish", s.workflowStatusHandler(domain.WorkflowPublished))
			protected.Post("/workflows/{workflowId}/unpublish", s.workflowStatusHandler(domain.WorkflowDraft))
			protected.Post("/workflows/{workflowId}/validate", s.handleValidateWorkflow)
			protected.Post("/workflows/{workflowId}/test-run", s.handleTestRunWorkflow)
			protected.Post("/workflows/{workflowId}/partial-run", s.handlePartialRunWorkflow)
			protected.Put("/workflows/{workflowId}/sticky-notes", s.handleReplaceStickyNotes)
			protected.Put("/workflows/{workflowId}/pins/{stepKey}", s.handlePinWorkflowStep)
			protected.Post("/workflows/{workflowId}/pins/{stepKey}/from-last-run", s.handlePinWorkflowStepFromLastRun)
			protected.Delete("/workflows/{workflowId}/pins/{stepKey}", s.handleUnpinWorkflowStep)
			protected.Put("/workflows/{workflowId}/trigger", s.handleSetWorkflowTrigger)
			protected.Put("/workflows/{workflowId}/positions", s.handleUpdateWorkflowPositions)
			protected.Get("/workflows/{workflowId}/revisions", s.handleListWorkflowRevisions)
			protected.Post("/workflows/{workflowId}/runs", s.handleStartWorkflowRun)
			protected.Get("/workflows/{workflowId}/runs", s.handleListWorkflowRuns)
			protected.Get("/workflow-runs/{runId}", s.handleGetWorkflowRun)
			protected.Post("/workflow-runs/{runId}/cancel", s.handleCancelWorkflowRun)
			protected.Post("/workflow-runs/{runId}/retry", s.handleRetryWorkflowRun)

			protected.Post("/backup/export", s.handleBackupExport)
			protected.Post("/backup/import", s.handleBackupImport)
			protected.Get("/backup/history", s.handleBackupHistory)

			protected.Get("/notifications", s.handleListNotifications)
			protected.Get("/notifications/unread-count", s.handleUnreadNotifications)
			protected.Patch("/notifications/{notificationId}/read", s.handleMarkNotificationRead)
			protected.Post("/notifications/read-all", s.handleMarkAllNotificationsRead)
			protected.Post("/notifications/retention/purge", s.handlePurgeNotifications)
			protected.Get("/notifications/push", s.handlePushStatus)
			protected.Post("/notifications/push-subscriptions", s.handleSubscribePush)
			protected.Delete("/notifications/push-subscriptions", s.handleUnsubscribePush)

			protected.Get("/search", s.handleSearch)
			protected.Get("/rooms/{roomId}/export", s.handleExportRoom)
			protected.Get("/tasks/{taskId}/export", s.handleExportTask)
			protected.Get("/workflow-runs/{runId}/export", s.handleExportWorkflowRun)

			protected.Get("/analytics/summary", s.handleAnalyticsSummary)
			protected.Get("/dashboard/summary", s.handleDashboardSummary)
			protected.Get("/activity", s.handleActivity)
			protected.Get("/audit", s.handleAudit)
		})
	})

	// Global request-body ceiling (largest legitimate body is the
	// 72 MiB DR backup import, capped tighter there; room uploads
	// have their own tighter cap).
	return http.MaxBytesHandler(r, 80<<20)
}

// --- Health ---

func (s *Server) handleLiveness(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadiness(w http.ResponseWriter, r *http.Request) {
	if err := s.ready(r.Context()); err != nil {
		writeError(w, r, errReadiness())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
