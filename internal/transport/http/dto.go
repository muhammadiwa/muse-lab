package httpapi

import (
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// --- Auth DTOs ---

type registerRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authResponse struct {
	UserID       string       `json:"user_id"`
	AccessToken  string       `json:"access_token"`
	AccessExpiry int64        `json:"access_expires_at"`
	RefreshToken string       `json:"refresh_token"`
	User         userResponse `json:"user"`
}

type userResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
}

// --- Workspace DTOs ---

type createWorkspaceRequest struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Timezone string `json:"timezone"`
	Locale   string `json:"locale"`
}

type workspaceResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Role string `json:"role,omitempty"`
}

// --- Account DTOs ---

type connectAccountRequest struct {
	ProviderKey string `json:"provider_key"`
	Label       string `json:"label"`
	Credential  string `json:"credential"`
}

type boundAgentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type accountResponse struct {
	ID               string          `json:"id"`
	ProviderKey      string          `json:"provider_key"`
	Label            string          `json:"label"`
	DisplayIdentity  *string         `json:"display_identity,omitempty"`
	ConnectionStatus string          `json:"connection_status"`
	HealthCheckedAt  *string         `json:"health_checked_at,omitempty"`
	Quota            map[string]any  `json:"quota,omitempty"`
	LastError        *string         `json:"last_error,omitempty"`
	BoundAgents      []boundAgentRef `json:"bound_agents"`
	BoundCount       int             `json:"bound_count"`
}

func toAccountResponse(a *domain.MuseAccount) accountResponse {
	resp := accountResponse{
		ID:               a.ID.String(),
		ProviderKey:      a.ProviderKey,
		Label:            a.Label,
		DisplayIdentity:  a.DisplayIdentity,
		ConnectionStatus: string(a.ConnectionStatus),
		Quota:            a.QuotaSnapshot,
		LastError:        a.LastErrorCode,
		BoundAgents:      []boundAgentRef{},
	}
	if a.HealthCheckedAt != nil {
		v := a.HealthCheckedAt.UTC().Format(time.RFC3339)
		resp.HealthCheckedAt = &v
	}
	return resp
}

// --- Agent DTOs ---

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
