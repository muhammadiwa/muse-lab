package filestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Local stores file bytes on disk under {root}/{workspaceID}/{storedName}.
// Stored names are server-generated (uuid + ext) and re-validated here so
// no caller input can escape the root.
type Local struct {
	root string
}

func NewLocal(root string) *Local {
	if strings.TrimSpace(root) == "" {
		root = filepath.Join("data", "files")
	}
	return &Local{root: root}
}

func (l *Local) path(workspaceID uuid.UUID, storedName string) (string, error) {
	if storedName == "" || storedName != filepath.Base(storedName) || strings.Contains(storedName, "..") {
		return "", fmt.Errorf("filestore: unsafe stored name %q", storedName)
	}
	return filepath.Join(l.root, workspaceID.String(), storedName), nil
}

func (l *Local) Save(_ context.Context, workspaceID uuid.UUID, storedName string, r io.Reader) error {
	p, err := l.path(workspaceID, storedName)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, p)
}

func (l *Local) Open(_ context.Context, workspaceID uuid.UUID, storedName string) (io.ReadCloser, error) {
	p, err := l.path(workspaceID, storedName)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("filestore: %w", os.ErrNotExist)
		}
		return nil, err
	}
	return f, nil
}

func (l *Local) Delete(_ context.Context, workspaceID uuid.UUID, storedName string) error {
	p, err := l.path(workspaceID, storedName)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
