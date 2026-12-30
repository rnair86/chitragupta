package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	httptransport "github.com/rnair86/chitragupta/backend/internal/transport/http"
	"github.com/rnair86/chitragupta/backend/templates"
)

const databaseFile = "chitragupta.db"

// serve locks, backs up before an upgrade and migrates the data directory before it listens,
// and holds the lock until it returns.
func serve(ctx context.Context, getenv func(string) string, logger *slog.Logger) error {
	cfg, err := loadServeConfig(getenv)
	if err != nil {
		return err
	}
	applyMemoryLimit(getenv)

	if err := os.MkdirAll(cfg.dataDir, 0o700); err != nil {
		return fmt.Errorf("creating the data directory: %w", err)
	}
	lock, err := sqlite.Lock(cfg.dataDir)
	if err != nil {
		return fmt.Errorf("locking the data directory: %w", err)
	}
	defer lock.Close()
	cfg.database.Version = version
	store, err := sqlite.Open(ctx, filepath.Join(cfg.dataDir, databaseFile), cfg.database)
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()
	if store.UpgradeBackup != "" {
		logger.Info("pre-upgrade backup written", "path", store.UpgradeBackup)
	}

	// A host without Typst still serves; exports and document saves fail until the toolchain is installed.
	renderer, err := newRenderer(ctx, cfg.render, logger)
	if err != nil {
		return err
	}
	application := app.NewWithOptions(store, argon2.New(), app.Options{
		SessionTTL:      cfg.sessionTTL,
		ProfileTokenTTL: cfg.profileTokenTTL,
		LoginRate:       cfg.loginRate,
		WriteRate:       cfg.writeRate,
		IdempotencyTTL:  cfg.idempotencyTTL,
		RenderRate:      cfg.renderRate,
		RenderQueue:     cfg.renderQueue,
		RenderWorkers:   cfg.renderWorkers,
		LinkTTL:         cfg.linkTTL,
		Renderer:        renderer,
		BaseURL:         cfg.baseURL.Scheme + "://" + cfg.baseURL.Host,
	})
	if err := application.LoadSigningKey(ctx); err != nil {
		return err
	}
	bootstrappedUser, created, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return getenv("ADMIN_USERNAME"), getenv("ADMIN_PASSWORD")
	})
	if err != nil {
		return fmt.Errorf("bootstrapping admin: %w", err)
	}
	if created {
		logger.Info("bootstrapped admin account", "username", bootstrappedUser)
	}

	installed, err := application.SyncBuiltinTemplates(ctx, templates.Builtins())
	if err != nil {
		return fmt.Errorf("syncing built-in templates: %w", err)
	}
	for _, t := range installed {
		logger.Info("installed built-in template version", "builtin_key", t.Key, "version", t.Version)
	}

	listener, err := net.Listen("tcp", listenAddr(getenv))
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}
	server := &http.Server{
		Handler: httptransport.NewHandler(httptransport.Config{
			BaseURL:        cfg.baseURL,
			TrustedProxies: cfg.trustedProxies,
			Version:        version,
			Logger:         logger,
			App:            application,
			CookieSecure:   cfg.cookieSecure,
			Ready:          store.Ready,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	maintCtx, stopMaint := context.WithCancel(ctx)
	maintDone := make(chan struct{})
	go func() {
		defer close(maintDone)
		application.RunMaintenance(maintCtx, app.DefaultMaintenanceInterval, logger)
	}()
	defer func() {
		stopMaint()
		<-maintDone
	}()

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	// Retention waits for a successful start, and for any running backup, while requests are
	// already served. A failure only leaves extra copies.
	if err := sqlite.PrunePreUpgradeBackups(ctx, cfg.dataDir, cfg.keepPreUpgrade); err != nil {
		logger.Warn("pruning pre-upgrade backups failed", "error", err)
	}
	logger.Info("listening", "address", listener.Addr().String(), "version", version)

	select {
	case err := <-served:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}
	return nil
}
