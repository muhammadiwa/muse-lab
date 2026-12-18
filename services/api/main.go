package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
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
	"github.com/muse-lab/muse-creative-lab/internal/ports"
	httpapi "github.com/muse-lab/muse-creative-lab/internal/transport/http"
)

func main() {
	// Operator password reset (single-user self-host, no email service):
	//   api reset-password <email>
	// Reads the new password from stdin (one line), hashes it, bumps
	// token_version (all sessions revoked) and disables MFA so a locked
	// out owner can get back in. Requires the same env as the server.
	if len(os.Args) > 1 && os.Args[1] == "reset-password" {
		if err := runResetPassword(os.Args[2:]); err != nil {
			slog.Error("reset-password failed", "err", err)
			os.Exit(1)
		}
		return
	}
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
	// The mock provider accepts any credential: register it only in
	// local/test or with ALLOW_MOCK_PROVIDER=1, never by default in
	// production. Without registration, provider_key=mock is rejected.
	providers := []ports.ProviderAdapter{museAdapter}
	var extraProviders []ports.ProviderAdapter
	if cfg.MockProviderAllowed() {
		extraProviders = append(extraProviders, mock.New())
		providers = append(providers, mock.New())
	} else {
		log.Info("mock provider disabled", "app_env", cfg.AppEnv)
	}

	authSvc := application.NewAuthUseCase(store, hasher, tokens, audit)
	authSvc.SetVault(vaultAdapter)
	wsSvc := application.NewWorkspaceUseCase(store, audit)
	accountsSvc := application.NewAccountUseCase(store, store, store, vaultAdapter, museAdapter, audit, extraProviders...)
	// Exit-IP echo for Uji egress (M8-C); empty = default ipify.
	accountsSvc.SetEgressTestURL(os.Getenv("EGRESS_TEST_URL"))
	agentsSvc := application.NewAgentUseCase(store, store, store, vaultAdapter, audit, providers...)
	runtimeSvc := application.NewRuntimeUseCase(store, agentsSvc, store, store, store, audit, log)
	var fileStore ports.FileStore
	switch cfg.FileStorageBackend {
	case "local":
		fileStore = filestore.NewLocal(cfg.FileStorageDir)
	case "r2":
		r2Store, ferr := filestore.NewR2(
			filestore.R2Endpoint(cfg.R2AccountID), cfg.R2Bucket,
			cfg.R2AccessKeyID, cfg.R2SecretAccessKey)
		if ferr != nil {
			return ferr
		}
		fileStore = r2Store
	default:
		return fmt.Errorf("FILE_STORAGE_BACKEND %q tidak dikenal (pakai local atau r2)", cfg.FileStorageBackend)
	}
	runtimeSvc.SetFileStore(fileStore)
	runtimeSvc.SetThreadBindingDisabled(os.Getenv("MUSE_THREAD_BINDING") == "0")
	runtimeSvc.SetSecretVault(vaultAdapter, store)
	runtimeSvc.SetMCPClient(mcpclient.New())
	dashSvc := application.NewDashboardUseCase(store, store, store)
	opsSvc := application.NewOpsUseCase(store, agentsSvc, accountsSvc, runtimeSvc, audit, log)
	opsSvc.SetFileStore(fileStore)
	if cfg.BackupScheduleHours > 0 {
		opsSvc.StartScheduledBackup(ctx, cfg.BackupDir, cfg.BackupPassword, cfg.BackupKeep,
			time.Duration(cfg.BackupScheduleHours)*time.Hour, time.Minute)
		log.Info("scheduled backup enabled", "every_hours", cfg.BackupScheduleHours, "dir", cfg.BackupDir, "keep", cfg.BackupKeep)
	}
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
	runtimeSvc.SetAccountRepository(store)

	// Durable in-process worker: claims runs under lease, recovers after
	// restart via lease expiry (EP-03). Stops with the signal context.
	go runtimeSvc.RunWorker(ctx, fmt.Sprintf("api-%d", os.Getpid()), 500*time.Millisecond)

	// M8-B periodic account health-check: light (auth-only) and full
	// (quota+profile) sweeps driven by next_check_at in Postgres, so a
	// restart resumes the schedule instead of re-checking everything.
	go accountsSvc.RunHealthChecker(ctx, 15*time.Second)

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
	server.SetSearch(application.NewSearchUseCase(store, audit))
	server.SetHardening(httpapi.HardeningOptions{
		AppEnv:                    cfg.AppEnv,
		TrustProxy:                cfg.TrustProxy,
		CookieSecure:              cfg.CookieSecure,
		RateLimitAuthPerMinute:    cfg.RateLimitAuthPerMinute,
		RateLimitWebhookPerMinute: cfg.RateLimitWebhookPerMinute,
		RefreshCookieMaxAge:       cfg.RefreshTokenTTL,
	})

	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: server.Handler(cfg.CORSAllowedOrigins),
		// Slow-loris guards. No Read/WriteTimeout: WebSocket streams and
		// long agent runs are legitimate long-lived responses; the body
		// ceiling lives in the router (MaxBytesHandler).
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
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

func runResetPassword(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: api reset-password <email>  (new password read from stdin)")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.RunMigrations(ctx, pool); err != nil {
		return err
	}
	store := postgres.NewStore(pool)
	user, err := store.GetUserByEmail(ctx, args[0])
	if err != nil {
		return fmt.Errorf("user %q not found", args[0])
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1024))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(raw), "\r\n")
	if len(password) < 8 {
		return fmt.Errorf("new password must be at least 8 characters (read from stdin)")
	}
	hash, err := security.NewArgon2Hasher().Hash(ctx, password)
	if err != nil {
		return err
	}
	if _, err := store.UpdatePasswordHash(ctx, user.ID, hash); err != nil {
		return err
	}
	if err := store.DisableMFA(ctx, user.ID); err != nil {
		return err
	}
	fmt.Printf("Password for %s reset; all sessions revoked and MFA disabled. Log in with the new password.\n", user.Email)
	return nil
}
