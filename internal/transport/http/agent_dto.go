package httpapi

import "github.com/muse-lab/muse-creative-lab/internal/domain"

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
	PersonaName        string `json:"persona_name"`
	PersonaDescription string `json:"persona_description"`
	SystemInstruction  string `json:"system_instruction"`
	ProviderKey        string `json:"provider_key"`
	ModelKey           string `json:"model_key"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
	MaxConcurrency     int    `json:"max_concurrency"`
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
	} `json:"bindings"`
}