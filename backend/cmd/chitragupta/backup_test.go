package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

func TestBackupWhileServerIsRunning(t *testing.T) {
	dir := t.TempDir()
	addr := freeAddr(t)
	ctx, stop := context.WithCancel(t.Context())
	server := make(chan int, 1)
	serverEnv := env(map[string]string{
		"DATA_DIR": dir, "APP_BASE_URL": "http://" + addr, "LISTEN_ADDR": addr, "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
	})
	go func() { server <- run(ctx, nil, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) }()
	t.Cleanup(func() {
		stop()
		select {
		case code := <-server:
			if code != 0 {
				t.Errorf("server exited with %d", code)
			}
		case <-time.After(15 * time.Second):
			t.Error("server did not stop")
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for run(ctx, []string{"healthcheck"}, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("server did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	source := filepath.Join(dir, databaseFile)
	writeBackupFixture(t, source, "INSERT INTO system_settings VALUES ('sample', 'fictional')")
	before, err := sqlite.SchemaState(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	backupEnv := env(map[string]string{"DATA_DIR": dir, "TRUSTED_PROXIES": "ignored by backup", "DB_READERS": "ignored"})
	if code := run(ctx, []string{"backup"}, backupEnv, &stdout, &stderr); code != 0 {
		t.Fatalf("backup exit = %d, stderr = %s", code, &stderr)
	}
	copyPath := strings.TrimSpace(stdout.String())
	if filepath.Dir(copyPath) != filepath.Join(dir, "backups") || stderr.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", &stdout, &stderr)
	}
	db, err := sql.Open("sqlite", copyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var integrity, value string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("backup integrity = %q, %v", integrity, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT value FROM system_settings WHERE key='sample'").Scan(&value); err != nil || value != "fictional" {
		t.Fatalf("backup value = %q, %v", value, err)
	}
	after, err := sqlite.SchemaState(ctx, source)
	if err != nil || after != before {
		t.Errorf("source state after backup = %+v, %v, want %+v", after, err, before)
	}
}

func TestBackupRefusesUnsupportedDatabase(t *testing.T) {
	for _, name := range []string{"missing", "foreign", "newer"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "db-data")
			path := filepath.Join(dir, databaseFile)
			var before []byte
			wantError := "no initialized Chitragupta database"
			if name != "missing" {
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				schema := "CREATE TABLE unrelated (value)"
				wantError = "not a Chitragupta database"
				if name == "newer" {
					schema = "PRAGMA application_id = 0x43484750; PRAGMA user_version = 999; CREATE TABLE system_settings (key, value); PRAGMA journal_mode = WAL"
					wantError = "database schema is newer"
				}
				writeBackupFixture(t, path, schema)
				var err error
				if before, err = os.ReadFile(path); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"backup"}, env(map[string]string{"DATA_DIR": dir}), &stdout, &stderr)
			if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), wantError) {
				t.Errorf("exit = %d, stdout = %q, stderr = %q, want %q", code, &stdout, &stderr, wantError)
			}
			entries, err := os.ReadDir(dir)
			if name == "missing" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("missing data directory changed: %v, %v", entries, err)
				}
			} else if err != nil || len(entries) != 1 || entries[0].Name() != databaseFile {
				t.Fatalf("refused data directory changed: %v, %v", entries, err)
			} else if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("refused database changed: %v", err)
			}
		})
	}
}

func writeBackupFixture(t *testing.T, path, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), statement)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
}
