package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

// restore needs only DATA_DIR. It takes the server lock, so it refuses while a server runs.
func restore(ctx context.Context, getenv func(string) string, source string, stdout io.Writer) error {
	dir := dataDirectory(getenv)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the data directory: %w", err)
	}
	lock, err := sqlite.Lock(dir)
	if errors.Is(err, sqlite.ErrLocked) {
		return fmt.Errorf("server is running: %w", err)
	}
	if err != nil {
		return fmt.Errorf("locking the data directory: %w", err)
	}
	defer lock.Close()
	replaced, err := sqlite.Restore(ctx, lock, dir, source, sqlite.RestoreOptions{})
	if err != nil {
		return err
	}
	if replaced != "" {
		if _, err := fmt.Fprintln(stdout, replaced); err != nil {
			return fmt.Errorf("printing the recovery directory: %w", err)
		}
	}
	return nil
}
