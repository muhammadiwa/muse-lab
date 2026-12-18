package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sentinel domain errors.
var (
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("conflict")
	ErrInvalidInput        = errors.New("invalid input")
	ErrUnauthenticated     = errors.New("unauthenticated")
	ErrForbidden           = errors.New("forbidden")
	ErrProviderUnreachable = errors.New("provider unreachable")
	// ErrMFARequired: password was correct but a TOTP/recovery code is
	// still needed. Distinct so the login UI can ask for the code.
	ErrMFARequired = errors.New("mfa required")
)

// ValidationError carries a human-readable message that is safe to show
// to the user (expression syntax, partial-run prerequisites, ...). It
// matches ErrInvalidInput via errors.Is so existing handling still works.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }

// UserStatus is a user account's lifecycle state.
type UserStatus string

const (
	UserStatusActive   UserStatus = "active"
	UserStatusLocked   UserStatus = "locked"
	UserStatusDisabled UserStatus = "disabled"
)

// User is a platform identity. It is NOT scoped to a workspace.
type User struct {
	ID           uuid.UUID
	Email        string
	DisplayName  string
	PasswordHash string
	MFAEnabled   bool
	// Envelope-encrypted TOTP secret (active + pending enrollment).
	// Never serialized to API responses.
	MFASecretCiphertext  []byte
	MFASecretWrappedKey  []byte
	MFAPendingCiphertext []byte
	MFAPendingWrappedKey []byte
	// TokenVersion invalidates outstanding tokens when bumped (revoke
	// all sessions / password change).
	TokenVersion int
	Status       UserStatus
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Role is a workspace-scoped permission level.
type Role string

const (
	RoleOwner    Role = "owner"
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// IsValid reports whether the role is a known value.
func (r Role) IsValid() bool {
	switch r {
	case RoleOwner, RoleAdmin, RoleOperator, RoleViewer:
		return true
	}
	return false
}

// Workspace is the tenant boundary.
type Workspace struct {
	ID         uuid.UUID
	Name       string
	Slug       string
	Timezone   string
	Locale     string
	Settings   map[string]any
	CreatedBy  uuid.UUID
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Membership binds a user to a workspace with a role.
type Membership struct {
	WorkspaceID uuid.UUID
	UserID      uuid.UUID
	Role        Role
	Status      string
	JoinedAt    time.Time
}
