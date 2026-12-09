package httpapi

import (
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

type connectAccountRequest struct {
	ProviderKey string `json:"provider_key"`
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
	AvatarURL        *string         `json:"avatar_url,omitempty"`
	Email            *string         `json:"email,omitempty"`
	ConnectionStatus string          `json:"connection_status"`
	HealthCheckedAt  *string         `json:"health_checked_at,omitempty"`
	Quota            map[string]any  `json:"quota,omitempty"`
	LastError        *string         `json:"last_error,omitempty"`
	MaskedHint       *string         `json:"masked_hint,omitempty"`
	BoundAgents      []boundAgentRef `json:"bound_agents"`
	BoundCount       int             `json:"bound_count"`
}

type accountBindingResponse struct {
	AgentID   string `json:"agent_id"`
	AgentName string `json:"agent_name"`
	Role      string `json:"role"`
	Enabled   bool   `json:"enabled"`
}

type rotateCredentialRequest struct {
	Credential string `json:"credential"`
}

type reconnectAccountRequest struct {
	Credential string `json:"credential"`
}

func toAccountResponse(a *domain.MuseAccount) accountResponse {
	resp := accountResponse{
		ID:               a.ID.String(),
		ProviderKey:      a.ProviderKey,
		Label:            a.Label,
		DisplayIdentity:  a.DisplayIdentity,
		AvatarURL:        a.AvatarURL,
		Email:            a.Email,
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
