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
		// Degraded: first health check failed transiently (M8-B).
		return next == ConnConnected || next == ConnDegraded || next == ConnReconnectReq || next == ConnDisconnected || next == ConnArchived
	case ConnConnected:
		return next == ConnDegraded || next == ConnReconnectReq || next == ConnDisconnected || next == ConnArchived
	case ConnDegraded:
		return next == ConnConnected || next == ConnReconnectReq || next == ConnDisconnected || next == ConnArchived
	case ConnReconnectReq:
		return next == ConnConnected || next == ConnDisconnected || next == ConnArchived
	case ConnDisconnected:
		return next == ConnPendingAuth || next == ConnConnected || next == ConnDegraded || next == ConnReconnectReq || next == ConnArchived
	case ConnArchived:
		return false
	}
	return false
}

// UsableForRun is the single definition of an account that may execute a
// run (M8-B): connected, or degraded (transient failure) once its cooldown
// has passed. The worker gate and every selector use this, ending the old
// contradiction where quota_priority considered degraded usable but the
// worker demanded exactly connected.
func (a *MuseAccount) UsableForRun(now time.Time) bool {
	if a == nil || a.ArchivedAt != nil {
		return false
	}
	switch a.ConnectionStatus {
	case ConnConnected:
		return !a.InCooldown(now)
	case ConnDegraded:
		return !a.InCooldown(now)
	}
	return false
}

// InCooldown reports whether the account is inside its cooldown window.
func (a *MuseAccount) InCooldown(now time.Time) bool {
	return a != nil && a.CooldownUntil != nil && a.CooldownUntil.After(now)
}

// QuotaExhausted reports whether the measured quota snapshot is full.
func (a *MuseAccount) QuotaExhausted() bool {
	if a == nil || a.QuotaSnapshot == nil {
		return false
	}
	switch v := a.QuotaSnapshot["percent_used"].(type) {
	case float64:
		return v >= 100
	case int:
		return v >= 100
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
	Email               *string
	SecretRefID         *uuid.UUID
	ConnectionStatus    ConnectionStatus
	HealthCheckedAt     *time.Time
	LastErrorCode       *string
	LastErrorAt         *time.Time
	// M8-B health scheduler state.
	NextCheckAt         *time.Time
	CooldownUntil       *time.Time
	ConsecutiveFailures int
	LastHealthError     *string
	QuotaSnapshot       map[string]any
	// M8-C per-account egress policy (proxy metadata + vault ref only).
	Egress     EgressPolicy
	CreatedBy  *uuid.UUID
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
