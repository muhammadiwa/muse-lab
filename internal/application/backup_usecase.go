package application

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// Workspace backup (M6): encrypted export of the workspace definition
// (skills, agents + active version, MCP servers/tools, workflows, account
// metadata) and merge-import that upserts by natural key and never deletes.
//
// Secret decision: vault secrets are NEVER exported — neither plaintext nor
// ciphertext (the KEK lives outside the DB and differs per install).
// Accounts and MCP servers are restored without credentials; the operator
// reconnects accounts / re-enters server secrets after restore. Workflow
// trigger secrets follow the same rule: trigger configuration is exported
// and restored inactive (no secret, no schedule slot) with an explicit
// warning, and the workflow stays draft until reactivated. The report
// counts how many secrets were skipped so this is never silent.

// backupPayloadVersion is the payload schema version. Version 1 was
// definitions only; version 2 adds workspace settings, workflow
// draft-vs-live state, and full history (knowledge/rooms/runs/audit).
// Import accepts both.
const backupPayloadVersion = 2

type backupPayload struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	ExportedAt time.Time        `json:"exported_at"`
	Workspace  backupWorkspace  `json:"workspace"`
	Skills     []backupSkill    `json:"skills"`
	Accounts   []backupAccount  `json:"accounts"`
	Agents     []backupAgent    `json:"agents"`
	MCPServers []backupMCP      `json:"mcp_servers"`
	Workflows  []backupWorkflow `json:"workflows"`
	// History holds allowlisted table rows (original UUIDs preserved).
	History map[string][]map[string]any `json:"history,omitempty"`
	// RoomFileBytes maps room_files.id -> base64 bytes (capped; skipped
	// files are named in the export report warnings).
	RoomFileBytes map[string]string `json:"room_file_bytes,omitempty"`
}

type backupWorkspace struct {
	Name     string         `json:"name"`
	Slug     string         `json:"slug"`
	Timezone string         `json:"timezone,omitempty"`
	Locale   string         `json:"locale,omitempty"`
	Settings map[string]any `json:"settings,omitempty"`
}

type backupSkill struct {
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description,omitempty"`
	ContentRef  string  `json:"content_ref"`
	Version     int     `json:"version"`
	Status      string  `json:"status"`
}

type backupAccount struct {
	ProviderKey     string  `json:"provider_key"`
	Label           string  `json:"label"`
	Email           *string `json:"email,omitempty"`
	DisplayIdentity *string `json:"display_identity,omitempty"`
	HasSecret       bool    `json:"has_secret"`
	// Egress is routing metadata only (M8-C): proxy credentials stay
	// in the vault and are never exported; HasProxyCredentials marks
	// that they must be re-entered after restore.
	Egress              *backupEgress `json:"egress,omitempty"`
	HasProxyCredentials bool          `json:"has_proxy_credentials,omitempty"`
}

type backupEgress struct {
	Mode            string `json:"mode"`
	Scheme          string `json:"scheme,omitempty"`
	Host            string `json:"host,omitempty"`
	Port            int    `json:"port,omitempty"`
	Pinned          bool   `json:"pinned,omitempty"`
	ExpectedCountry string `json:"expected_country,omitempty"`
	ExpectedASN     string `json:"expected_asn,omitempty"`
	Note            string `json:"note,omitempty"`
}

type backupAgentVersion struct {
	PersonaName       string         `json:"persona_name"`
	SystemInstruction string         `json:"system_instruction"`
	ProviderKey       string         `json:"provider_key"`
	ModelKey          string         `json:"model_key"`
	Temperature       *float64       `json:"temperature,omitempty"`
	MaxOutputTokens   *int           `json:"max_output_tokens,omitempty"`
	TimeoutSeconds    int            `json:"timeout_seconds"`
	MaxConcurrency    int            `json:"max_concurrency"`
	FallbackPolicy    map[string]any `json:"fallback_policy"`
	ToolPolicy        map[string]any `json:"tool_policy"`
	ContextPolicy     map[string]any `json:"context_policy"`
}

type backupAgentSkill struct {
	Slug    string         `json:"slug"`
	Enabled bool           `json:"enabled"`
	Config  map[string]any `json:"config,omitempty"`
}

type backupAgentTool struct {
	ServerName   string         `json:"server_name"`
	ToolName     string         `json:"tool_name"`
	Enabled      bool           `json:"enabled"`
	ApprovalMode string         `json:"approval_mode"`
	Limits       map[string]any `json:"limits,omitempty"`
}

type backupAgentBinding struct {
	ProviderKey  string `json:"provider_key"`
	AccountLabel string `json:"account_label"`
	Role         string `json:"role"`
	Priority     int    `json:"priority"`
	Enabled      bool   `json:"enabled"`
}

type backupAgent struct {
	ID          string               `json:"id,omitempty"`
	Slug        string               `json:"slug"`
	DisplayName string               `json:"display_name"`
	Description *string              `json:"description,omitempty"`
	RoleKey     *string              `json:"role_key,omitempty"`
	Version     *backupAgentVersion  `json:"version,omitempty"`
	Skills      []backupAgentSkill   `json:"skills"`
	Tools       []backupAgentTool    `json:"tools"`
	Bindings    []backupAgentBinding `json:"bindings"`
}

type backupMCPTool struct {
	ID           string         `json:"id,omitempty"`
	ToolName     string         `json:"tool_name"`
	Description  *string        `json:"description,omitempty"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
	OutputSchema map[string]any `json:"output_schema,omitempty"`
	Enabled      bool           `json:"enabled"`
	RiskLevel    string         `json:"risk_level"`
}

type backupMCP struct {
	Name         string          `json:"name"`
	Transport    string          `json:"transport"`
	Endpoint     *string         `json:"endpoint,omitempty"`
	TimeoutMs    int             `json:"timeout_ms"`
	EgressPolicy map[string]any  `json:"egress_policy"`
	HasSecret    bool            `json:"has_secret"`
	Tools        []backupMCPTool `json:"tools"`
}

type backupWorkflowStep struct {
	StepKey        string   `json:"step_key"`
	Name           string   `json:"name"`
	Kind           string   `json:"kind,omitempty"`
	AgentSlug      string   `json:"agent_slug"`
	PromptTemplate string   `json:"prompt_template"`
	DependsOn      []string `json:"depends_on"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	MaxRetry       int      `json:"max_retry,omitempty"`
	OnError        string   `json:"on_error,omitempty"`
	OutputArtifact *string  `json:"output_artifact,omitempty"`
	// Modern node fields: kind config (MCP/adapter target + arguments,
	// condition/branch/QA-loop wiring), canvas position, retry backoff,
	// and escalation target. Without these a restore silently loses
	// every non-agent node.
	Config              map[string]any `json:"config,omitempty"`
	PosX                float64        `json:"pos_x,omitempty"`
	PosY                float64        `json:"pos_y,omitempty"`
	RetryBackoffSeconds int            `json:"retry_backoff_seconds,omitempty"`
	EscalateTo          *string        `json:"escalate_to,omitempty"`
}

// backupWorkflowTrigger carries trigger configuration without any
// secret: webhook/GitHub secrets are never exported, so a restored
// trigger starts inactive until the operator re-saves it (which mints
// a fresh secret / recomputes the schedule). HasSecret records that a
// secret existed so the restore can warn and count it as skipped.
type backupWorkflowTrigger struct {
	Type                    string   `json:"type"`
	ScheduleKind            *string  `json:"schedule_kind,omitempty"`
	ScheduleTime            *string  `json:"schedule_time,omitempty"`
	ScheduleIntervalMinutes *int     `json:"schedule_interval_minutes,omitempty"`
	ScheduleTimezone        string   `json:"schedule_timezone,omitempty"`
	GitHubEvents            []string `json:"github_events,omitempty"`
	HasSecret               bool     `json:"has_secret,omitempty"`
}

type backupStickyNote struct {
	Text   string  `json:"text"`
	Color  string  `json:"color"`
	PosX   float64 `json:"pos_x"`
	PosY   float64 `json:"pos_y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type backupPinnedData struct {
	StepKey string `json:"step_key"`
	Data    any    `json:"data"`
	Source  string `json:"source,omitempty"`
}

type backupWorkflow struct {
	ID          string               `json:"id,omitempty"`
	Slug        string               `json:"slug"`
	Name        string               `json:"name"`
	Description *string              `json:"description,omitempty"`
	Status      string               `json:"status"`
	Version     int                  `json:"version,omitempty"`
	Steps       []backupWorkflowStep `json:"steps"`
	// Draft-vs-live snapshot (nil when never published).
	PublishedVersion *int                   `json:"published_version,omitempty"`
	PublishedName    *string                `json:"published_name,omitempty"`
	PublishedSteps   []backupWorkflowStep   `json:"published_steps,omitempty"`
	Trigger          *backupWorkflowTrigger `json:"trigger,omitempty"`
	StickyNotes      []backupStickyNote     `json:"sticky_notes,omitempty"`
	PinnedData       []backupPinnedData     `json:"pinned_data,omitempty"`
}

// BackupReport summarizes an export or import for the UI/audit.
type BackupReport struct {
	SkillsCreated    int `json:"skills_created"`
	SkillsUpdated    int `json:"skills_updated"`
	AccountsCreated  int `json:"accounts_created"`
	AccountsExisting int `json:"accounts_existing"`
	AgentsCreated    int `json:"agents_created"`
	AgentsUpdated    int `json:"agents_updated"`
	AgentsUnchanged  int `json:"agents_unchanged"`
	MCPServersUpsert int `json:"mcp_servers_upserted"`
	MCPToolsUpsert   int `json:"mcp_tools_upserted"`
	WorkflowsCreated int `json:"workflows_created"`
	WorkflowsUpdated int `json:"workflows_updated"`
	SecretsSkipped   int `json:"secrets_skipped"`
	// HistoryRows counts exported (export) or newly inserted (import)
	// rows per history table; HistorySkipped counts rows that could
	// not be restored (unresolvable reference / FK failure).
	HistoryRows    map[string]int `json:"history_rows,omitempty"`
	HistorySkipped int            `json:"history_skipped,omitempty"`
	RoomFiles      int            `json:"room_files,omitempty"`
	Warnings       []string       `json:"warnings"`
}

func (r *BackupReport) counts() map[string]any {
	b, _ := json.Marshal(r)
	out := map[string]any{}
	_ = json.Unmarshal(b, &out)
	return out
}

// ExportWorkspace builds the payload and returns the encrypted envelope.
func (u *OpsUseCase) ExportWorkspace(ctx context.Context, workspaceID, userID uuid.UUID, password string) ([]byte, string, *BackupReport, error) {
	if len(password) < 8 {
		return nil, "", nil, domain.ErrInvalidInput
	}
	payload, report, err := u.buildBackupPayload(ctx, workspaceID)
	if err != nil {
		return nil, "", nil, err
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, "", nil, err
	}
	envelope, err := encryptBackup(plain, password)
	if err != nil {
		return nil, "", nil, err
	}
	run := &ports.BackupRun{WorkspaceID: workspaceID, CreatedBy: &userID, Kind: "export", Counts: report.counts()}
	_ = u.store.CreateBackupRun(ctx, run)
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "backup.exported", ResourceType: "workspace", ResourceID: workspaceID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx), Metadata: report.counts(),
	})
	u.notifyWorkspace(ctx, workspaceID, domain.NotifyBackupCompleted,
		"Backup workspace dibuat",
		fmt.Sprintf("%d agent, %d skill, %d workflow, %d server MCP. %d secret tidak diekspor.",
			len(payload.Agents), len(payload.Skills), len(payload.Workflows), len(payload.MCPServers), report.SecretsSkipped),
		"workspace", workspaceID.String(), "/backup",
		"backup_export:"+run.ID.String())
	filename := fmt.Sprintf("muse-lab-backup-%s-%s.json", payload.Workspace.Slug, time.Now().Format("20060102-150405"))
	return envelope, filename, report, nil
}

// backupStepOf converts one workflow step (draft or published snapshot)
// to its portable backup form: agent by slug, MCP server by name.
func backupStepOf(st domain.WorkflowStep, wfSlug string, agentSlugByID map[uuid.UUID]string, serverNameByID map[uuid.UUID]string, report *BackupReport) backupWorkflowStep {
	agentSlug := ""
	if st.AgentID != nil {
		agentSlug = agentSlugByID[*st.AgentID]
	}
	config := map[string]any{}
	for k, v := range st.Config {
		config[k] = v
	}
	if rawID := configString(config, "server_id"); rawID != "" {
		if serverID, perr := uuid.Parse(rawID); perr == nil {
			if name, ok := serverNameByID[serverID]; ok {
				config["server_name"] = name
				delete(config, "server_id")
			} else {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"workflow %s step %s: server MCP %s tidak ditemukan saat export; config server_id dipertahankan apa adanya",
					wfSlug, st.StepKey, rawID))
			}
		}
	}
	return backupWorkflowStep{
		StepKey: st.StepKey, Name: st.Name, Kind: string(st.Kind), AgentSlug: agentSlug,
		PromptTemplate: st.PromptTemplate, DependsOn: st.DependsOn,
		TimeoutSeconds: st.TimeoutSeconds, MaxRetry: st.MaxRetry,
		OnError: string(st.OnError), OutputArtifact: st.OutputArtifact,
		Config: config, PosX: st.PosX, PosY: st.PosY,
		RetryBackoffSeconds: st.RetryBackoffSeconds, EscalateTo: st.EscalateTo,
	}
}

func (u *OpsUseCase) buildBackupPayload(ctx context.Context, workspaceID uuid.UUID) (*backupPayload, *BackupReport, error) {
	report := &BackupReport{Warnings: []string{}}
	ws, err := u.store.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	payload := &backupPayload{
		Format: backupFormat, Version: backupPayloadVersion, ExportedAt: time.Now(),
		Workspace: backupWorkspace{Name: ws.Name, Slug: ws.Slug,
			Timezone: ws.Timezone, Locale: ws.Locale, Settings: ws.Settings},
		Skills: []backupSkill{}, Accounts: []backupAccount{},
		Agents: []backupAgent{}, MCPServers: []backupMCP{}, Workflows: []backupWorkflow{},
	}

	skills, err := u.store.ListSkills(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	for _, sk := range skills {
		payload.Skills = append(payload.Skills, backupSkill{
			Name: sk.Name, Slug: sk.Slug, Description: sk.Description,
			ContentRef: sk.ContentRef, Version: sk.Version, Status: string(sk.Status),
		})
	}

	accounts, err := u.store.ListAccounts(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	accountByID := map[uuid.UUID]domain.MuseAccount{}
	for _, acc := range accounts {
		accountByID[acc.ID] = acc
		hasSecret := acc.SecretRefID != nil
		if hasSecret {
			report.SecretsSkipped++
		}
		ba := backupAccount{
			ProviderKey: acc.ProviderKey, Label: acc.Label, Email: acc.Email,
			DisplayIdentity: acc.DisplayIdentity, HasSecret: hasSecret,
		}
		if acc.Egress.IsProxy() {
			ba.Egress = &backupEgress{
				Mode: acc.Egress.Mode, Scheme: acc.Egress.Scheme,
				Host: acc.Egress.Host, Port: acc.Egress.Port,
				Pinned:          acc.Egress.Pinned,
				ExpectedCountry: acc.Egress.ExpectedCountry,
				ExpectedASN:     acc.Egress.ExpectedASN,
				Note:            acc.Egress.Note,
			}
			if acc.Egress.HasCredentials() {
				ba.HasProxyCredentials = true
				report.SecretsSkipped++
			}
		}
		payload.Accounts = append(payload.Accounts, ba)
	}

	servers, err := u.store.ListMCPServers(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	toolByID := map[uuid.UUID]struct{ server, tool string }{}
	for _, srv := range servers {
		if srv.SecretRefID != nil {
			report.SecretsSkipped++
		}
		bm := backupMCP{
			Name: srv.Name, Transport: string(srv.Transport), Endpoint: srv.Endpoint,
			TimeoutMs: srv.TimeoutMs, EgressPolicy: srv.EgressPolicy,
			HasSecret: srv.SecretRefID != nil, Tools: []backupMCPTool{},
		}
		tools, err := u.store.ListMCPTools(ctx, workspaceID, srv.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, tool := range tools {
			toolByID[tool.ID] = struct{ server, tool string }{srv.Name, tool.ToolName}
			bm.Tools = append(bm.Tools, backupMCPTool{
				ID: tool.ID.String(), ToolName: tool.ToolName, Description: tool.Description,
				InputSchema: tool.InputSchema, OutputSchema: tool.OutputSchema,
				Enabled: tool.Enabled, RiskLevel: string(tool.RiskLevel),
			})
		}
		payload.MCPServers = append(payload.MCPServers, bm)
	}

	agents, err := u.store.ListAgents(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	for _, agent := range agents {
		ba := backupAgent{
			ID: agent.ID.String(), Slug: agent.Slug, DisplayName: agent.DisplayName,
			Description: agent.Description, RoleKey: agent.RoleKey,
			Skills: []backupAgentSkill{}, Tools: []backupAgentTool{}, Bindings: []backupAgentBinding{},
		}
		if agent.ActiveVersionID != nil {
			ver, err := u.store.GetAgentVersion(ctx, workspaceID, *agent.ActiveVersionID)
			if err != nil {
				return nil, nil, err
			}
			ba.Version = &backupAgentVersion{
				PersonaName: ver.PersonaName, SystemInstruction: ver.SystemInstruction,
				ProviderKey: ver.ProviderKey, ModelKey: ver.ModelKey,
				Temperature: ver.Temperature, MaxOutputTokens: ver.MaxOutputTokens,
				TimeoutSeconds: ver.TimeoutSeconds, MaxConcurrency: ver.MaxConcurrency,
				FallbackPolicy: ver.FallbackPolicy, ToolPolicy: ver.ToolPolicy,
				ContextPolicy: ver.ContextPolicy,
			}
			vskills, err := u.store.ListVersionSkills(ctx, workspaceID, ver.ID)
			if err != nil {
				return nil, nil, err
			}
			for _, vs := range vskills {
				ba.Skills = append(ba.Skills, backupAgentSkill{
					Slug: vs.SkillSlug, Enabled: vs.Enabled, Config: vs.Config,
				})
			}
			vtools, err := u.store.ListVersionTools(ctx, workspaceID, ver.ID)
			if err != nil {
				return nil, nil, err
			}
			for _, vt := range vtools {
				ref, ok := toolByID[vt.ToolID]
				if !ok {
					continue
				}
				ba.Tools = append(ba.Tools, backupAgentTool{
					ServerName: ref.server, ToolName: ref.tool, Enabled: vt.Enabled,
					ApprovalMode: string(vt.ApprovalMode), Limits: vt.Limits,
				})
			}
		}
		bindings, err := u.store.ListBindings(ctx, workspaceID, agent.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, b := range bindings {
			acc, ok := accountByID[b.AccountID]
			if !ok {
				continue
			}
			ba.Bindings = append(ba.Bindings, backupAgentBinding{
				ProviderKey: acc.ProviderKey, AccountLabel: acc.Label,
				Role: string(b.Role), Priority: b.Priority, Enabled: b.Enabled,
			})
		}
		payload.Agents = append(payload.Agents, ba)
	}

	// All workflows, paginated (a single 100-row page silently dropped
	// the rest). Each workflow is loaded in full so sticky notes and
	// pinned data ride along with steps and trigger config.
	serverNameByID := map[uuid.UUID]string{}
	for _, srv := range servers {
		serverNameByID[srv.ID] = srv.Name
	}
	agentSlugByID := map[uuid.UUID]string{}
	for _, agent := range agents {
		agentSlugByID[agent.ID] = agent.Slug
	}
	for page := 1; ; page++ {
		workflows, err := u.store.ListWorkflowsPaged(ctx, workspaceID, "",
			domain.PageRequest{Page: page, PerPage: 100})
		if err != nil {
			return nil, nil, err
		}
		for _, listed := range workflows.Items {
			wf, err := u.store.GetWorkflow(ctx, workspaceID, listed.ID)
			if err != nil {
				return nil, nil, err
			}
			bw := backupWorkflow{
				Slug: wf.Slug, Name: wf.Name, Description: wf.Description,
				Status: string(wf.Status), Steps: []backupWorkflowStep{},
				StickyNotes: []backupStickyNote{}, PinnedData: []backupPinnedData{},
			}
			for _, st := range wf.Steps {
				bw.Steps = append(bw.Steps, backupStepOf(st, wf.Slug, agentSlugByID, serverNameByID, report))
			}
			bw.ID = wf.ID.String()
			bw.Version = wf.Version
			bw.PublishedVersion = wf.PublishedVersion
			bw.PublishedName = wf.PublishedName
			for _, st := range wf.PublishedSteps {
				bw.PublishedSteps = append(bw.PublishedSteps, backupStepOf(st, wf.Slug, agentSlugByID, serverNameByID, report))
			}
			trigger := &backupWorkflowTrigger{
				Type: string(wf.TriggerType), ScheduleKind: wf.ScheduleKind,
				ScheduleTime: wf.ScheduleTime, ScheduleIntervalMinutes: wf.ScheduleIntervalMinutes,
				ScheduleTimezone: wf.ScheduleTimezone, GitHubEvents: wf.GitHubEvents,
			}
			if trigger.Type == "" {
				trigger.Type = string(domain.WorkflowTriggerManual)
			}
			if wf.WebhookSecretHash != nil || wf.GitHubSecretRefID != nil {
				trigger.HasSecret = true
				report.SecretsSkipped++
			}
			bw.Trigger = trigger
			for _, note := range wf.StickyNotes {
				bw.StickyNotes = append(bw.StickyNotes, backupStickyNote{
					Text: note.Text, Color: note.Color, PosX: note.PosX, PosY: note.PosY,
					Width: note.Width, Height: note.Height,
				})
			}
			for _, pin := range wf.PinnedData {
				bw.PinnedData = append(bw.PinnedData, backupPinnedData{
					StepKey: pin.StepKey, Data: pin.Data, Source: pin.Source,
				})
			}
			payload.Workflows = append(payload.Workflows, bw)
		}
		if len(payload.Workflows) >= workflows.Meta.TotalItems || len(workflows.Items) == 0 {
			break
		}
	}
	// Full history (M7 DR): knowledge, rooms + messages, tasks/runs,
	// workflow runs, approvals, tool invocations, audit, notifications.
	// Secret tables are never exported (vault, push keys, MFA, tokens).
	payload.History = map[string][]map[string]any{}
	report.HistoryRows = map[string]int{}
	for _, table := range backupHistoryOrder {
		rows, err := u.store.ExportHistoryRows(ctx, workspaceID, table)
		if err != nil {
			return nil, nil, err
		}
		payload.History[table] = rows
		report.HistoryRows[table] = len(rows)
	}
	// Room file bytes ride along up to a total cap; anything beyond is
	// named in warnings, never silently dropped.
	if u.files != nil {
		payload.RoomFileBytes = map[string]string{}
		total := 0
		for _, row := range payload.History["room_files"] {
			id, _ := row["id"].(string)
			storedName, _ := row["stored_name"].(string)
			size := int64(0)
			switch v := row["size_bytes"].(type) {
			case int64:
				size = v
			case float64:
				size = int64(v)
			}
			if id == "" || storedName == "" {
				continue
			}
			if total+int(size) > backupRoomFileBytesCap {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"file room %s (%d byte) tidak ikut backup: total byte file melewati batas %d; metadata tetap diekspor",
					row["original_name"], size, backupRoomFileBytesCap))
				continue
			}
			rc, err := u.files.Open(ctx, workspaceID, storedName)
			if err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"file room %s tidak terbaca saat export: %v", row["original_name"], err))
				continue
			}
			data, err := io.ReadAll(io.LimitReader(rc, backupRoomFileBytesCap))
			_ = rc.Close()
			if err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"file room %s gagal dibaca saat export: %v", row["original_name"], err))
				continue
			}
			payload.RoomFileBytes[id] = base64.StdEncoding.EncodeToString(data)
			total += len(data)
			report.RoomFiles++
		}
	} else if len(payload.History["room_files"]) > 0 {
		report.Warnings = append(report.Warnings,
			"file store tidak tersedia: metadata file room diekspor tanpa byte-nya")
	}
	return payload, report, nil
}

// backupHistoryOrder is the FK-safe restore order for history tables.
var backupHistoryOrder = []string{
	"knowledge_sources", "knowledge_chunks", "rooms", "tasks",
	"messages", "room_members", "knowledge_source_agents",
	"workflow_revisions", "workflow_runs", "approvals", "task_runs",
	"run_events", "workflow_run_steps", "tool_invocations",
	"room_relays", "room_files", "notifications", "audit_logs",
}

const backupRoomFileBytesCap = 16 * 1024 * 1024

// ImportWorkspace decrypts and merge-imports a backup envelope into the
// workspace. Existing data is upserted by natural key; nothing is deleted.
func (u *OpsUseCase) ImportWorkspace(ctx context.Context, workspaceID, userID uuid.UUID, envelope []byte, password string) (*BackupReport, error) {
	if len(envelope) == 0 || len(envelope) > 64*1024*1024 {
		return nil, domain.ErrInvalidInput
	}
	plain, err := decryptBackup(envelope, password)
	if err != nil {
		return nil, err
	}
	var payload backupPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, domain.ErrInvalidInput
	}
	if payload.Format != backupFormat || (payload.Version != 1 && payload.Version != backupPayloadVersion) {
		return nil, domain.ErrInvalidInput
	}
	report := &BackupReport{Warnings: []string{}}

	// 0. Workspace identity/settings (v2): name, timezone, locale and
	// the settings map are restored so a DR restore into an empty
	// workspace reproduces the original configuration.
	if payload.Version >= 2 && (payload.Workspace.Settings != nil || payload.Workspace.Timezone != "") {
		if ws, err := u.store.GetWorkspaceByID(ctx, workspaceID); err == nil {
			st := domain.SettingsFromWorkspace(ws)
			if payload.Workspace.Name != "" {
				st.Name = payload.Workspace.Name
			}
			if payload.Workspace.Timezone != "" {
				st.Timezone = payload.Workspace.Timezone
			}
			if payload.Workspace.Locale != "" {
				st.Locale = payload.Workspace.Locale
			}
			parsed := domain.SettingsFromWorkspace(&domain.Workspace{Settings: payload.Workspace.Settings})
			st.MultiAccountStrategy = parsed.MultiAccountStrategy
			st.MCPDestructiveApproval = parsed.MCPDestructiveApproval
			st.QuotaAlertEnabled = parsed.QuotaAlertEnabled
			st.QuotaAlertThreshold = parsed.QuotaAlertThreshold
			st.NotificationRetentionDays = parsed.NotificationRetentionDays
			before := domain.SettingsFromWorkspace(ws)
			if err := u.store.UpdateWorkspaceSettings(ctx, &st); err != nil {
				report.Warnings = append(report.Warnings, "pengaturan workspace: "+err.Error())
			} else if st != before {
				report.Warnings = append(report.Warnings,
					"nama/timezone/locale/pengaturan workspace dipulihkan dari backup")
			}
		}
	}

	// 1. Skills (natural key: slug).
	existingSkills, err := u.store.ListSkills(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	skillBySlug := map[string]domain.Skill{}
	for _, sk := range existingSkills {
		skillBySlug[sk.Slug] = sk
	}
	for _, bs := range payload.Skills {
		if existing, ok := skillBySlug[bs.Slug]; ok {
			status := bs.Status
			if status != string(domain.SkillDraft) && status != string(domain.SkillActive) {
				status = string(existing.Status)
			}
			ver := bs.Version
			if err := u.store.UpdateSkill(ctx, workspaceID, existing.ID,
				&bs.Name, bs.Description, &bs.ContentRef, &status, &ver); err != nil {
				report.Warnings = append(report.Warnings, "skill "+bs.Slug+": "+err.Error())
				continue
			}
			report.SkillsUpdated++
			updated, _ := u.store.GetSkill(ctx, workspaceID, existing.ID)
			if updated != nil {
				skillBySlug[bs.Slug] = *updated
			}
			continue
		}
		sk, err := u.agents.CreateSkill(ctx, CreateSkillInput{
			WorkspaceID: workspaceID, UserID: userID, Name: bs.Name, Slug: bs.Slug,
			Description: strVal(bs.Description), ContentRef: bs.ContentRef,
		})
		if err != nil {
			report.Warnings = append(report.Warnings, "skill "+bs.Slug+": "+err.Error())
			continue
		}
		if bs.Status == string(domain.SkillActive) || bs.Version > 1 {
			status := bs.Status
			if status != string(domain.SkillActive) {
				status = string(domain.SkillDraft)
			}
			ver := bs.Version
			_ = u.store.UpdateSkill(ctx, workspaceID, sk.ID, nil, nil, nil, &status, &ver)
			sk, _ = u.store.GetSkill(ctx, workspaceID, sk.ID)
		}
		report.SkillsCreated++
		skillBySlug[bs.Slug] = *sk
	}

	// 2. MCP servers + tools (natural keys: server name, tool name).
	toolIDByRef := map[string]uuid.UUID{} // "server\x00tool" -> id
	toolIDRemap := map[string]string{}    // old tool id -> new tool id (history)
	for _, bm := range payload.MCPServers {
		if bm.HasSecret {
			report.SecretsSkipped++
		}
		srv, err := u.store.GetMCPServerByName(ctx, workspaceID, bm.Name)
		if errors.Is(err, domain.ErrNotFound) {
			srv = &domain.MCPServer{
				ID: uuid.New(), WorkspaceID: workspaceID, Name: bm.Name,
				Transport: domain.MCPTransport(bm.Transport), Endpoint: bm.Endpoint,
				Status: domain.MCPServerDraft, TimeoutMs: bm.TimeoutMs,
				EgressPolicy: bm.EgressPolicy, CreatedBy: &userID,
			}
			if !srv.Transport.IsValid() {
				srv.Transport = domain.MCPTransportHTTP
			}
			if err := u.store.CreateMCPServer(ctx, srv); err != nil {
				report.Warnings = append(report.Warnings, "mcp server "+bm.Name+": "+err.Error())
				continue
			}
		} else if err != nil {
			return nil, err
		} else {
			transport := bm.Transport
			if !domain.MCPTransport(transport).IsValid() {
				transport = string(srv.Transport)
			}
			if err := u.store.UpdateMCPServer(ctx, workspaceID, srv.ID, nil, &transport,
				bm.Endpoint, nil, &bm.TimeoutMs, bm.EgressPolicy); err != nil {
				report.Warnings = append(report.Warnings, "mcp server "+bm.Name+": "+err.Error())
				continue
			}
		}
		report.MCPServersUpsert++
		existingTools, err := u.store.ListMCPTools(ctx, workspaceID, srv.ID)
		if err != nil {
			return nil, err
		}
		toolByName := map[string]domain.MCPTool{}
		for _, tool := range existingTools {
			toolByName[tool.ToolName] = tool
		}
		for _, bt := range bm.Tools {
			risk := bt.RiskLevel
			if !domain.RiskLevel(risk).IsValid() {
				risk = string(domain.RiskMedium)
			}
			if existing, ok := toolByName[bt.ToolName]; ok {
				enabled := bt.Enabled
				_ = u.store.UpdateMCPTool(ctx, workspaceID, existing.ID, &enabled, &risk, bt.Description)
				_ = u.store.UpdateMCPToolSchemas(ctx, workspaceID, existing.ID, bt.Description, bt.InputSchema, bt.OutputSchema)
				toolIDByRef[bm.Name+"\x00"+bt.ToolName] = existing.ID
				if bt.ID != "" {
					toolIDRemap[bt.ID] = existing.ID.String()
				}
			} else {
				tool := &domain.MCPTool{
					ID: uuid.New(), WorkspaceID: workspaceID, ServerID: srv.ID,
					ToolName: bt.ToolName, Description: bt.Description,
					InputSchema: bt.InputSchema, OutputSchema: bt.OutputSchema,
					Enabled: bt.Enabled, RiskLevel: domain.RiskLevel(risk),
				}
				if err := u.store.CreateMCPTool(ctx, tool); err != nil {
					report.Warnings = append(report.Warnings, "mcp tool "+bm.Name+"/"+bt.ToolName+": "+err.Error())
					continue
				}
				toolIDByRef[bm.Name+"\x00"+bt.ToolName] = tool.ID
				if bt.ID != "" {
					toolIDRemap[bt.ID] = tool.ID.String()
				}
			}
			report.MCPToolsUpsert++
		}
	}
	// Tools already present but not in the backup stay bindable.
	if servers, err := u.store.ListMCPServers(ctx, workspaceID); err == nil {
		for _, srv := range servers {
			if tools, err := u.store.ListMCPTools(ctx, workspaceID, srv.ID); err == nil {
				for _, tool := range tools {
					key := srv.Name + "\x00" + tool.ToolName
					if _, ok := toolIDByRef[key]; !ok {
						toolIDByRef[key] = tool.ID
					}
				}
			}
		}
	}

	// 3. Accounts metadata (natural key: provider + label). Restored
	// disconnected without credentials; reconnect is an operator action.
	existingAccounts, err := u.store.ListAccounts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	accountByKey := map[string]domain.MuseAccount{}
	for _, acc := range existingAccounts {
		accountByKey[acc.ProviderKey+"\x00"+acc.Label] = acc
	}
	for _, ba := range payload.Accounts {
		if ba.HasSecret {
			report.SecretsSkipped++
		}
		key := ba.ProviderKey + "\x00" + ba.Label
		if _, ok := accountByKey[key]; ok {
			report.AccountsExisting++
			continue
		}
		acc := &domain.MuseAccount{
			ID: uuid.New(), WorkspaceID: workspaceID, ProviderKey: ba.ProviderKey,
			Label: ba.Label, Email: ba.Email, DisplayIdentity: ba.DisplayIdentity,
			ConnectionStatus: domain.ConnDisconnected, CreatedBy: &userID,
			Egress: domain.DirectEgress(),
		}
		if ba.Egress != nil && ba.Egress.Mode == domain.EgressModeProxy {
			// Policy metadata restores; credentials never do (vault).
			// The account stays disconnected until reconnected, and
			// the proxy fails closed until credentials are re-entered
			// if the proxy requires them.
			acc.Egress = domain.EgressPolicy{
				Mode: ba.Egress.Mode, Scheme: ba.Egress.Scheme,
				Host: ba.Egress.Host, Port: ba.Egress.Port,
				Pinned:          ba.Egress.Pinned,
				ExpectedCountry: ba.Egress.ExpectedCountry,
				ExpectedASN:     ba.Egress.ExpectedASN,
				Note:            ba.Egress.Note,
			}.Normalized()
			if ba.HasProxyCredentials {
				report.SecretsSkipped++
				report.Warnings = append(report.Warnings,
					"akun "+ba.Label+": kredensial proxy tidak ikut backup, isi ulang di tab Egress")
			}
		}
		if err := u.store.CreateAccount(ctx, acc); err != nil {
			report.Warnings = append(report.Warnings, "account "+ba.Label+": "+err.Error())
			continue
		}
		accountByKey[key] = *acc
		report.AccountsCreated++
	}

	// 4. Agents (natural key: slug) with version/skills/tools/bindings.
	existingAgents, err := u.store.ListAgents(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	agentBySlug := map[string]domain.Agent{}
	agentIDRemap := map[string]string{}      // old agent id -> new (history)
	agentVersionRemap := map[string]string{} // old agent id -> new active version id
	for _, agent := range existingAgents {
		agentBySlug[agent.Slug] = agent
	}
	for _, ba := range payload.Agents {
		agent, exists := agentBySlug[ba.Slug]
		if !exists {
			created, err := u.agents.Create(ctx, CreateAgentInput{
				WorkspaceID: workspaceID, UserID: userID, Slug: ba.Slug,
				DisplayName: ba.DisplayName, Description: strVal(ba.Description),
				RoleKey: strVal(ba.RoleKey),
			})
			if err != nil {
				report.Warnings = append(report.Warnings, "agent "+ba.Slug+": "+err.Error())
				continue
			}
			agent = *created
			report.AgentsCreated++
		} else {
			_, _ = u.agents.Update(ctx, UpdateAgentInput{
				WorkspaceID: workspaceID, UserID: userID, AgentID: agent.ID,
				DisplayName: &ba.DisplayName, Description: ba.Description, RoleKey: ba.RoleKey,
			})
		}
		changed := !exists
		if ba.Version != nil {
			needVersion := true
			if agent.ActiveVersionID != nil {
				if active, err := u.store.GetAgentVersion(ctx, workspaceID, *agent.ActiveVersionID); err == nil {
					desired := &domain.AgentVersion{
						PersonaName: ba.Version.PersonaName, SystemInstruction: ba.Version.SystemInstruction,
						ProviderKey: ba.Version.ProviderKey, ModelKey: ba.Version.ModelKey,
						Temperature: ba.Version.Temperature, MaxOutputTokens: ba.Version.MaxOutputTokens,
						TimeoutSeconds: ba.Version.TimeoutSeconds, MaxConcurrency: ba.Version.MaxConcurrency,
						FallbackPolicy: ba.Version.FallbackPolicy, ToolPolicy: ba.Version.ToolPolicy,
						ContextPolicy: ba.Version.ContextPolicy,
					}
					if active.ComputeConfigHash() == desired.ComputeConfigHash() &&
						u.agentBindingsMatch(ctx, workspaceID, active.ID, ba, skillBySlug, toolIDByRef) {
						needVersion = false
					}
				}
			}
			if needVersion {
				ver, err := u.agents.CreateVersion(ctx, CreateVersionInput{
					WorkspaceID: workspaceID, UserID: userID, AgentID: agent.ID,
					PersonaName: ba.Version.PersonaName, SystemInstruction: ba.Version.SystemInstruction,
					ProviderKey: ba.Version.ProviderKey, ModelKey: ba.Version.ModelKey,
					Temperature: ba.Version.Temperature, MaxOutputTokens: ba.Version.MaxOutputTokens,
					TimeoutSeconds: ba.Version.TimeoutSeconds, MaxConcurrency: ba.Version.MaxConcurrency,
					FallbackPolicy: ba.Version.FallbackPolicy, ToolPolicy: ba.Version.ToolPolicy,
					ContextPolicy: ba.Version.ContextPolicy,
				})
				if err != nil {
					report.Warnings = append(report.Warnings, "agent version "+ba.Slug+": "+err.Error())
				} else {
					skillInputs := []VersionSkillInput{}
					for _, bs := range ba.Skills {
						if sk, ok := skillBySlug[bs.Slug]; ok {
							enabled := bs.Enabled
							skillInputs = append(skillInputs, VersionSkillInput{
								SkillID: sk.ID, Enabled: &enabled, Config: bs.Config,
							})
						} else {
							report.Warnings = append(report.Warnings, "agent "+ba.Slug+": skill "+bs.Slug+" tidak ditemukan")
						}
					}
					if len(skillInputs) > 0 {
						_, _ = u.agents.SetVersionSkills(ctx, workspaceID, userID, agent.ID, ver.ID, skillInputs)
					}
					toolInputs := []VersionToolInput{}
					for _, bt := range ba.Tools {
						if toolID, ok := toolIDByRef[bt.ServerName+"\x00"+bt.ToolName]; ok {
							enabled := bt.Enabled
							toolInputs = append(toolInputs, VersionToolInput{
								ToolID: toolID, ApprovalMode: bt.ApprovalMode,
								Enabled: &enabled, Limits: bt.Limits,
							})
						} else {
							report.Warnings = append(report.Warnings, "agent "+ba.Slug+": tool "+bt.ServerName+"/"+bt.ToolName+" tidak ditemukan")
						}
					}
					if len(toolInputs) > 0 {
						_, _ = u.runtime.SetVersionTools(ctx, workspaceID, userID, agent.ID, ver.ID, toolInputs)
					}
					if err := u.agents.Publish(ctx, workspaceID, userID, agent.ID, ver.ID); err != nil {
						report.Warnings = append(report.Warnings, "agent publish "+ba.Slug+": "+err.Error())
					}
					changed = true
				}
			}
		}
		if len(ba.Bindings) > 0 {
			inputs := []BindingInput{}
			for _, bb := range ba.Bindings {
				acc, ok := accountByKey[bb.ProviderKey+"\x00"+bb.AccountLabel]
				if !ok {
					report.Warnings = append(report.Warnings, "agent "+ba.Slug+": akun "+bb.AccountLabel+" tidak ditemukan")
					continue
				}
				enabled := bb.Enabled
				inputs = append(inputs, BindingInput{
					AccountID: acc.ID, Role: domain.BindingRole(bb.Role),
					Priority: bb.Priority, Enabled: &enabled,
				})
			}
			if len(inputs) > 0 {
				if err := u.agents.SetBindings(ctx, workspaceID, userID, agent.ID, inputs); err != nil {
					report.Warnings = append(report.Warnings, "agent bindings "+ba.Slug+": "+err.Error())
				}
			}
		}
		if exists {
			if changed {
				report.AgentsUpdated++
			} else {
				report.AgentsUnchanged++
			}
		}
		if fresh, err := u.store.GetAgent(ctx, workspaceID, agent.ID); err == nil {
			agentBySlug[ba.Slug] = *fresh
			agent = *fresh
		}
		if ba.ID != "" {
			agentIDRemap[ba.ID] = agent.ID.String()
			if agent.ActiveVersionID != nil {
				agentVersionRemap[ba.ID] = agent.ActiveVersionID.String()
			}
		}
	}

	workflowIDRemap := map[string]string{} // old workflow id -> new (history)

	// 5. Workflows (natural key: slug), steps resolved by agent slug.
	// A workflow is imported whole or skipped whole with an explicit
	// warning naming the offending steps — never truncated silently.
	for _, bw := range payload.Workflows {
		stepKeys := make([]string, 0, len(bw.Steps))
		for _, bs := range bw.Steps {
			stepKeys = append(stepKeys, bs.StepKey)
		}
		if bw.Status == string(domain.WorkflowArchived) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: status di backup terarsip, dilewati (step: %s)",
				bw.Slug, strings.Join(stepKeys, ", ")))
			continue
		}
		if bw.Status != "" && bw.Status != string(domain.WorkflowDraft) &&
			bw.Status != string(domain.WorkflowPublished) {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: status %q di backup tidak dikenal, dilewati (step: %s)",
				bw.Slug, bw.Status, strings.Join(stepKeys, ", ")))
			continue
		}
		steps := make([]WorkflowStepInput, 0, len(bw.Steps))
		problems := []string{}
		for _, bs := range bw.Steps {
			kind := strings.ToLower(strings.TrimSpace(bs.Kind))
			if kind == "" {
				kind = string(domain.WorkflowStepAgent)
			}
			in := WorkflowStepInput{
				StepKey: bs.StepKey, Name: bs.Name, Kind: kind,
				PromptTemplate: bs.PromptTemplate, DependsOn: bs.DependsOn,
				TimeoutSeconds: bs.TimeoutSeconds, MaxRetry: bs.MaxRetry,
				OnError: bs.OnError, OutputArtifact: strVal(bs.OutputArtifact),
				Config: bs.Config, PosX: bs.PosX, PosY: bs.PosY,
				RetryBackoffSeconds: bs.RetryBackoffSeconds,
				EscalateTo:          strVal(bs.EscalateTo),
			}
			// Only agent steps require an agent; MCP/adapter/condition/
			// approval nodes legitimately have none. A recorded agent
			// slug on any kind must still resolve.
			switch {
			case kind == string(domain.WorkflowStepAgent) && bs.AgentSlug == "":
				problems = append(problems, fmt.Sprintf("step %s (agent) tidak punya agent_slug", bs.StepKey))
			case bs.AgentSlug != "":
				agent, ok := agentBySlug[bs.AgentSlug]
				if !ok {
					problems = append(problems, fmt.Sprintf("step %s: agent %s tidak ditemukan", bs.StepKey, bs.AgentSlug))
				} else {
					in.AgentID = agent.ID
				}
			}
			steps = append(steps, in)
		}
		if len(problems) > 0 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s dilewati utuh, tidak diimpor sebagian: %s",
				bw.Slug, strings.Join(problems, "; ")))
			continue
		}
		input := WorkflowInput{
			WorkspaceID: workspaceID, UserID: userID, Slug: bw.Slug, Name: bw.Name,
			Description: strVal(bw.Description), Steps: steps,
		}
		existing, err := u.store.GetWorkflowBySlug(ctx, workspaceID, bw.Slug)
		var wf *domain.Workflow
		if errors.Is(err, domain.ErrNotFound) {
			wf, err = u.CreateWorkflow(ctx, input)
			if err == nil {
				report.WorkflowsCreated++
			}
		} else if err == nil {
			if existing.Status == domain.WorkflowArchived {
				report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": versi terarsip ada, dilewati")
				continue
			}
			wf, err = u.UpdateWorkflow(ctx, existing.ID, input)
			if err == nil {
				report.WorkflowsUpdated++
			}
		}
		if err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s gagal diimpor (step: %s): %s",
				bw.Slug, strings.Join(stepKeys, ", "), err.Error()))
			continue
		}
		// Verify nothing was lost between payload and stored definition.
		if fresh, ferr := u.store.GetWorkflow(ctx, workspaceID, wf.ID); ferr == nil {
			stored := map[string]bool{}
			for _, st := range fresh.Steps {
				stored[st.StepKey] = true
			}
			lost := []string{}
			for _, key := range stepKeys {
				if !stored[key] {
					lost = append(lost, key)
				}
			}
			if len(lost) > 0 {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"workflow %s: step %s hilang setelah import, periksa definisinya",
					bw.Slug, strings.Join(lost, ", ")))
			}
			wf = fresh
		}
		if bw.ID != "" {
			workflowIDRemap[bw.ID] = wf.ID.String()
		}
		u.restoreWorkflowCanvas(ctx, workspaceID, userID, wf, bw, report)
		triggerInactive := u.restoreWorkflowTrigger(ctx, workspaceID, wf, bw, report)
		switch {
		case bw.Status == string(domain.WorkflowPublished) && triggerInactive:
			// Trigger restored without secret/schedule: keep the
			// workflow draft (or warn when it was already published)
			// until the operator re-saves the trigger and publishes.
			if wf.Status == domain.WorkflowPublished {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"workflow %s: tetap published tetapi trigger hasil restore nonaktif; simpan ulang trigger untuk mengaktifkannya", bw.Slug))
			} else {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"workflow %s: dipulihkan sebagai draft karena trigger nonaktif (tanpa secret/jadwal); simpan ulang trigger lalu publish untuk mengaktifkan", bw.Slug))
			}
		case bw.Status == string(domain.WorkflowPublished) && wf.Status != domain.WorkflowPublished:
			if _, err := u.SetWorkflowStatus(ctx, workspaceID, userID, wf.ID, domain.WorkflowPublished); err != nil {
				report.Warnings = append(report.Warnings, "workflow publish "+bw.Slug+": "+err.Error())
			}
		case bw.Status == string(domain.WorkflowDraft) && wf.Status == domain.WorkflowPublished:
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: backup berstatus draft tetapi workflow existing published; status tidak diubah", bw.Slug))
		}
		// Draft-vs-live: restore exact version + published snapshot so
		// unpublished draft edits stay unpublished after DR restore.
		if bw.PublishedVersion != nil || bw.Version > 0 {
			var publishedSteps []domain.WorkflowStep
			for _, bs := range bw.PublishedSteps {
				st := domain.WorkflowStep{
					StepKey: bs.StepKey, Name: bs.Name, Kind: domain.WorkflowStepKind(bs.Kind),
					PromptTemplate: bs.PromptTemplate, DependsOn: bs.DependsOn,
					TimeoutSeconds: bs.TimeoutSeconds, MaxRetry: bs.MaxRetry,
					OnError: domain.WorkflowOnError(bs.OnError), OutputArtifact: bs.OutputArtifact,
					Config: bs.Config, PosX: bs.PosX, PosY: bs.PosY,
					RetryBackoffSeconds: bs.RetryBackoffSeconds, EscalateTo: bs.EscalateTo,
				}
				if bs.AgentSlug != "" {
					if agent, ok := agentBySlug[bs.AgentSlug]; ok {
						aid := agent.ID
						st.AgentID = &aid
						st.AgentName = agent.DisplayName
					}
				}
				publishedSteps = append(publishedSteps, st)
			}
			version := bw.Version
			if version <= 0 {
				version = wf.Version
			}
			if err := u.store.RestoreWorkflowLiveState(ctx, workspaceID, wf.ID,
				version, bw.PublishedVersion, bw.PublishedName, publishedSteps); err != nil {
				report.Warnings = append(report.Warnings, "workflow live state "+bw.Slug+": "+err.Error())
			}
		}
	}

	// 6. History (v2): knowledge/rooms/runs/audit with ID remapping and
	// active states parked terminal so nothing re-executes after restore.
	if len(payload.History) > 0 {
		u.restoreHistory(ctx, workspaceID, userID, &payload, report,
			agentIDRemap, agentVersionRemap, workflowIDRemap, toolIDRemap)
	}

	run := &ports.BackupRun{WorkspaceID: workspaceID, CreatedBy: &userID, Kind: "import", Counts: report.counts()}
	_ = u.store.CreateBackupRun(ctx, run)
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID, ActorType: "user", ActorID: userID.String(),
		Action: "backup.imported", ResourceType: "workspace", ResourceID: workspaceID.String(),
		Result: "success", TraceID: TraceIDFrom(ctx), Metadata: report.counts(),
	})
	u.notifyWorkspace(ctx, workspaceID, domain.NotifyBackupImported,
		"Restore backup selesai",
		fmt.Sprintf("%d agent dibuat, %d diperbarui; %d workflow dibuat. Akun/server MCP perlu reconnect secret.",
			report.AgentsCreated, report.AgentsUpdated, report.WorkflowsCreated),
		"workspace", workspaceID.String(), "/backup",
		"backup_import:"+run.ID.String())
	return report, nil
}

// restoreWorkflowCanvas restores sticky notes and pinned data of one
// imported workflow. Pins for steps that no longer exist are skipped
// with an explicit warning, never applied to a different node.
func (u *OpsUseCase) restoreWorkflowCanvas(ctx context.Context, workspaceID, userID uuid.UUID, wf *domain.Workflow, bw backupWorkflow, report *BackupReport) {
	if len(bw.StickyNotes) > 0 {
		inputs := make([]StickyNoteInput, 0, len(bw.StickyNotes))
		for _, note := range bw.StickyNotes {
			inputs = append(inputs, StickyNoteInput{
				Text: note.Text, Color: note.Color, PosX: note.PosX, PosY: note.PosY,
				Width: note.Width, Height: note.Height,
			})
		}
		if _, err := u.ReplaceWorkflowStickyNotes(ctx, workspaceID, userID, wf.ID, inputs); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: sticky notes gagal dipulihkan: %s", bw.Slug, err.Error()))
		}
	}
	stepKeys := map[string]bool{}
	for _, st := range wf.Steps {
		stepKeys[st.StepKey] = true
	}
	for _, bp := range bw.PinnedData {
		if !stepKeys[bp.StepKey] {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: pin data step %s dilewati karena step tidak ada di definisi hasil restore",
				bw.Slug, bp.StepKey))
			continue
		}
		if raw, err := json.Marshal(bp.Data); err != nil || len(raw) > 64<<10 {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: pin data step %s tidak valid atau lebih dari 64 KB, dilewati",
				bw.Slug, bp.StepKey))
			continue
		}
		source := bp.Source
		if source != "manual" && source != "last_run" {
			source = "manual"
		}
		pin := &domain.WorkflowPinnedData{
			WorkspaceID: workspaceID, WorkflowID: wf.ID, StepKey: bp.StepKey,
			Data: bp.Data, Source: source, CreatedBy: &userID,
		}
		if err := u.store.UpsertWorkflowPinnedData(ctx, pin); err != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: pin data step %s gagal dipulihkan: %s",
				bw.Slug, bp.StepKey, err.Error()))
		}
	}
}

// restoreWorkflowTrigger restores trigger configuration without any
// secret and reports whether the trigger is inactive afterwards
// (webhook/github without secret, schedule without next run, or an
// invalid config that was not applied). The operator reactivates by
// re-saving the trigger, which mints a fresh secret / schedule.
func (u *OpsUseCase) restoreWorkflowTrigger(ctx context.Context, workspaceID uuid.UUID, wf *domain.Workflow, bw backupWorkflow, report *BackupReport) bool {
	if bw.Trigger == nil {
		return false // old backup without trigger info: leave as-is
	}
	bt := bw.Trigger
	triggerType := domain.WorkflowTriggerType(strings.ToLower(strings.TrimSpace(bt.Type)))
	switch triggerType {
	case domain.WorkflowTriggerManual, "":
		if err := u.store.UpdateWorkflowTrigger(ctx, workspaceID, wf.ID, ports.WorkflowTriggerUpdate{
			TriggerType: domain.WorkflowTriggerManual, ScheduleTimezone: "Asia/Jakarta",
		}); err != nil {
			report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": trigger manual gagal dipulihkan: "+err.Error())
			return true
		}
		return false
	case domain.WorkflowTriggerSchedule:
		kind := strings.ToLower(strings.TrimSpace(strVal(bt.ScheduleKind)))
		tz := strings.TrimSpace(bt.ScheduleTimezone)
		if tz == "" {
			tz = "Asia/Jakarta"
		}
		valid := kind == "daily" || kind == "interval"
		if kind == "daily" && !workflowScheduleTimeRe.MatchString(strVal(bt.ScheduleTime)) {
			valid = false
		}
		if kind == "interval" && (bt.ScheduleIntervalMinutes == nil ||
			*bt.ScheduleIntervalMinutes < 1 || *bt.ScheduleIntervalMinutes > 10080) {
			valid = false
		}
		if _, err := time.LoadLocation(tz); err != nil {
			valid = false
		}
		if !valid {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"workflow %s: konfigurasi trigger schedule di backup tidak valid, trigger tidak dipulihkan", bw.Slug))
			return true
		}
		// NextRunAt stays nil: restored schedule is inactive until the
		// operator re-saves the trigger.
		if err := u.store.UpdateWorkflowTrigger(ctx, workspaceID, wf.ID, ports.WorkflowTriggerUpdate{
			TriggerType: domain.WorkflowTriggerSchedule, ScheduleKind: &kind,
			ScheduleTime: bt.ScheduleTime, ScheduleIntervalMinutes: bt.ScheduleIntervalMinutes,
			ScheduleTimezone: tz, NextRunAt: nil,
		}); err != nil {
			report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": trigger schedule gagal dipulihkan: "+err.Error())
			return true
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"workflow %s: trigger schedule dipulihkan nonaktif; simpan ulang trigger untuk menghitung jadwal berikutnya", bw.Slug))
		return true
	case domain.WorkflowTriggerWebhook, domain.WorkflowTriggerGitHub:
		if bt.HasSecret {
			report.SecretsSkipped++
		}
		up := ports.WorkflowTriggerUpdate{
			TriggerType: triggerType, ScheduleTimezone: "Asia/Jakarta",
			// Explicitly clear any existing secret: the restored
			// trigger must not run on a stale secret.
			SetWebhookSecret: true, WebhookSecretHash: nil, WebhookSecretHint: nil,
			SetGitHubSecret: true, GitHubSecretRefID: nil, GitHubSecretHint: nil,
		}
		if triggerType == domain.WorkflowTriggerGitHub {
			events, err := normalizeGitHubEvents(bt.GitHubEvents)
			if err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"workflow %s: filter event GitHub di backup tidak valid, trigger tidak dipulihkan", bw.Slug))
				return true
			}
			up.GitHubEvents = events
		}
		if err := u.store.UpdateWorkflowTrigger(ctx, workspaceID, wf.ID, up); err != nil {
			report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": trigger gagal dipulihkan: "+err.Error())
			return true
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"workflow %s: trigger %s dipulihkan tanpa secret (secret tidak pernah diekspor) dan nonaktif; simpan ulang trigger untuk membuat secret baru",
			bw.Slug, triggerType))
		return true
	default:
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"workflow %s: tipe trigger %q di backup tidak dikenal, trigger tidak dipulihkan", bw.Slug, bt.Type))
		return true
	}
}

func (u *OpsUseCase) agentBindingsMatch(ctx context.Context, workspaceID, versionID uuid.UUID, ba backupAgent, skillBySlug map[string]domain.Skill, toolIDByRef map[string]uuid.UUID) bool {
	vskills, err := u.store.ListVersionSkills(ctx, workspaceID, versionID)
	if err != nil {
		return false
	}
	wantSkills := []string{}
	for _, bs := range ba.Skills {
		if _, ok := skillBySlug[bs.Slug]; ok {
			wantSkills = append(wantSkills, fmt.Sprintf("%s:%v", bs.Slug, bs.Enabled))
		}
	}
	gotSkills := []string{}
	for _, vs := range vskills {
		gotSkills = append(gotSkills, fmt.Sprintf("%s:%v", vs.SkillSlug, vs.Enabled))
	}
	sort.Strings(wantSkills)
	sort.Strings(gotSkills)
	if strings.Join(wantSkills, ",") != strings.Join(gotSkills, ",") {
		return false
	}
	vtools, err := u.store.ListVersionTools(ctx, workspaceID, versionID)
	if err != nil {
		return false
	}
	wantTools := []string{}
	for _, bt := range ba.Tools {
		if _, ok := toolIDByRef[bt.ServerName+"\x00"+bt.ToolName]; ok {
			wantTools = append(wantTools, fmt.Sprintf("%s/%s:%v:%s", bt.ServerName, bt.ToolName, bt.Enabled, bt.ApprovalMode))
		}
	}
	// Resolve current tool ids back to names via the ref map.
	nameByToolID := map[uuid.UUID]string{}
	for ref, id := range toolIDByRef {
		parts := strings.SplitN(ref, "\x00", 2)
		nameByToolID[id] = parts[0] + "/" + parts[1]
	}
	gotTools := []string{}
	for _, vt := range vtools {
		name, ok := nameByToolID[vt.ToolID]
		if !ok {
			return false
		}
		gotTools = append(gotTools, fmt.Sprintf("%s:%v:%s", name, vt.Enabled, vt.ApprovalMode))
	}
	sort.Strings(wantTools)
	sort.Strings(gotTools)
	return strings.Join(wantTools, ",") == strings.Join(gotTools, ",")
}

// BackupHistory lists export/import history for the Backup page.
func (u *OpsUseCase) BackupHistory(ctx context.Context, workspaceID uuid.UUID, page domain.PageRequest) (domain.PageResult[ports.BackupRun], error) {
	return u.store.ListBackupRunsPaged(ctx, workspaceID, page)
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// restoreHistory imports v2 history rows with reference remapping.
// Original row UUIDs are preserved (dedupe on re-import); workspace,
// user, agent, agent-version, workflow and tool references are remapped
// to the restored definitions. Rows whose agent/workflow did not
// restore are skipped and counted. Active execution states are parked
// terminal so a restored run never re-executes external effects.
func (u *OpsUseCase) restoreHistory(ctx context.Context, workspaceID, userID uuid.UUID, payload *backupPayload, report *BackupReport, agentRemap, agentVersionRemap, workflowRemap, toolRemap map[string]string) {
	report.HistoryRows = map[string]int{}
	userCols := map[string]bool{
		"created_by": true, "sender_user_id": true, "decided_by": true,
		"uploader_user_id": true, "user_id": true, "cancel_requested_by": true,
	}
	agentCols := map[string]bool{
		"agent_id": true, "assigned_agent_id": true, "sender_agent_id": true,
		"recipient_agent_id": true, "requested_by_agent_id": true,
	}
	// History row IDs are remapped deterministically (UUIDv5 of target
	// workspace + original ID): restoring into another workspace of the
	// same database cannot collide with the source rows, while
	// re-importing the same backup dedupes on the same derived IDs.
	deriveID := func(old string) string {
		h := sha1.New()
		h.Write(workspaceID[:])
		h.Write([]byte(old))
		sum := h.Sum(nil)
		var id uuid.UUID
		copy(id[:], sum[:16])
		id[6] = (id[6] & 0x0f) | 0x50
		id[8] = (id[8] & 0x3f) | 0x80
		return id.String()
	}
	idRemap := map[string]string{}
	for _, rows := range payload.History {
		for _, row := range rows {
			if old, ok := row["id"].(string); ok && old != "" {
				idRemap[old] = deriveID(old)
			}
		}
	}
	refCols := []string{
		"id", "source_id", "room_id", "thread_id", "message_id",
		"room_message_id", "task_id", "run_id", "parent_run_id",
		"workflow_run_id", "task_run_id", "approval_id", "retry_of_id",
		"workflow_run_step_id", "correlation_id",
	}
	parked := 0
	for _, table := range backupHistoryOrder {
		rows := payload.History[table]
		if len(rows) == 0 {
			continue
		}
		prepared := make([]map[string]any, 0, len(rows))
		for _, orig := range rows {
			row := make(map[string]any, len(orig))
			for k, v := range orig {
				row[k] = v
			}
			row["workspace_id"] = workspaceID.String()
			for _, col := range refCols {
				if v, ok := row[col]; ok && v != nil {
					if old, ok := v.(string); ok {
						if mapped, ok := idRemap[old]; ok {
							row[col] = mapped
						} else if col == "correlation_id" || col == "message_id" {
							row[col] = deriveID(old)
						}
					}
				}
			}
			if v, ok := row["resource_id"]; ok {
				if old, ok := v.(string); ok {
					if mapped, ok := idRemap[old]; ok {
						row["resource_id"] = mapped
					} else if mapped, ok := workflowRemap[old]; ok {
						row["resource_id"] = mapped
					} else if mapped, ok := agentRemap[old]; ok {
						row["resource_id"] = mapped
					}
				}
			}
			skip := false
			for col := range userCols {
				if v, ok := row[col]; ok && v != nil {
					row[col] = userID.String()
				}
			}
			for col := range agentCols {
				v, ok := row[col]
				if !ok || v == nil {
					continue
				}
				old, _ := v.(string)
				if mapped, ok := agentRemap[old]; ok {
					row[col] = mapped
				} else if table == "messages" || table == "approvals" || table == "tasks" || table == "tool_invocations" || table == "workflow_run_steps" {
					row[col] = nil // nullable reference: keep the history row
				} else {
					skip = true // NOT NULL agent reference (members, relays, runs, knowledge bindings)
				}
			}
			if v, ok := row["workflow_id"]; ok && v != nil {
				old, _ := v.(string)
				if mapped, ok := workflowRemap[old]; ok {
					row["workflow_id"] = mapped
				} else {
					skip = true
				}
			}
			if v, ok := row["agent_version_id"]; ok && v != nil {
				// Map via the row's (old) agent to its new active version.
				oldAgent, _ := orig["agent_id"].(string)
				if mapped, ok := agentVersionRemap[oldAgent]; ok {
					row["agent_version_id"] = mapped
				} else {
					skip = true
				}
			}
			if v, ok := row["tool_id"]; ok && v != nil {
				old, _ := v.(string)
				if mapped, ok := toolRemap[old]; ok {
					row["tool_id"] = mapped
				} else {
					row["tool_id"] = nil
				}
			}
			// Park active states terminal.
			status, _ := row["status"].(string)
			switch table {
			case "tasks":
				if status == "queued" || status == "running" || status == "waiting_approval" {
					row["status"] = "cancelled"
					parked++
				}
			case "task_runs":
				if status != "succeeded" && status != "failed" && status != "cancelled" {
					row["status"] = "cancelled"
					row["lease_owner"] = nil
					row["lease_expires_at"] = nil
					parked++
				}
			case "workflow_runs":
				if status == "queued" || status == "running" {
					row["status"] = "cancelled"
					parked++
				}
			case "workflow_run_steps":
				if status == "pending" || status == "running" {
					row["status"] = "cancelled"
					row["next_attempt_at"] = nil
					parked++
				}
			case "approvals":
				if status == "pending" {
					row["status"] = "expired"
					parked++
				}
			case "tool_invocations":
				if status == "pending" || status == "approved" || status == "running" {
					row["status"] = "failed"
					row["error_code"] = "restored_incomplete"
					parked++
				}
			case "messages":
				if status == "queued" || status == "streaming" {
					row["status"] = "failed"
					parked++
				}
			}
			if skip {
				report.HistorySkipped++
				continue
			}
			prepared = append(prepared, row)
		}
		inserted, failed, err := u.store.ImportHistoryRows(ctx, table, prepared)
		if err != nil {
			report.Warnings = append(report.Warnings, "history "+table+": "+err.Error())
			continue
		}
		report.HistoryRows[table] = inserted
		if failed > 0 {
			report.HistorySkipped += failed
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"history %s: %d baris gagal dipulihkan (referensi tidak utuh)", table, failed))
		}
	}
	if parked > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"%d baris berstatus aktif saat backup diparkir terminal (cancelled/expired/failed) agar tidak mengeksekusi ulang setelah restore", parked))
	}
	// Room file bytes back into the file store under the same stored name.
	if u.files != nil && len(payload.RoomFileBytes) > 0 {
		storedByID := map[string]string{}
		for _, row := range payload.History["room_files"] {
			id, _ := row["id"].(string)
			name, _ := row["stored_name"].(string)
			storedByID[id] = name
		}
		for id, encoded := range payload.RoomFileBytes {
			name := storedByID[id]
			if name == "" {
				continue
			}
			data, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				report.Warnings = append(report.Warnings, "file room "+id+": byte tidak valid")
				continue
			}
			if err := u.files.Save(ctx, workspaceID, name, strings.NewReader(string(data))); err != nil {
				report.Warnings = append(report.Warnings, "file room "+name+": "+err.Error())
				continue
			}
			report.RoomFiles++
		}
	} else if len(payload.RoomFileBytes) > 0 {
		report.Warnings = append(report.Warnings,
			"file store tidak tersedia: byte file room di backup tidak dipulihkan")
	}
}
