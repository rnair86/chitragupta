// Command chitragupta serves the application. With a subcommand it runs an operator task instead.
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := runWithInput(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	return runWithInput(ctx, args, getenv, strings.NewReader(""), stdout, stderr)
}

// runWithInput logs to stdout only when serving, so a subcommand's stdout carries nothing but its result.
func runWithInput(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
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
	case sandboxExecCommand:
		return sandboxExec(args[1:], stderr)
	case "seed":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--force-dev") {
			logger.Error("usage: seed [--force-dev]")
			return 2
		}
		if err := seed(ctx, getenv, stdout, len(args) == 2); err != nil {
			logger.Error("seed failed", "error", err)
			return 1
		}
		return 0
	case "admin":
		if len(args) < 2 {
			logger.Error("usage: admin set-password|create-user|create-token <username> ...")
			return 2
		}
		switch args[1] {
		case "set-password", "create-user":
			if len(args) != 3 {
				logger.Error("usage: admin set-password|create-user <username>")
				return 2
			}
			command := adminSetPassword
			if args[1] == "create-user" {
				command = adminCreateUser
			}
			if err := command(ctx, getenv, args[2], stdin, stdout); err != nil {
				logger.Error("admin "+args[1]+" failed", "error", err)
				return 1
			}
			return 0
		case "rotate-signing-key":
			if len(args) != 2 {
				logger.Error("usage: admin rotate-signing-key")
				return 2
			}
			if err := adminRotateSigningKey(ctx, getenv, stdout); err != nil {
				logger.Error("admin rotate-signing-key failed", "error", err)
				return 1
			}
			return 0
		case "create-token":
			opts, err := parseCreateTokenArgs(args[2:])
			if err != nil {
				logger.Error("usage: admin create-token <username> --scopes <csv> [--name <label>] [--expires <duration>] [--print]", "error", err)
				return 2
			}
			if err := adminCreateToken(ctx, getenv, opts, stdout); err != nil {
				logger.Error("admin create-token failed", "error", err)
				return 1
			}
			return 0
		default:
			logger.Error("usage: admin set-password|create-user|create-token <username> ...")
			return 2
		}
	case "backup":
		if len(args) != 1 {
			logger.Error("backup takes no arguments")
			return 2
		}
		if err := backup(ctx, getenv, stdout); err != nil {
			logger.Error("backup failed", "error", err)
			return 1
		}
		return 0
	case "restore":
		if len(args) != 2 {
			logger.Error("usage: restore <backup file>")
			return 2
		}
		if err := restore(ctx, getenv, args[1], stdout); err != nil {
			logger.Error("restore failed", "error", err)
			return 1
		}
		return 0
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
