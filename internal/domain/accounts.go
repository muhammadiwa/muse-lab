package domain

import (
	"time"

	"github.com/google/uuid"
)

// ConnectionStatus is the lifecycle state of a provider account connection.
type ConnectionStatus string

const (
	ConnPendingAuth  ConnectionStatus = "pending_auth"
	ConnConnected    ConnectionStatus = "connected"
	ConnDegraded     ConnectionStatus = "degraded"
	ConnReconnectReq ConnectionStatus = "reconnect_required"
	ConnDisconnected ConnectionStatus = "disconnected"
	ConnArchived     ConnectionStatus = "archived"
)

// CanTransition reports whether moving from s to next is allowed.
// `connected` requires a successful health check; it is never inferred.
func (s ConnectionStatus) CanTransition(next ConnectionStatus) bool {
	if s == next {
		return true
	}
	switch s {
	case ConnPendingAuth:
		return next == ConnConnected || next == ConnDisconnected || next == ConnArchived
	case ConnConnected:
		return next == ConnDegraded || next == ConnReconnectReq || next == ConnDisconnected || next == ConnArchived
	case ConnDegraded:
		return next == ConnConnected || next == ConnReconnectReq || next == ConnDisconnected || next == ConnArchived
	case ConnReconnectReq:
		return next == ConnConnected || next == ConnDisconnected || next == ConnArchived
	case ConnDisconnected:
		return next == ConnPendingAuth || next == ConnConnected || next == ConnReconnectReq || next == ConnArchived
	case ConnArchived:
		return false
	}
	return false
}

// SecretRef is a database reference to an envelope-encrypted secret.
type SecretRef struct {
	ID                  uuid.UUID
	WorkspaceID         uuid.UUID
	Provider            string
	VaultKey            string
	SecretType          string
	EncryptedCiphertext []byte
	WrappedDataKey      []byte
	KekFingerprint      string
	MaskedHint          string
	RotationDueAt       *time.Time
	CreatedBy           *uuid.UUID
	RevokedAt           *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// MuseAccount is a provider connection owned by a workspace.
type MuseAccount struct {
	ID                  uuid.UUID
	WorkspaceID         uuid.UUID
	ProviderKey         string
	Label               string
	ExternalSubjectHash *string
	DisplayIdentity     *string
	AvatarURL           *string
	Email               *string
	SecretRefID         *uuid.UUID
	ConnectionStatus    ConnectionStatus
	HealthCheckedAt     *time.Time
	LastErrorCode       *string
	LastErrorAt         *time.Time
	QuotaSnapshot       map[string]any
	CreatedBy           *uuid.UUID
	ArchivedAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}
