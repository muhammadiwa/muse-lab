package application

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
)

// Integration test against a real database. Skipped when TEST_DATABASE_URL
// is not provided.
func TestConnectAccountIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x11}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	audit := NewAuditService(store, log)
	svc := NewAccountUseCase(store, store, store, v, mock.New(), audit)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}

	acc, err := svc.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID,
		UserID:      userID,
		ProviderKey: "mock",
		Credential:  "integration-credential-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if acc.ConnectionStatus != "connected" {
		t.Fatalf("status = %s, want connected", acc.ConnectionStatus)
	}
	t.Logf("account %s status %s quota %v", acc.ID, acc.ConnectionStatus, acc.QuotaSnapshot)
}

func TestConnectAccountCookieOnlyIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	store := postgres.NewStore(pool)
	v, err := vault.NewEnvelope(bytes.Repeat([]byte{0x11}, 32))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	audit := NewAuditService(store, log)
	svc := NewAccountUseCase(store, store, store, v, mock.New(), audit)

	var wsID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT w.id, w.created_by FROM workspaces w WHERE w.created_by IS NOT NULL LIMIT 1`).Scan(&wsID, &userID); err != nil {
		t.Fatalf("find workspace: %v", err)
	}

	acc, err := svc.Connect(ctx, ConnectAccountInput{
		WorkspaceID: wsID,
		UserID:      userID,
		ProviderKey: "mock",
		Credential:  "integration-credential-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("connect cookie-only: %v", err)
	}
	if acc.Label != "Akun mock" {
		t.Fatalf("label = %q, want fallback Akun mock", acc.Label)
	}
}
