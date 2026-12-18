package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/egress"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// M8-C: per-account proxy/egress, fail-closed.
//
// The policy (mode/scheme/host/port/metadata) lives in
// muse_accounts.egress_policy; proxy credentials live only in the vault
// (secret type proxy_credential), referenced by secret_ref_id inside the
// policy. Every provider call for the account carries the resolved
// egress in ctx (ports.WithProviderCall) so HTTP, the Noise WebSocket
// (incl. its fallback candidate), the approval sentinel, health checks,
// and the profile fetch all exit the same way — or fail explicitly with
// proxy_unavailable. There is no silent direct fallback and no
// sing-box/WireGuard/pool: one account, one optional proxy.

// EgressInput is one egress update. Username/Password are pointers:
// nil keeps the stored credentials, a pointer to "" clears them, a
// pointer to a value replaces them. They are write-only.
type EgressInput struct {
	Mode            string
	Scheme          string
	Host            string
	Port            int
	Username        *string
	Password        *string
	Pinned          bool
	ExpectedCountry string
	ExpectedASN     string
	Note            string
}

type proxyCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// SetEgress validates and persists the account's egress policy, storing
// or revoking proxy credentials in the vault as needed, and audits the
// change (metadata only — never credentials).
func (u *AccountUseCase) SetEgress(ctx context.Context, workspaceID, userID, accountID uuid.UUID, in EgressInput) (*domain.MuseAccount, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	if m := strings.ToLower(strings.TrimSpace(in.Mode)); m != "" &&
		m != domain.EgressModeDirect && m != domain.EgressModeProxy {
		return nil, &domain.ValidationError{Message: "Mode egress harus 'direct' atau 'proxy'."}
	}
	policy := domain.EgressPolicy{
		Mode:            in.Mode,
		Scheme:          in.Scheme,
		Host:            in.Host,
		Port:            in.Port,
		Pinned:          in.Pinned,
		ExpectedCountry: in.ExpectedCountry,
		ExpectedASN:     in.ExpectedASN,
		Note:            in.Note,
	}.Normalized()
	if err := policy.Validate(); err != nil {
		return nil, err
	}

	oldRef := acc.Egress.SecretRefID
	if policy.IsProxy() {
		keep := in.Username == nil && in.Password == nil
		clear := (in.Username != nil && strings.TrimSpace(*in.Username) == "") &&
			(in.Password == nil || *in.Password == "")
		switch {
		case keep:
			policy.SecretRefID = oldRef
		case clear:
			policy.SecretRefID = nil
		default:
			creds := proxyCredentials{}
			if in.Username != nil {
				creds.Username = strings.TrimSpace(*in.Username)
			}
			if in.Password != nil {
				creds.Password = *in.Password
			}
			if creds.Username == "" && creds.Password != "" {
				return nil, &domain.ValidationError{Message: "Username proxy wajib diisi bila password diisi."}
			}
			ref, serr := u.storeProxyCredentials(ctx, workspaceID, userID, oldRef, creds)
			if serr != nil {
				return nil, serr
			}
			policy.SecretRefID = ref
		}
	}
	if err := u.accounts.UpdateAccountEgress(ctx, workspaceID, accountID, policy); err != nil {
		return nil, err
	}
	// Revoke the replaced/cleared credential only after the new policy
	// is durable, so a failed update never strands the account.
	if oldRef != nil && (policy.SecretRefID == nil || *policy.SecretRefID != *oldRef) {
		_ = u.secrets.RevokeSecretRef(ctx, *oldRef)
	}
	acc.Egress = policy
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.egress_updated",
		ResourceType: "account", ResourceID: accountID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{
			"mode": policy.Mode, "scheme": policy.Scheme,
			"host": policy.Host, "port": policy.Port,
			"has_credentials": policy.HasCredentials(),
		},
	})
	return acc, nil
}

// storeProxyCredentials encrypts proxy credentials into the vault,
// reusing the existing secret row when one is being rotated.
func (u *AccountUseCase) storeProxyCredentials(ctx context.Context, workspaceID, userID uuid.UUID, oldRef *uuid.UUID, creds proxyCredentials) (*uuid.UUID, error) {
	raw, err := json.Marshal(creds)
	if err != nil {
		return nil, err
	}
	ciphertext, wrapped, err := u.vault.Encrypt(raw)
	if err != nil {
		return nil, err
	}
	hint := maskHint(creds.Username)
	if oldRef != nil {
		if err := u.secrets.UpdateSecretValue(ctx, *oldRef, ciphertext, wrapped, u.vault.Fingerprint(), hint); err == nil {
			return oldRef, nil
		}
		// Stored ref is gone/revoked: fall through and create a fresh one.
	}
	secret := &domain.SecretRef{
		ID:                  uuid.New(),
		WorkspaceID:         workspaceID,
		Provider:            "egress",
		VaultKey:            "egress/" + uuid.NewString(),
		SecretType:          "proxy_credential",
		EncryptedCiphertext: ciphertext,
		WrappedDataKey:      wrapped,
		KekFingerprint:      u.vault.Fingerprint(),
		MaskedHint:          hint,
		CreatedBy:           &userID,
	}
	if err := u.secrets.CreateSecretRef(ctx, secret); err != nil {
		return nil, err
	}
	return &secret.ID, nil
}

// resolveEgress decrypts the account's proxy credentials for one call.
// A proxy policy whose credentials cannot be read is an explicit
// ErrProxyUnavailable — callers must fail closed, never go direct.
func resolveEgress(ctx context.Context, secrets ports.SecretRepository, vault ports.Vault, acc *domain.MuseAccount) (*ports.ResolvedEgress, error) {
	policy := acc.Egress.Normalized()
	if !policy.IsProxy() {
		return &ports.ResolvedEgress{Mode: domain.EgressModeDirect}, nil
	}
	if err := policy.Validate(); err != nil {
		return nil, fmt.Errorf("%w: konfigurasi proxy akun tidak valid", domain.ErrProxyUnavailable)
	}
	resolved := &ports.ResolvedEgress{
		Mode:   domain.EgressModeProxy,
		Scheme: policy.Scheme,
		Host:   policy.Host,
		Port:   policy.Port,
	}
	if policy.SecretRefID == nil {
		return resolved, nil
	}
	if secrets == nil || vault == nil {
		return nil, fmt.Errorf("%w: kredensial proxy tidak dapat dibaca", domain.ErrProxyUnavailable)
	}
	secret, err := secrets.GetSecretRef(ctx, *policy.SecretRefID)
	if err != nil || secret.RevokedAt != nil {
		return nil, fmt.Errorf("%w: kredensial proxy tidak ditemukan di vault", domain.ErrProxyUnavailable)
	}
	plain, err := vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
	if err != nil {
		return nil, fmt.Errorf("%w: kredensial proxy tidak dapat didekripsi", domain.ErrProxyUnavailable)
	}
	var creds proxyCredentials
	if err := json.Unmarshal(plain, &creds); err != nil {
		return nil, fmt.Errorf("%w: kredensial proxy rusak", domain.ErrProxyUnavailable)
	}
	resolved.Username = creds.Username
	resolved.Password = creds.Password
	return resolved, nil
}

// providerCallContext attaches account identity + resolved egress to ctx
// for one provider call. Resolution failure is carried as EgressErr so
// the adapter fails closed instead of dialing direct.
func providerCallContext(ctx context.Context, secrets ports.SecretRepository, vault ports.Vault, acc *domain.MuseAccount) context.Context {
	call := ports.ProviderCall{AccountID: acc.ID}
	resolved, err := resolveEgress(ctx, secrets, vault, acc)
	if err != nil {
		call.EgressErr = err
	} else {
		call.Egress = resolved
	}
	return ports.WithProviderCall(ctx, call)
}

// EgressCredentialHint returns the masked hint of the stored proxy
// credential (safe to show), or "" when none is stored.
func (u *AccountUseCase) EgressCredentialHint(ctx context.Context, acc *domain.MuseAccount) string {
	if acc == nil || acc.Egress.SecretRefID == nil {
		return ""
	}
	hint, err := u.MaskedHint(ctx, *acc.Egress.SecretRefID)
	if err != nil {
		return ""
	}
	return hint
}

// isProxyFailure reports whether a provider failure is attributable to
// the account's egress proxy rather than its session (M8-C). Such
// failures degrade + cooldown; they never demand reconnect.
func isProxyFailure(code string, err error) bool {
	if errors.Is(err, domain.ErrProxyUnavailable) {
		return true
	}
	text := strings.ToLower(code)
	if err != nil {
		text += " " + strings.ToLower(err.Error())
	}
	return strings.Contains(text, "proxy_unavailable") ||
		strings.Contains(text, "proxyconnect") ||
		strings.Contains(text, "proxy connect")
}

// TestEgressResult is the Uji egress outcome shown in the UI.
type TestEgressResult struct {
	OK        bool   `json:"ok"`
	Mode      string `json:"mode"`
	Scheme    string `json:"scheme,omitempty"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	ExitIP    string `json:"exit_ip,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// TestEgress really dials out through the account's egress to an
// IP-echo endpoint and reports the observed exit IP + latency, or an
// honest fail-closed error. It never retries direct.
func (u *AccountUseCase) TestEgress(ctx context.Context, workspaceID, userID, accountID uuid.UUID) (*TestEgressResult, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, accountID)
	if err != nil {
		return nil, err
	}
	policy := acc.Egress.Normalized()
	out := &TestEgressResult{Mode: policy.Mode}
	if policy.IsProxy() {
		out.Scheme, out.Host, out.Port = policy.Scheme, policy.Host, policy.Port
	}
	resolved, rerr := resolveEgress(ctx, u.secrets, u.vault, acc)
	if rerr != nil {
		out.Error = rerr.Error()
	} else {
		res := egress.TestEgress(ctx, resolved, u.egressTestURL)
		out.OK, out.ExitIP, out.LatencyMs, out.Error = res.OK, res.ExitIP, res.LatencyMs, res.Error
	}
	result := "success"
	if !out.OK {
		result = "failed"
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.egress_tested",
		ResourceType: "account", ResourceID: accountID.String(), Result: result,
		TraceID: TraceIDFrom(ctx),
		Metadata: map[string]any{
			"mode": out.Mode, "scheme": out.Scheme, "host": out.Host,
			"port": out.Port, "ok": out.OK, "latency_ms": out.LatencyMs,
		},
	})
	return out, nil
}
