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
	Email            *string         `json:"email,omitempty"`
	ConnectionStatus string          `json:"connection_status"`
	HealthCheckedAt  *string         `json:"health_checked_at,omitempty"`
	NextCheckAt      *string         `json:"next_check_at,omitempty"`
	CooldownUntil    *string         `json:"cooldown_until,omitempty"`
	ConsecutiveFails int             `json:"consecutive_failures"`
	LastHealthError  *string         `json:"last_health_error,omitempty"`
	Quota            map[string]any  `json:"quota,omitempty"`
	LastError        *string         `json:"last_error,omitempty"`
	MaskedHint       *string         `json:"masked_hint,omitempty"`
	Egress           egressResponse  `json:"egress"`
	BoundAgents      []boundAgentRef `json:"bound_agents"`
	BoundCount       int             `json:"bound_count"`
}

// egressResponse is the per-account egress policy as shown in the UI
// (M8-C). Credentials are write-only: only has_credentials + a masked
// hint ever come back.
type egressResponse struct {
	Mode            string  `json:"mode"`
	Scheme          string  `json:"scheme,omitempty"`
	Host            string  `json:"host,omitempty"`
	Port            int     `json:"port,omitempty"`
	HasCredentials  bool    `json:"has_credentials"`
	CredentialHint  *string `json:"credential_hint,omitempty"`
	Pinned          bool    `json:"pinned,omitempty"`
	FailClosed      bool    `json:"fail_closed"`
	ExpectedCountry string  `json:"expected_country,omitempty"`
	ExpectedASN     string  `json:"expected_asn,omitempty"`
	Note            string  `json:"note,omitempty"`
}

type updateEgressRequest struct {
	Mode            string  `json:"mode"`
	Scheme          string  `json:"scheme"`
	Host            string  `json:"host"`
	Port            int     `json:"port"`
	Username        *string `json:"username"`
	Password        *string `json:"password"`
	Pinned          bool    `json:"pinned"`
	ExpectedCountry string  `json:"expected_country"`
	ExpectedASN     string  `json:"expected_asn"`
	Note            string  `json:"note"`
}

func toEgressResponse(p domain.EgressPolicy) egressResponse {
	p = p.Normalized()
	return egressResponse{
		Mode:            p.Mode,
		Scheme:          p.Scheme,
		Host:            p.Host,
		Port:            p.Port,
		HasCredentials:  p.HasCredentials(),
		Pinned:          p.Pinned,
		FailClosed:      true,
		ExpectedCountry: p.ExpectedCountry,
		ExpectedASN:     p.ExpectedASN,
		Note:            p.Note,
	}
}

type accountBindingResponse struct {
	AgentID   string `json:"agent_id"`
	AgentName string `json:"agent_name"`
	Role      string `json:"role"`
	Enabled   bool   `json:"enabled"`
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
		Email:            a.Email,
		ConnectionStatus: string(a.ConnectionStatus),
		Quota:            a.QuotaSnapshot,
		LastError:        a.LastErrorCode,
		Egress:           toEgressResponse(a.Egress),
		BoundAgents:      []boundAgentRef{},
	}
	if a.HealthCheckedAt != nil {
		v := a.HealthCheckedAt.UTC().Format(time.RFC3339)
		resp.HealthCheckedAt = &v
	}
	if a.NextCheckAt != nil {
		v := a.NextCheckAt.UTC().Format(time.RFC3339)
		resp.NextCheckAt = &v
	}
	if a.CooldownUntil != nil {
		v := a.CooldownUntil.UTC().Format(time.RFC3339)
		resp.CooldownUntil = &v
	}
	resp.ConsecutiveFails = a.ConsecutiveFailures
	resp.LastHealthError = a.LastHealthError
	return resp
}
