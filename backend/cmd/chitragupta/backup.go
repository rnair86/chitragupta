package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

func backup(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	keep, err := intSetting(getenv, "BACKUP_KEEP_MANUAL", 5, 1)
	if err != nil {
		return err
	}
	timeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	path, err := sqlite.Backup(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.BackupOptions{
		Kind: sqlite.ManualBackup, KeepManual: keep, BusyTimeoutMS: timeout,
	})
	if path != "" {
		if _, writeErr := fmt.Fprintln(stdout, path); writeErr != nil {
			err = errors.Join(err, fmt.Errorf("printing the backup path: %w", writeErr))
		}
	}
	return err
}
