// Command chitragupta serves the application. With a subcommand it runs an operator task instead.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	httptransport "github.com/rnair86/chitragupta/backend/internal/transport/http"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run logs to stdout only when serving, so a subcommand's stdout carries nothing but its result.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		logger := slog.New(slog.NewJSONHandler(stdout, nil))
		if err := serve(ctx, getenv, logger); err != nil {
			logger.Error("serving failed", "error", err)
			return 1
		}
		return 0
	}

	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	switch args[0] {
	case "healthcheck":
		if err := healthcheck(ctx, listenAddr(getenv)); err != nil {
			logger.Error("healthcheck failed", "error", err)
			return 1
		}
		return 0
	default:
		logger.Error("unknown subcommand", "subcommand", args[0])
		return 2
	}
}

func serve(ctx context.Context, getenv func(string) string, logger *slog.Logger) error {
	cfg, err := loadServeConfig(getenv)
	if err != nil {
		return err
	}
	applyMemoryLimit(getenv)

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
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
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
