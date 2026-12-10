package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serveOnce starts the release, waits until it listens and stops it again.
func serveOnce(t *testing.T, release string, values map[string]string) string {
	t.Helper()
	previous := version
	version = release
	defer func() { version = previous }()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(writerFunc(func(line []byte) (int, error) {
		if bytes.Contains(line, []byte(`"msg":"listening"`)) {
			defer cancel()
		}
		return logs.Write(line)
	}), nil))
	if err := serve(ctx, env(values), logger); err != nil {
		t.Fatalf("serving %s: %v\n%s", release, err, &logs)
	}
	return logs.String()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestServeBacksUpEachUpgradeAndPrunes(t *testing.T) {
	dir := t.TempDir()
	values := map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dir,
		"GOMEMLIMIT": "off", "BACKUP_KEEP_PRE_UPGRADE": "2",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
	}
	backups := func() []string {
		matches, err := filepath.Glob(filepath.Join(dir, "backups", "pre-upgrade-*.db"))
		if err != nil {
			t.Fatal(err)
		}
		return matches
	}

	for range 2 {
		serveOnce(t, "v0.1.0", values)
	}
	if got := backups(); len(got) != 0 {
		t.Fatalf("backups after a fresh install and restart = %v", got)
	}

	for _, release := range []string{"v0.2.0", "v0.3.0", "v0.4.0"} {
		// Backup names carry milliseconds, which orders the retention.
		time.Sleep(2 * time.Millisecond)
		if logs := serveOnce(t, release, values); !strings.Contains(logs, "pre-upgrade backup written") {
			t.Errorf("%s did not log its backup: %s", release, logs)
		}
	}
	got := backups()
	if len(got) != 2 {
		t.Fatalf("backups = %v, want the newest two", got)
	}
	for _, name := range got {
		if strings.Contains(name, "pre-upgrade-v0.1.0-") {
			t.Errorf("the oldest backup survived: %s", name)
		}
	}
}

func TestServeContinuesWhenPruningFails(t *testing.T) {
	dir := t.TempDir()
	// A file where the backup directory belongs makes retention fail.
	if err := os.WriteFile(filepath.Join(dir, "backups"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	logs := serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dir, "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
	})
	if !strings.Contains(logs, "pruning pre-upgrade backups failed") {
		t.Errorf("logs = %s", logs)
	}
}
