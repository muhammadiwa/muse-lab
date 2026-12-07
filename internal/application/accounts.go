package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

// AccountsService manages provider account connections and their secrets.
type AccountsService struct {
	store    ports.Store
	vault    ports.Vault
	provider ports.ProviderAdapter
	audit    *AuditService
}

func NewAccountsService(store ports.Store, vault ports.Vault, provider ports.ProviderAdapter, audit *AuditService) *AccountsService {
	return &AccountsService{store: store, vault: vault, provider: provider, audit: audit}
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
func (s *AccountsService) Connect(ctx context.Context, in ConnectAccountInput) (*domain.MuseAccount, error) {
	label := strings.TrimSpace(in.Label)
	if label == "" || strings.TrimSpace(in.Credential) == "" {
		return nil, domain.ErrInvalidInput
	}
	if in.ProviderKey != s.provider.ProviderKey() {
		return nil, errors.New("provider tidak didukung")
	}

	meta, err := s.provider.Connect(ctx, ports.ConnectInput{
		ProviderKey: in.ProviderKey,
		Label:       label,
		Credential:  in.Credential,
	})
	if err != nil {
		return nil, err
	}

	ciphertext, wrapped, err := s.vault.Encrypt([]byte(in.Credential))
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
		KekFingerprint:      s.vault.Fingerprint(),
		MaskedHint:          maskHint(in.Credential),
		CreatedBy:           &in.UserID,
	}
	if err := s.store.CreateSecretRef(ctx, secret); err != nil {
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
	if err := s.store.CreateAccount(ctx, acc); err != nil {
		return nil, err
	}

	// Health check decides `connected`; never inferred from token presence.
	health, herr := s.provider.HealthCheck(ctx, acc)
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
	if uerr := s.store.UpdateAccountStatus(ctx, in.WorkspaceID, acc.ID, status, errCode, acc.QuotaSnapshot); uerr != nil {
		return nil, uerr
	}
	acc.ConnectionStatus = status

	s.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &in.WorkspaceID,
		ActorType:   "user", ActorID: in.UserID.String(), Action: "account.connected",
		ResourceType: "account", ResourceID: acc.ID.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return acc, nil
}

func (s *AccountsService) List(ctx context.Context, workspaceID uuid.UUID) ([]domain.MuseAccount, error) {
	return s.store.ListAccounts(ctx, workspaceID)
}

func (s *AccountsService) Get(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	return s.store.GetAccount(ctx, workspaceID, id)
}

// HealthCheck re-validates the connection and updates status accordingly.
func (s *AccountsService) HealthCheck(ctx context.Context, workspaceID, id uuid.UUID) (*domain.MuseAccount, error) {
	acc, err := s.store.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	health, herr := s.provider.HealthCheck(ctx, acc)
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
	if err := s.store.UpdateAccountStatus(ctx, workspaceID, id, status, errCode, quota); err != nil {
		return nil, err
	}
	acc.ConnectionStatus = status
	acc.QuotaSnapshot = quota
	return acc, nil
}

// Disable blocks new dispatch by moving the account to disconnected.
func (s *AccountsService) Disable(ctx context.Context, workspaceID, userID, id uuid.UUID) error {
	acc, err := s.store.GetAccount(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if !acc.ConnectionStatus.CanTransition(domain.ConnDisconnected) {
		return domain.ErrConflict
	}
	if err := s.store.UpdateAccountStatus(ctx, workspaceID, id, domain.ConnDisconnected, nil, nil); err != nil {
		return err
	}
	s.audit.Record(ctx, &ports.AuditEvent{
		WorkspaceID: &workspaceID,
		ActorType:   "user", ActorID: userID.String(), Action: "account.disabled",
		ResourceType: "account", ResourceID: id.String(), Result: "success",
		TraceID: TraceIDFrom(ctx),
	})
	return nil
}

func maskHint(cred string) string {
	c := strings.TrimSpace(cred)
	if len(c) <= 8 {
		return "****"
	}
	return c[:4] + "…" + c[len(c)-4:]
}

func orStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
