package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const maxStdinPasswordBytes = 4096

// adminSetPassword resets the system admin password from stdin against an already-migrated
// database. It runs alongside a live server without taking the serve lock.
func adminSetPassword(ctx context.Context, getenv func(string) string, username string, stdin io.Reader, stdout io.Writer) error {
	password, err := readPasswordStdin(stdin)
	if err != nil {
		return err
	}
	if err := domain.ValidateUsername(username); err != nil {
		return err
	}
	if err := domain.ValidatePassword(password); err != nil {
		return err
	}

	busyTimeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	readers, err := intSetting(getenv, "DB_READERS", 4, 1)
	if err != nil {
		return err
	}
	store, err := sqlite.OpenCurrent(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.Options{
		BusyTimeoutMS: busyTimeout,
		Readers:       readers,
	})
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()

	application := app.New(store, argon2.New())
	if err := application.RecoverAdminPassword(ctx, username, password); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "password updated for %s\n", username); err != nil {
		return fmt.Errorf("writing result: %w", err)
	}
	return nil
}

// readPasswordStdin reads a password from stdin, stripping at most one trailing line ending
// without trimming spaces.
func readPasswordStdin(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxStdinPasswordBytes+1))
	if err != nil {
		return "", fmt.Errorf("reading password from stdin: %w", err)
	}
	if len(raw) > maxStdinPasswordBytes {
		return "", fmt.Errorf("password input exceeds %d bytes: %w", maxStdinPasswordBytes, domain.ErrInvalidInput)
	}
	s := string(raw)
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	return s, nil
}
