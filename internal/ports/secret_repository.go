package ports

import (
	"context"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/domain"
)

// SecretRepository persists envelope-encrypted secret references. The
// ciphertext and wrapped data key live here; never plaintext.
type SecretRepository interface {
	CreateSecretRef(ctx context.Context, s *domain.SecretRef) error
	GetSecretRef(ctx context.Context, id uuid.UUID) (*domain.SecretRef, error)
	UpdateSecretValue(ctx context.Context, id uuid.UUID, ciphertext, wrappedKey []byte, kekFingerprint, maskedHint string) error
	RevokeSecretRef(ctx context.Context, id uuid.UUID) error
}
