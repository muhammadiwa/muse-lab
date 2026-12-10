package filestore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/google/uuid"
)

func TestLocalRoundTripAndIsolation(t *testing.T) {
	ctx := context.Background()
	fs := NewLocal(t.TempDir())
	wsA, wsB := uuid.New(), uuid.New()
	name := uuid.NewString() + ".txt"
	data := []byte("isi lampiran")

	if err := fs.Save(ctx, wsA, name, bytes.NewReader(data)); err != nil {
		t.Fatalf("save: %v", err)
	}
	rc, err := fs.Open(ctx, wsA, name)
	if err != nil {
		t.Fatalf("open own workspace: %v", err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != string(data) {
		t.Fatalf("round-trip = %q, want %q", got, data)
	}
	if _, err := fs.Open(ctx, wsB, name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open other workspace err = %v, want ErrNotExist", err)
	}
	for _, bad := range []string{"../escape.txt", "a/b.txt", "..", ""} {
		if _, err := fs.Open(ctx, wsA, bad); err == nil {
			t.Errorf("open unsafe name %q accepted", bad)
		}
		if err := fs.Save(ctx, wsA, bad, bytes.NewReader(data)); err == nil {
			t.Errorf("save unsafe name %q accepted", bad)
		}
	}
	if err := fs.Delete(ctx, wsA, name); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := fs.Open(ctx, wsA, name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open after delete err = %v, want ErrNotExist", err)
	}
	// Delete is idempotent.
	if err := fs.Delete(ctx, wsA, name); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}
