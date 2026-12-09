package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type createAgentRequest struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	RoleKey     string `json:"role_key"`
}

type agentResponse struct {
	ID              string  `json:"id"`
	Slug            string  `json:"slug"`
	DisplayName     string  `json:"display_name"`
	Description     *string `json:"description,omitempty"`
	RoleKey         *string `json:"role_key,omitempty"`
	Status          string  `json:"status"`
	ActiveVersion   *string `json:"active_version_id,omitempty"`
	AccountLabel    *string `json:"account_label,omitempty"`
	CapacityPercent *int    `json:"capacity_percent,omitempty"`
}

func toAgentResponse(a *domain.Agent) agentResponse {
	resp := agentResponse{
		ID:          a.ID.String(),
		Slug:        a.Slug,
		DisplayName: a.DisplayName,
		Description: a.Description,
		RoleKey:     a.RoleKey,
		Status:      string(a.Status),
	}
	if a.ActiveVersionID != nil {
		v := a.ActiveVersionID.String()
		resp.ActiveVersion = &v
	}
	return resp
}

type createVersionRequest struct {
	PersonaName        string         `json:"persona_name"`
	PersonaDescription string         `json:"persona_description,omitempty"`
	SystemInstruction  string         `json:"system_instruction"`
	ProviderKey        string         `json:"provider_key,omitempty"`
	ModelKey           string         `json:"model_key,omitempty"`
	Temperature        *float64       `json:"temperature,omitempty"`
	MaxOutputTokens    *int           `json:"max_output_tokens,omitempty"`
	TimeoutSeconds     int            `json:"timeout_seconds,omitempty"`
	MaxConcurrency     int            `json:"max_concurrency,omitempty"`
	FallbackPolicy     map[string]any `json:"fallback_policy,omitempty"`
	ToolPolicy         map[string]any `json:"tool_policy,omitempty"`
	ContextPolicy      map[string]any `json:"context_policy,omitempty"`
}

type versionResponse struct {
	ID          string `json:"id"`
	VersionNo   int    `json:"version_no"`
	PersonaName string `json:"persona_name"`
	ProviderKey string `json:"provider_key"`
	ModelKey    string `json:"model_key"`
	ConfigHash  string `json:"config_hash"`
}

type publishRequest struct {
	VersionID string `json:"version_id"`
}

type setBindingsRequest struct {
	Bindings []struct {
		AccountID string `json:"account_id"`
		Role      string `json:"role"`
		Priority  int    `json:"priority"`
		Enabled   *bool  `json:"enabled,omitempty"`
	} `json:"bindings"`
}

type updateAgentRequest struct {
	Slug        *string `json:"slug,omitempty"`
	DisplayName *string `json:"display_name,omitempty"`
	Description *string `json:"description,omitempty"`
	RoleKey     *string `json:"role_key,omitempty"`
}

type cloneAgentRequest struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"display_name,omitempty"`
}

type skillRequest struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	ContentRef  string `json:"content_ref"`
}

type updateSkillRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	ContentRef  *string `json:"content_ref,omitempty"`
	Status      *string `json:"status,omitempty"`
	Version     *int    `json:"version,omitempty"`
}

type skillResponse struct {
	ID          uuid.UUID          `json:"id"`
	WorkspaceID uuid.UUID          `json:"workspace_id"`
	Name        string             `json:"name"`
	Slug        string             `json:"slug"`
	Description *string            `json:"description,omitempty"`
	ContentRef  string             `json:"content_ref"`
	Version     int                `json:"version"`
	Status      domain.SkillStatus `json:"status"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

func toSkillResponse(sk *domain.Skill) skillResponse {
	return skillResponse{
		ID: sk.ID, WorkspaceID: sk.WorkspaceID, Name: sk.Name, Slug: sk.Slug,
		Description: sk.Description, ContentRef: sk.ContentRef, Version: sk.Version,
		Status: sk.Status, CreatedAt: sk.CreatedAt, UpdatedAt: sk.UpdatedAt,
	}
}

type setVersionSkillsRequest struct {
	VersionID string `json:"version_id"`
	Skills    []struct {
		SkillID string         `json:"skill_id"`
		Enabled *bool          `json:"enabled,omitempty"`
		Config  map[string]any `json:"config,omitempty"`
	} `json:"skills"`
}

type versionSkillResponse struct {
	SkillID     uuid.UUID          `json:"skill_id"`
	SkillName   string             `json:"skill_name"`
	SkillSlug   string             `json:"skill_slug"`
	SkillStatus domain.SkillStatus `json:"skill_status"`
	Enabled     bool               `json:"enabled"`
	Config      map[string]any     `json:"config,omitempty"`
}

func toVersionSkillResponses(in []domain.VersionSkill) []versionSkillResponse {
	out := make([]versionSkillResponse, 0, len(in))
	for i := range in {
		out = append(out, versionSkillResponse{
			SkillID: in[i].SkillID, SkillName: in[i].SkillName, SkillSlug: in[i].SkillSlug,
			SkillStatus: in[i].SkillStatus, Enabled: in[i].Enabled, Config: in[i].Config,
		})
	}
	return out
}

type testAgentRequest struct {
	Prompt string `json:"prompt"`
}

type testAgentEvent struct {
	Kind  string         `json:"kind"`
	Text  string         `json:"text,omitempty"`
	Code  string         `json:"code,omitempty"`
	Usage map[string]any `json:"usage,omitempty"`
}
