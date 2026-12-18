package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
// reconnects accounts / re-enters server secrets after restore. The report
// counts how many secrets were skipped so this is never silent.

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
}

type backupWorkspace struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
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
}

type backupWorkflow struct {
	Slug        string               `json:"slug"`
	Name        string               `json:"name"`
	Description *string              `json:"description,omitempty"`
	Status      string               `json:"status"`
	Steps       []backupWorkflowStep `json:"steps"`
}

// BackupReport summarizes an export or import for the UI/audit.
type BackupReport struct {
	SkillsCreated    int      `json:"skills_created"`
	SkillsUpdated    int      `json:"skills_updated"`
	AccountsCreated  int      `json:"accounts_created"`
	AccountsExisting int      `json:"accounts_existing"`
	AgentsCreated    int      `json:"agents_created"`
	AgentsUpdated    int      `json:"agents_updated"`
	AgentsUnchanged  int      `json:"agents_unchanged"`
	MCPServersUpsert int      `json:"mcp_servers_upserted"`
	MCPToolsUpsert   int      `json:"mcp_tools_upserted"`
	WorkflowsCreated int      `json:"workflows_created"`
	WorkflowsUpdated int      `json:"workflows_updated"`
	SecretsSkipped   int      `json:"secrets_skipped"`
	Warnings         []string `json:"warnings"`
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

func (u *OpsUseCase) buildBackupPayload(ctx context.Context, workspaceID uuid.UUID) (*backupPayload, *BackupReport, error) {
	report := &BackupReport{Warnings: []string{}}
	ws, err := u.store.GetWorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	payload := &backupPayload{
		Format: backupFormat, Version: backupVersion, ExportedAt: time.Now(),
		Workspace: backupWorkspace{Name: ws.Name, Slug: ws.Slug},
		Skills:    []backupSkill{}, Accounts: []backupAccount{},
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
		payload.Accounts = append(payload.Accounts, backupAccount{
			ProviderKey: acc.ProviderKey, Label: acc.Label, Email: acc.Email,
			DisplayIdentity: acc.DisplayIdentity, HasSecret: hasSecret,
		})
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
				ToolName: tool.ToolName, Description: tool.Description,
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
			Slug: agent.Slug, DisplayName: agent.DisplayName,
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

	workflows, err := u.store.ListWorkflowsPaged(ctx, workspaceID, "", domain.PageRequest{Page: 1, PerPage: 100})
	if err != nil {
		return nil, nil, err
	}
	agentSlugByID := map[uuid.UUID]string{}
	for _, agent := range agents {
		agentSlugByID[agent.ID] = agent.Slug
	}
	for _, wf := range workflows.Items {
		bw := backupWorkflow{
			Slug: wf.Slug, Name: wf.Name, Description: wf.Description,
			Status: string(wf.Status), Steps: []backupWorkflowStep{},
		}
		for _, st := range wf.Steps {
			agentSlug := ""
			if st.AgentID != nil {
				agentSlug = agentSlugByID[*st.AgentID]
			}
			bw.Steps = append(bw.Steps, backupWorkflowStep{
				StepKey: st.StepKey, Name: st.Name, Kind: string(st.Kind), AgentSlug: agentSlug,
				PromptTemplate: st.PromptTemplate, DependsOn: st.DependsOn,
				TimeoutSeconds: st.TimeoutSeconds, MaxRetry: st.MaxRetry,
				OnError: string(st.OnError), OutputArtifact: st.OutputArtifact,
			})
		}
		payload.Workflows = append(payload.Workflows, bw)
	}
	return payload, report, nil
}

// ImportWorkspace decrypts and merge-imports a backup envelope into the
// workspace. Existing data is upserted by natural key; nothing is deleted.
func (u *OpsUseCase) ImportWorkspace(ctx context.Context, workspaceID, userID uuid.UUID, envelope []byte, password string) (*BackupReport, error) {
	if len(envelope) == 0 || len(envelope) > 10*1024*1024 {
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
	if payload.Format != backupFormat || payload.Version != backupVersion {
		return nil, domain.ErrInvalidInput
	}
	report := &BackupReport{Warnings: []string{}}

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
		}
	}

	// 5. Workflows (natural key: slug), steps resolved by agent slug.
	for _, bw := range payload.Workflows {
		steps := make([]WorkflowStepInput, 0, len(bw.Steps))
		missing := ""
		for _, bs := range bw.Steps {
			artifact := ""
			if bs.OutputArtifact != nil {
				artifact = *bs.OutputArtifact
			}
			in := WorkflowStepInput{
				StepKey: bs.StepKey, Name: bs.Name, Kind: bs.Kind,
				PromptTemplate: bs.PromptTemplate, DependsOn: bs.DependsOn,
				TimeoutSeconds: bs.TimeoutSeconds, MaxRetry: bs.MaxRetry,
				OnError: bs.OnError, OutputArtifact: artifact,
			}
			if bs.Kind != "approval" || bs.AgentSlug != "" {
				agent, ok := agentBySlug[bs.AgentSlug]
				if !ok {
					missing = bs.AgentSlug
					break
				}
				in.AgentID = agent.ID
			}
			steps = append(steps, in)
		}
		if missing != "" {
			report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": agent "+missing+" tidak ditemukan")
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
			report.Warnings = append(report.Warnings, "workflow "+bw.Slug+": "+err.Error())
			continue
		}
		if bw.Status == string(domain.WorkflowPublished) && wf.Status != domain.WorkflowPublished {
			if _, err := u.SetWorkflowStatus(ctx, workspaceID, userID, wf.ID, domain.WorkflowPublished); err != nil {
				report.Warnings = append(report.Warnings, "workflow publish "+bw.Slug+": "+err.Error())
			}
		}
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
