package main

import (
	"context"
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
	_, err = sqlite.Backup(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.BackupOptions{
		Kind: sqlite.ManualBackup, KeepManual: keep, BusyTimeoutMS: timeout,
		Report: func(path string) error {
			if _, err := fmt.Fprintln(stdout, path); err != nil {
				return fmt.Errorf("printing the backup path: %w", err)
			}
			return nil
		},
	})
	return err
}
