package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// AccountUseCase manages provider account connections and their encrypted
// credentials.
type AccountUseCase struct {
	accounts ports.AccountRepository
	secrets  ports.SecretRepository
	bindings ports.AgentRepository
	vault    ports.Vault
	provider ports.ProviderAdapter
	audit    *AuditService
}

func NewAccountUseCase(
	accounts ports.AccountRepository,
	secrets ports.SecretRepository,
	bindings ports.AgentRepository,
	vault ports.Vault,
	provider ports.ProviderAdapter,
	audit *AuditService,
) *AccountUseCase {
	return &AccountUseCase{accounts: accounts, secrets: secrets, bindings: bindings, vault: vault, provider: provider, audit: audit}
}

type ConnectAccountInput struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	ProviderKey string
	Label       string
	Credential  string
}

// Connect validates the credential against the provider, stores it encrypted
// (envelope) in the database, and records the account. The credential is never
// returned, logged, or persisted in plaintext.
func (u *AccountUseCase) Connect(ctx context.Context, in ConnectAccountInput) (*domain.MuseAccount, error) {
	label := strings.TrimSpace(in.Label)
	if label == "" || strings.TrimSpace(in.Credential) == "" {
		return nil, domain.ErrInvalidInput
	}
	if in.ProviderKey != u.provider.ProviderKey() {
		return nil, errors.New("provider tidak didukung")
	}

	meta, err := u.provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: in.ProviderKey,
		Label:       label,
		Credential:  in.Credential,
	})
	if err != nil {
		return nil, err
	}

	ciphertext, wrapped, err := u.vault.Encrypt([]byte(in.Credential))
	if err != nil {
		return nil, err
	}
	secret := &domain.SecretRef{
		ID:                  uuid.New(),
		WorkspaceID:         in.WorkspaceID,
		Provider:            in.ProviderKey,
		VaultKey:            "accounts/" + uuid.NewString(),
		SecretType:          in.ProviderKey + "_credential",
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
		ProviderKey:         in.ProviderKey,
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
	health, herr := u.provider.HealthCheck(ctx, acc)
	status := domain.ConnReconnectReq
	var errCode *string
	if herr == nil && health.Healthy {
		status = domain.ConnConnected
		if health.QuotaPercent != nil {
			acc.QuotaSnapshot = map[string]any{
				"percent_used": *health.QuotaPercent,
				"text":         orStr(health.QuotaText),
			}
		}
	} else if herr != nil {
		e := herr.Error()
		errCode = &e
	}
	if uerr := u.accounts.UpdateAccountStatus(ctx, in.WorkspaceID, acc.ID, status, errCode, acc.QuotaSnapshot); uerr != nil {
		return nil, uerr
	}
	acc.ConnectionStatus = status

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
	health, herr := u.provider.HealthCheck(ctx, acc)
	status := domain.ConnReconnectReq
	var errCode *string
	var quota map[string]any
	if herr == nil && health.Healthy {
		status = domain.ConnConnected
		if health.QuotaPercent != nil {
			quota = map[string]any{
				"percent_used": *health.QuotaPercent,
				"text":         orStr(health.QuotaText),
			}
		}
	} else if herr != nil {
		e := herr.Error()
		errCode = &e
	}
	if !acc.ConnectionStatus.CanTransition(status) {
		status = acc.ConnectionStatus
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.QuotaSnapshot = quota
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

// Reconnect re-validates the stored credential against the provider and
// refreshes connection status. The credential is read from the vault, never
// from the client.
func (u *AccountUseCase) Reconnect(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if acc.SecretRefID == nil {
		return nil, domain.ErrNotFound
	}
	secret, err := u.secrets.GetSecretRef(ctx, *acc.SecretRefID)
	if err != nil {
		return nil, err
	}
	plain, err := u.vault.Decrypt(secret.EncryptedCiphertext, secret.WrappedDataKey)
	if err != nil {
		// Credential unusable (e.g. KEK rotated): require re-auth.
		_ = u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnReconnectReq, strPtr("credential_unreadable"), nil)
		return nil, domain.ErrUnauthenticated
	}

	if _, cerr := u.provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: acc.ProviderKey, Label: acc.Label, Credential: string(plain),
	}); cerr != nil {
		_ = u.accounts.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnReconnectReq, strPtr(cerr.Error()), nil)
		return nil, cerr
	}

	health, herr := u.provider.HealthCheck(ctx, acc)
	status := domain.ConnReconnectReq
	var errCode *string
	var quota map[string]any
	if herr == nil && health.Healthy {
		status = domain.ConnConnected
		if health.QuotaPercent != nil {
			quota = map[string]any{"percent_used": *health.QuotaPercent, "text": orStr(health.QuotaText)}
		}
	} else if herr != nil {
		e := herr.Error()
		errCode = &e
	}
	if !acc.ConnectionStatus.CanTransition(status) {
		status = acc.ConnectionStatus
	}
	if err := u.accounts.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.QuotaSnapshot = quota
	return acc, nil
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

// Rotate replaces the stored credential with a new one (re-encrypted).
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
	ct, wk, err := u.vault.Encrypt([]byte(newCredential))
	if err != nil {
		return nil, err
	}
	if err := u.secrets.UpdateSecretValue(ctx, *acc.SecretRefID, ct, wk, u.vault.Fingerprint(), maskHint(newCredential)); err != nil {
		return nil, err
	}
	u.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.credential_rotated",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

// Usage returns the account's provider-reported usage (quota snapshot).
func (u *AccountUseCase) Usage(ctx context.Context, workspaceID, id uuid.UUID) (map[string]any, error) {
	acc, err := u.accounts.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"account_id": acc.ID.String(),
		"provider":   acc.ProviderKey,
		"quota":      acc.QuotaSnapshot,
		"source":     "provider",
	}, nil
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

func maskHint(cred string) string {
	r := []rune(strings.TrimSpace(cred))
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

func orStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
