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

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/templates"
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

func TestServeInstallsBuiltinTemplatesOnce(t *testing.T) {
	dir := t.TempDir()
	values := map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dir, "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
	}
	const installed = `"msg":"installed built-in template version","builtin_key":"resume-classic","version":1`
	if logs := serveOnce(t, "v0.1.0", values); !strings.Contains(logs, installed) {
		t.Errorf("first start did not install the template: %s", logs)
	}
	if logs := serveOnce(t, "v0.1.0", values); strings.Contains(logs, "installed built-in template version") {
		t.Errorf("restart installed again: %s", logs)
	}

	store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tmpl, err := store.TemplateByBuiltinKey(t.Context(), "resume-classic")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestTemplateVersion(t.Context(), tmpl.ID)
	if err != nil || latest.Version != 1 {
		t.Fatalf("latest version after two starts = %+v, %v", latest, err)
	}
	source, err := store.TemplateSource(t.Context(), latest.SourceHash)
	if err != nil || source != string(templates.Builtins()[0].Source) {
		t.Errorf("stored source differs from the embedded one (%v)", err)
	}
}

// A host without Typst still serves; only rendering is unavailable.
func TestServeStartsWithoutARenderer(t *testing.T) {
	logs := serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": t.TempDir(), "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
		"BUNDLED_FONTS_DIR": t.TempDir(),
	})
	if !strings.Contains(logs, "PDF rendering is unavailable") {
		t.Errorf("logs = %s", logs)
	}
}

func TestServeWarmsFontDiscoveryAtStartup(t *testing.T) {
	fonts := t.TempDir()
	if err := os.WriteFile(filepath.Join(fonts, "Some.ttf"), []byte("font"), 0o600); err != nil {
		t.Fatal(err)
	}
	logs := serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": t.TempDir(), "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
		"BUNDLED_FONTS_DIR": fonts, "CUSTOM_FONTS_DIR": filepath.Join(t.TempDir(), "missing"),
	})
	for _, want := range []string{`"msg":"renderer ready"`, `"msg":"discovered fonts","count":2`} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %s: %s", want, logs)
		}
	}
}
