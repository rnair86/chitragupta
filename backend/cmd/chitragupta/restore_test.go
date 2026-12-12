package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

func TestRestoreWhileServerIsRunning(t *testing.T) {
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
		case <-server:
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
	backupFile := filepath.Join(t.TempDir(), "backup.db")
	writeBackupFixture(t, backupFile, restoreSchema("backup"))

	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"restore", backupFile}, env(map[string]string{"DATA_DIR": dir}), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "server is running") || stdout.Len() != 0 {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, &stdout, &stderr)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "replaced-") {
			t.Errorf("a running server's files were moved: %s", e.Name())
		}
	}
}

func TestBackupStopRestoreAndRestart(t *testing.T) {
	dir := t.TempDir()
	addr := freeAddr(t)
	serverEnv := env(map[string]string{
		"DATA_DIR": dir, "APP_BASE_URL": "http://" + addr, "LISTEN_ADDR": addr, "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
	})
	startServer := func() (stop func()) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan int, 1)
		go func() { done <- run(ctx, nil, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) }()
		deadline := time.Now().Add(5 * time.Second)
		for run(ctx, []string{"healthcheck"}, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) != 0 {
			if time.Now().After(deadline) {
				t.Fatal("server did not start")
			}
			time.Sleep(10 * time.Millisecond)
		}
		return func() {
			cancel()
			if code := <-done; code != 0 {
				t.Errorf("server exited with %d", code)
			}
		}
	}

	stop := startServer()
	live := filepath.Join(dir, databaseFile)
	writeBackupFixture(t, live, "INSERT INTO system_settings VALUES ('sample', 'before')")
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"backup"}, serverEnv, &stdout, &stderr); code != 0 {
		t.Fatalf("backup exit = %d, stderr = %s", code, &stderr)
	}
	backupPath := strings.TrimSpace(stdout.String())
	writeBackupFixture(t, live, "UPDATE system_settings SET value = 'after' WHERE key = 'sample'")
	stop()

	stdout.Reset()
	stderr.Reset()
	if code := run(t.Context(), []string{"restore", backupPath}, serverEnv, &stdout, &stderr); code != 0 {
		t.Fatalf("restore exit = %d, stderr = %s", code, &stderr)
	}
	replaced := strings.TrimSpace(stdout.String())
	if filepath.Dir(replaced) != dir || !strings.HasPrefix(filepath.Base(replaced), "replaced-") {
		t.Fatalf("stdout = %q", replaced)
	}
	if got := sampleValue(t, filepath.Join(replaced, databaseFile)); got != "after" {
		t.Errorf("replaced value = %q, want after", got)
	}

	stop = startServer()
	defer stop()
	if got := sampleValue(t, live); got != "before" {
		t.Errorf("restored value = %q, want before", got)
	}
	if _, err := sqlite.SchemaState(t.Context(), live); err != nil {
		t.Error(err)
	}
}

func TestRestoreUsage(t *testing.T) {
	for _, args := range [][]string{{"restore"}, {"restore", "a", "b"}} {
		var stderr bytes.Buffer
		if code := run(t.Context(), args, env(nil), &bytes.Buffer{}, &stderr); code != 2 {
			t.Errorf("%v exit = %d, want 2", args, code)
		}
	}
}

func TestRestoreRefusesBadBackupAndLeavesLiveFiles(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, databaseFile)
	writeBackupFixture(t, live, restoreSchema("live"))
	before, _ := os.ReadFile(live)
	foreign := filepath.Join(t.TempDir(), "foreign.db")
	writeBackupFixture(t, foreign, "CREATE TABLE unrelated (value)")
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"restore", foreign}, env(map[string]string{"DATA_DIR": dir}), &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "not a Chitragupta database") {
		t.Errorf("exit = %d, stderr = %q", code, &stderr)
	}
	if after, _ := os.ReadFile(live); !bytes.Equal(before, after) {
		t.Error("live database changed")
	}
}

func restoreSchema(value string) string {
	return "PRAGMA application_id = 0x43484750; PRAGMA user_version = 1; CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT); " +
		"INSERT INTO system_settings VALUES ('sample', '" + value + "')"
}

func sampleValue(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRowContext(t.Context(), "SELECT value FROM system_settings WHERE key = 'sample'").Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
