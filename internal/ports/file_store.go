package ports

import (
	"context"
	"io"

	"github.com/google/uuid"
)

// FileStore persists uploaded file bytes keyed by workspace and stored
// name. Implementations must never let a stored name escape its root.
type FileStore interface {
	Save(ctx context.Context, workspaceID uuid.UUID, storedName string, r io.Reader) error
	Open(ctx context.Context, workspaceID uuid.UUID, storedName string) (io.ReadCloser, error)
	Delete(ctx context.Context, workspaceID uuid.UUID, storedName string) error
}
