package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// AccountUseCase manages provider account connections and their encrypted
// credentials.
type AccountUseCase struct {
	accounts  ports.AccountRepository
	secrets   ports.SecretRepository
	bindings  ports.AgentRepository
	vault     ports.Vault
	providers map[string]ports.ProviderAdapter
	audit     *AuditService
}

func NewAccountUseCase(
	accounts ports.AccountRepository,
	secrets ports.SecretRepository,
	bindings ports.AgentRepository,
	vault ports.Vault,
	primary ports.ProviderAdapter,
	audit *AuditService,
	extra ...ports.ProviderAdapter,
) *AccountUseCase {
	reg := make(map[string]ports.ProviderAdapter)
	if primary != nil {
		reg[primary.ProviderKey()] = primary
	}
	for _, p := range extra {
		if p != nil {
			reg[p.ProviderKey()] = p
		}
	}
	return &AccountUseCase{
		accounts: accounts, secrets: secrets, bindings: bindings,
		vault: vault, providers: reg, audit: audit,
	}
}

func (u *AccountUseCase) providerFor(key string) (ports.ProviderAdapter, error) {
	if p, ok := u.providers[key]; ok {
		return p, nil
	}
	return nil, errors.New("provider tidak didukung")
}

type ConnectAccountInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	ProviderKey string
	Credential  string
}

// Connect validates the credential against the provider, stores it encrypted
// (envelope) in the database, and records the account. The credential is never
// returned, logged, or persisted in plaintext.
func (u *AccountUseCase) Connect(ctx context.Context, in ConnectAccountInput) (*domain.MuseAccount, error) {
	if strings.TrimSpace(in.Credential) == "" {
		return nil, domain.ErrInvalidInput
	}
	providerKey := strings.TrimSpace(in.ProviderKey)
	if providerKey == "" {
		providerKey = "muse"
	}
	provider, err := u.providerFor(providerKey)
	if err != nil {
		return nil, err
	}

	meta, err := provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: providerKey,
		Credential:  in.Credential,
	})
	if err != nil {
		return nil, err
	}
	// Label always comes from the provider account itself (profile name
	// fetched by the health check below); identity/fallback is only the
	// initial value before that fetch.
	label := "Akun " + providerKey
	if meta.DisplayIdentity != nil && *meta.DisplayIdentity != "" {
		label = *meta.DisplayIdentity
	}

	ciphertext, wrapped, err := u.vault.Encrypt([]byte(in.Credential))
	if err != nil {
		return nil, err
	}
	secret := &domain.SecretRef{
		ID:                  uuid.New(),
		WorkspaceID:         in.WorkspaceID,
		Provider:            providerKey,
		VaultKey:            "accounts/" + uuid.NewString(),
		SecretType:          providerKey + "_credential",
		EncryptedCiphertext: ciphertext,
		WrappedDataKey:      wrapped,
		KekFingerprint:      u.vault.Fingerprint(),
		MaskedHint:          maskHint(in.Credential),
		CreatedBy:           &in.UserID,
	}
	if err := u.secrets.CreateSecretRef(ctx, secret); err != nil {
		return nil, err
	}

	acc := &domain.MuseAccount{
		ID:                  uuid.New(),
		WorkspaceID:         in.WorkspaceID,
		ProviderKey:         providerKey,
		Label:               label,
		ExternalSubjectHash: meta.ExternalSubjectHash,
		DisplayIdentity:     meta.DisplayIdentity,
		SecretRefID:         &secret.ID,
		ConnectionStatus:    domain.ConnPendingAuth,
		CreatedBy:           &in.UserID,
	}
	if err := u.accounts.CreateAccount(ctx, acc); err != nil {
		return nil, err
	}

	// Health check decides `connected`; never inferred from token presence.
	status, errCode, quota, health := u.runHealthCheck(ctx, provider, acc, in.Credential)
	if uerr := u.accounts.UpdateAccountStatus(ctx, in.WorkspaceID, acc.ID, status, errCode, quota); uerr != nil {
		return nil, uerr
	}
	acc.ConnectionStatus = status
	acc.LastErrorCode = errCode
	acc.QuotaSnapshot = quota
	if health != nil && health.DisplayIdentity != nil {
		_ = u.accounts.UpdateAccountConnection(ctx, in.WorkspaceID, acc.ID, nil, health.DisplayIdentity, nil)
		acc.DisplayIdentity = health.DisplayIdentity
	}
	u.applyFetchedProfile(ctx, in.WorkspaceID, acc, health)

	acc.HealthCheckedAt = nowPtr()
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "account.connected",
		ResourceType: "account", ResourceID: acc.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

func (u *AccountUseCase) List(ctx context.Context, workspaceID uuid.UUID) ([]domain.MuseAccount, error) {
	return u.accounts.ListAccounts(ctx, workspaceID)
}

func (u *AccountUseCase) Get(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	return u.accounts.GetAccount(ctx, workspaceID, id)
}

// HealthCheck re-validates the connection and updates status accordingly.
func (u *AccountUseCase) HealthCheck(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	provider, err := u.providerFor(acc.ProviderKey)
	if err != nil {
		return nil, err
	}
	var plain string
	if acc.SecretRefID != nil {
		if secret, serr := u.secrets.GetSecretRef(ctx, *acc.SecretRefID); serr == nil {
			dec, derr := u.vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
			if derr != nil {
				_ = u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnReconnectReq, strPtr("credential_unreadable"), nil)
				return nil, domain.ErrUnauthenticated
			}
			plain = string(dec)
		}
	}

	status, errCode, quota, health := u.runHealthCheck(ctx, provider, acc, plain)
	if !acc.ConnectionStatus.CanTransition(status) {
		status = acc.ConnectionStatus
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.LastErrorCode = errCode
	acc.QuotaSnapshot = quota
	if health != nil && health.DisplayIdentity != nil {
		_ = u.accounts.UpdateAccountConnection(ctx, workspaceID, id, nil, health.DisplayIdentity, nil)
		acc.DisplayIdentity = health.DisplayIdentity
	}
	u.applyFetchedProfile(ctx, workspaceID, acc, health)

	auditResult := "success"
	if status != domain.ConnConnected {
		auditResult = "failed"
	}
	acc.HealthCheckedAt = nowPtr()
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: workspaceID.String(), Action: "account.health_checked",
		ResourceType: "account", ResourceID: id.String(), Result: auditResult,
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

// Disable blocks new dispatch by moving the account to disconnected.
func (u *AccountUseCase) Disable(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if !acc.ConnectionStatus.CanTransition(domain.ConnDisconnected) {
		return domain.ErrConflict
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnDisconnected, nil, nil); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.disabled",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

// Reconnect re-validates an existing account against the provider and updates
// its identity, status, and quota in the database. When newCredential is
// provided, it replaces the encrypted secret in the vault first (e.g. after a
// session expires). When empty, it reuses the stored credential.
func (u *AccountUseCase) Reconnect(ctx context.Context, workspaceID, userID, id uuid.UUID, newCredential string) (*domain.MuseAccount, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	provider, err := u.providerFor(acc.ProviderKey)
	if err != nil {
		return nil, err
	}

	cred := strings.TrimSpace(newCredential)
	if cred == "" {
		if acc.SecretRefID == nil {
			return nil, domain.ErrUnauthenticated
		}
		secret, serr := u.secrets.GetSecretRef(ctx, *acc.SecretRefID)
		if serr != nil {
			return nil, serr
		}
		dec, derr := u.vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
		if derr != nil {
			// Credential unusable (e.g. KEK rotated): require re-auth.
			_ = u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnReconnectReq, strPtr("credential_unreadable"), nil)
			return nil, domain.ErrUnauthenticated
		}
		cred = string(dec)
	}

	meta, cerr := provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: acc.ProviderKey, Credential: cred,
	})
	if cerr != nil {
		_ = u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnReconnectReq, strPtr(cerr.Error()), nil)
		return nil, cerr
	}

	if strings.TrimSpace(newCredential) != "" {
		ct, wk, eerr := u.vault.Encrypt([]byte(cred))
		if eerr != nil {
			return nil, eerr
		}
		if acc.SecretRefID != nil {
			if uerr := u.secrets.UpdateSecretValue(ctx, *acc.SecretRefID, ct, wk, u.vault.Fingerprint(), maskHint(cred)); uerr != nil {
				return nil, uerr
			}
		} else {
			secret := &domain.SecretRef{
				ID:                  uuid.New(),
				WorkspaceID:         workspaceID,
				Provider:            acc.ProviderKey,
				VaultKey:            "accounts/" + uuid.NewString(),
				SecretType:          acc.ProviderKey + "_credential",
				EncryptedCiphertext: ct,
				WrappedDataKey:      wk,
				KekFingerprint:      u.vault.Fingerprint(),
				MaskedHint:          maskHint(cred),
				CreatedBy:           &userID,
			}
			if serr := u.secrets.CreateSecretRef(ctx, secret); serr != nil {
				return nil, serr
			}
			acc.SecretRefID = &secret.ID
		}
	}

	if uerr := u.accounts.UpdateAccountConnection(ctx, workspaceID, id, meta.ExternalSubjectHash, meta.DisplayIdentity, acc.SecretRefID); uerr != nil {
		return nil, uerr
	}
	if meta.ExternalSubjectHash != nil {
		acc.ExternalSubjectHash = meta.ExternalSubjectHash
	}
	if meta.DisplayIdentity != nil {
		acc.DisplayIdentity = meta.DisplayIdentity
	}

	status, errCode, quota, health := u.runHealthCheck(ctx, provider, acc, cred)
	if !acc.ConnectionStatus.CanTransition(status) {
		status = acc.ConnectionStatus
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.LastErrorCode = errCode
	acc.QuotaSnapshot = quota
	if health != nil && health.DisplayIdentity != nil {
		_ = u.accounts.UpdateAccountConnection(ctx, workspaceID, id, nil, health.DisplayIdentity, nil)
		acc.DisplayIdentity = health.DisplayIdentity
	}
	u.applyFetchedProfile(ctx, workspaceID, acc, health)

	auditResult := "success"
	if status != domain.ConnConnected {
		auditResult = "failed"
	}
	acc.HealthCheckedAt = nowPtr()
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.reconnected",
		ResourceType: "account", ResourceID: id.String(), Result: auditResult,
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

// Delete soft-archives an account and revokes its stored secret so it no longer
// appears in the active workspace pool.
func (u *AccountUseCase) Delete(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if p, perr := u.providerFor(acc.ProviderKey); perr == nil {
		_ = p.Disconnect(ctx, acc)
	}
	if acc.SecretRefID != nil {
		if err := u.secrets.RevokeSecretRef(ctx, *acc.SecretRefID); err != nil {
			return err
		}
	}
	if err := u.accounts.ArchiveAccount(ctx, workspaceID, id); err != nil {
		return err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.deleted",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

// Disconnect (unlink) revokes the connection and wipes the stored secret,
// keeping only a tombstone.
func (u *AccountUseCase) Disconnect(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if !acc.ConnectionStatus.CanTransition(domain.ConnDisconnected) {
		return domain.ErrConflict
	}
	if p, perr := u.providerFor(acc.ProviderKey); perr == nil {
		_ = p.Disconnect(ctx, acc)
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnDisconnected, nil, nil); err != nil {
		return err
	}
	if acc.SecretRefID != nil {
		if err := u.secrets.RevokeSecretRef(ctx, *acc.SecretRefID); err != nil {
			return err
		}
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.disconnected",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

// Rotate replaces the stored credential with a new one (re-encrypted) and
// re-validates the account connection against the provider.
func (u *AccountUseCase) Rotate(ctx context.Context, workspaceID, userID, id uuid.UUID, newCredential string) (*domain.MuseAccount, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if acc.SecretRefID == nil {
		return nil, domain.ErrNotFound
	}
	if strings.TrimSpace(newCredential) == "" {
		return nil, domain.ErrInvalidInput
	}
	provider, err := u.providerFor(acc.ProviderKey)
	if err != nil {
		return nil, err
	}
	meta, cerr := provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: acc.ProviderKey, Credential: newCredential,
	})
	if cerr != nil {
		return nil, cerr
	}

	ct, wk, err := u.vault.Encrypt([]byte(newCredential))
	if err != nil {
		return nil, err
	}
	if err := u.secrets.UpdateSecretValue(ctx, *acc.SecretRefID, ct, wk, u.vault.Fingerprint(), maskHint(newCredential)); err != nil {
		return nil, err
	}

	if meta.ExternalSubjectHash != nil || meta.DisplayIdentity != nil {
		_ = u.accounts.UpdateAccountConnection(ctx, workspaceID, id, meta.ExternalSubjectHash, meta.DisplayIdentity, nil)
		if meta.ExternalSubjectHash != nil {
			acc.ExternalSubjectHash = meta.ExternalSubjectHash
		}
		if meta.DisplayIdentity != nil {
			acc.DisplayIdentity = meta.DisplayIdentity
		}
	}

	status, errCode, quota, health := u.runHealthCheck(ctx, provider, acc, newCredential)
	if !acc.ConnectionStatus.CanTransition(status) {
		status = acc.ConnectionStatus
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.LastErrorCode = errCode
	acc.QuotaSnapshot = quota
	if health != nil && health.DisplayIdentity != nil {
		_ = u.accounts.UpdateAccountConnection(ctx, workspaceID, id, nil, health.DisplayIdentity, nil)
		acc.DisplayIdentity = health.DisplayIdentity
	}
	u.applyFetchedProfile(ctx, workspaceID, acc, health)

	acc.HealthCheckedAt = nowPtr()
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.credential_rotated",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

// applyFetchedProfile persists provider-reported profile data. Label is
// always the provider profile name when fetched; there is no manual label.
func (u *AccountUseCase) applyFetchedProfile(ctx context.Context, workspaceID uuid.UUID, acc *domain.MuseAccount, health *ports.HealthResult) {
	if health == nil {
		return
	}
	var labelPtr, avatarPtr, emailPtr *string
	if health.AvatarURL != nil && *health.AvatarURL != "" {
		acc.AvatarURL = health.AvatarURL
		avatarPtr = health.AvatarURL
	}
	if health.ProfileName != nil && *health.ProfileName != "" {
		acc.Label = *health.ProfileName
		labelPtr = &acc.Label
	}
	if health.Email != nil && *health.Email != "" {
		acc.Email = health.Email
		emailPtr = health.Email
	}
	if labelPtr != nil || avatarPtr != nil || emailPtr != nil {
		_ = u.accounts.UpdateAccountProfile(ctx, workspaceID, acc.ID, labelPtr, avatarPtr, emailPtr)
	}
}

func (u *AccountUseCase) runHealthCheck(ctx context.Context, provider ports.ProviderAdapter, acc *domain.MuseAccount, plain string) (domain.ConnectionStatus, *string, map[string]any, *ports.HealthResult) {
	if plain != "" {
		ctx = ports.WithProviderCredential(ctx, plain)
	}
	health, herr := provider.HealthCheck(ctx, acc)
	if herr != nil {
		e := herr.Error()
		return domain.ConnReconnectReq, &e, nil, nil
	}
	if !health.Healthy {
		code := health.ErrorCode
		if code == "" {
			code = "unhealthy"
		}
		return domain.ConnReconnectReq, &code, nil, nil
	}
	var quota map[string]any
	if health.QuotaPercent != nil || health.QuotaText != nil || len(health.Detail) > 0 {
		quota = map[string]any{}
		if health.QuotaPercent != nil {
			quota["percent_used"] = *health.QuotaPercent
		}
		if health.QuotaText != nil {
			quota["text"] = *health.QuotaText
		}
		for k, v := range health.Detail {
			quota[k] = v
		}
	}
	return domain.ConnConnected, nil, quota, &health
}

// Usage returns the account's provider-reported usage (quota snapshot).
func (u *AccountUseCase) Usage(ctx context.Context, workspaceID, id uuid.UUID) (map[string]any, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"account_id": acc.ID.String(),
		"provider":   acc.ProviderKey,
		"quota":      acc.QuotaSnapshot,
		"source":     "provider_snapshot",
	}
	if acc.QuotaSnapshot == nil {
		out["source"] = "unavailable"
	}
	if acc.HealthCheckedAt != nil {
		out["checked_at"] = acc.HealthCheckedAt.UTC().Format(time.RFC3339)
	}
	return out, nil
}

// BindingsForAccount lists agents bound to this account.
func (u *AccountUseCase) BindingsForAccount(ctx context.Context, workspaceID, accountID uuid.UUID) ([]domain.AccountBinding, error) {
	return u.bindings.ListBindingsForAccount(ctx, workspaceID, accountID)
}

// MaskedHint returns the stored masked hint for an account's secret (safe to show).
func (u *AccountUseCase) MaskedHint(ctx context.Context, secretRefID uuid.UUID) (string, error) {
	s, err := u.secrets.GetSecretRef(ctx, secretRefID)
	if err != nil {
		return "", err
	}
	return s.MaskedHint, nil
}

func strPtr(s string) *string { return &s }

func nowPtr() *time.Time { n := time.Now(); return &n }

func maskHint(cred string) string {
	r := []rune(strings.TrimSpace(cred))
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}
