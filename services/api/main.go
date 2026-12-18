package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/filestore"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/mcpclient"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/mock"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/providers/muse"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/security"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/vault"
	"github.com/muse-lab/muse-creative-lab/internal/application"
	"github.com/muse-lab/muse-creative-lab/internal/config"
	"github.com/muse-lab/muse-creative-lab/internal/observability"
	httpapi "github.com/muse-lab/muse-creative-lab/internal/transport/http"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := observability.NewLogger(cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.RunMigrations(ctx, pool); err != nil {
		return err
	}

	store := postgres.NewStore(pool)
	hasher := security.NewArgon2Hasher()
	tokens := security.NewHMACTokenManager(cfg.AuthSecret, cfg.AuthIssuer, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	audit := application.NewAuditService(store, log)

	masterKey, err := cfg.MasterKey()
	if err != nil {
		return err
	}
	vaultAdapter, err := vault.NewEnvelope(masterKey)
	if err != nil {
		return err
	}

	// Kill switch for Muse Noise execution (EP-07 S705): set
	// MUSE_NOISE_EXECUTION=0 to refuse gateway execution at runtime.
	museAdapter := muse.New(muse.WithNoiseEnabled(os.Getenv("MUSE_NOISE_EXECUTION") != "0"))
	mockAdapter := mock.New()

	authSvc := application.NewAuthUseCase(store, hasher, tokens, audit)
	wsSvc := application.NewWorkspaceUseCase(store, audit)
	accountsSvc := application.NewAccountUseCase(store, store, store, vaultAdapter, museAdapter, audit, mockAdapter)
	agentsSvc := application.NewAgentUseCase(store, store, store, vaultAdapter, audit, museAdapter, mockAdapter)
	runtimeSvc := application.NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	switch cfg.FileStorageBackend {
	case "local":
		runtimeSvc.SetFileStore(filestore.NewLocal(cfg.FileStorageDir))
	case "r2":
		r2Store, ferr := filestore.NewR2(
			filestore.R2Endpoint(cfg.R2AccountID), cfg.R2Bucket,
			cfg.R2AccessKeyID, cfg.R2SecretAccessKey)
		if ferr != nil {
			return ferr
		}
		runtimeSvc.SetFileStore(r2Store)
	default:
		return fmt.Errorf("FILE_STORAGE_BACKEND %q tidak dikenal (pakai local atau r2)", cfg.FileStorageBackend)
	}
	runtimeSvc.SetThreadBindingDisabled(os.Getenv("MUSE_THREAD_BINDING") == "0")
	runtimeSvc.SetSecretVault(vaultAdapter, store)
	runtimeSvc.SetMCPClient(mcpclient.New())
	dashSvc := application.NewDashboardUseCase(store, store, store)
	opsSvc := application.NewOpsUseCase(store, agentsSvc, accountsSvc, runtimeSvc, audit, log)
	opsSvc.SetVAPIDKeys(os.Getenv("VAPID_PUBLIC_KEY"), os.Getenv("VAPID_PRIVATE_KEY"))
	opsSvc.SetSecretVault(vaultAdapter, store)
	runtimeSvc.SetNotifier(opsSvc)
	accountsSvc.SetNotifier(opsSvc)
	// Workspace settings enforcement (Settings page): account strategy,
	// destructive-tool approval, quota alerts; knowledge retrieval into
	// agent/workflow runs.
	agentsSvc.SetSettingsReader(store)
	runtimeSvc.SetSettingsReader(store)
	accountsSvc.SetSettingsReader(store)
	runtimeSvc.SetKnowledgeRetriever(opsSvc)

	// Durable in-process worker: claims runs under lease, recovers after
	// restart via lease expiry (EP-03). Stops with the signal context.
	go runtimeSvc.RunWorker(ctx, fmt.Sprintf("api-%d", os.Getpid()), 500*time.Millisecond)

	// M6 workflow reconciler: advances workflow runs as their step tasks
	// reach terminal states. All state is in PostgreSQL, so a restart
	// simply resumes from the persisted step states.
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				opsSvc.ReconcileWorkflows(ctx)
			}
		}
	}()

	server := httpapi.NewServer(
		authSvc,
		wsSvc,
		accountsSvc,
		agentsSvc,
		runtimeSvc,
		dashSvc,
		tokens,
		log,
		func(ctx context.Context) error {
			return pool.Ping(ctx)
		},
	)
	server.SetOps(opsSvc)

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: server.Handler(cfg.CORSAllowedOrigins),
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
