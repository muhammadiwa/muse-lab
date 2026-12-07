package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/muse-lab/muse-creative-lab/internal/adapters/postgres"
	"github.com/muse-lab/muse-creative-lab/internal/adapters/security"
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

	authSvc := application.NewAuthService(store, hasher, tokens, audit)
	wsSvc := application.NewWorkspaceService(store, audit)

	server := httpapi.NewServer(
		authSvc,
		wsSvc,
		tokens,
		log,
		func(ctx context.Context) error {
			return pool.Ping(ctx)
		},
	)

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
