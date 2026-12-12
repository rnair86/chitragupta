package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var errStep = errors.New("injected step failure")

// testSteps returns the real steps plus the given number of working and then failing steps.
func testSteps(t *testing.T, working, failing int) []step {
	t.Helper()
	steps, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	for i := range working + failing {
		version, fail := len(steps)+1, i >= working
		steps = append(steps, step{version: version, run: func(ctx context.Context, tx *sql.Tx) error {
			if fail {
				return errStep
			}
			_, err := tx.ExecContext(ctx, "CREATE TABLE added_"+string(rune('a'+version))+" (value TEXT)")
			return err
		}})
	}
	return steps
}

func startRelease(t *testing.T, path, release string, steps []step) error {
	t.Helper()
	opts := testOptions
	opts.Version = release
	store, err := openWithSteps(t.Context(), path, opts, steps)
	if err != nil {
		return err
	}
	return store.Close()
}

func mustStart(t *testing.T, path, release string, steps []step) {
	t.Helper()
	if err := startRelease(t, path, release, steps); err != nil {
		t.Fatalf("starting %s: %v", release, err)
	}
}

func upgradeBackups(t *testing.T, path string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "pre-upgrade-*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

// settingAt returns "" for a key that was never set.
func settingAt(t *testing.T, path, key string) (value string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.QueryRow("SELECT value FROM system_settings WHERE key = ?", key).Scan(&value)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return value
}

func userVersion(t *testing.T, path string) int {
	t.Helper()
	state, err := SchemaState(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return state.Version
}

func assertSettled(t *testing.T, path, release string) {
	t.Helper()
	if got := settingAt(t, path, lastStartedVersionKey); got != release {
		t.Errorf("last_started_version = %q, want %q", got, release)
	}
	if got := settingAt(t, path, preUpgradePendingKey); got != "" {
		t.Errorf("pre_upgrade_pending = %q, want it cleared", got)
	}
}

func TestFreshInstallAndRestartTakeNoBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	steps := testSteps(t, 0, 0)
	mustStart(t, path, "v0.1.0", steps)
	mustStart(t, path, "v0.1.0", steps)
	if got := upgradeBackups(t, path); len(got) != 0 {
		t.Errorf("backups = %v, want none", got)
	}
	assertSettled(t, path, "v0.1.0")
}

func TestInterruptedFirstInstallResumesWithoutBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	if err := startRelease(t, path, "v0.1.0", testSteps(t, 0, 1)); !errors.Is(err, errStep) {
		t.Fatalf("first start = %v, want the injected failure", err)
	}
	if got := settingAt(t, path, lastStartedVersionKey); got != "" {
		t.Fatalf("last_started_version = %q after a failed first install", got)
	}
	mustStart(t, path, "v0.1.0", testSteps(t, 1, 0))
	if got := upgradeBackups(t, path); len(got) != 0 {
		t.Errorf("backups = %v, want none", got)
	}
	assertSettled(t, path, "v0.1.0")
}

func TestUpgradeBacksUpBeforeAnyStepCommits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))

	opts := testOptions
	opts.Version = "v0.2.0"
	store, err := openWithSteps(t.Context(), path, opts, testSteps(t, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	store.Close()

	backups := upgradeBackups(t, path)
	if len(backups) != 1 || !strings.Contains(filepath.Base(backups[0]), "pre-upgrade-v0.1.0-to-v0.2.0-") {
		t.Fatalf("backups = %v", backups)
	}
	if store.UpgradeBackup != backups[0] {
		t.Errorf("UpgradeBackup = %q, want %q", store.UpgradeBackup, backups[0])
	}
	baseVersion := len(testSteps(t, 0, 0))
	if got := userVersion(t, backups[0]); got != baseVersion {
		t.Errorf("backup user_version = %d, want the schema before the upgrade (%d)", got, baseVersion)
	}
	if got := settingAt(t, backups[0], preUpgradePendingKey); got != "" {
		t.Errorf("backup carries the marker %q", got)
	}
	if got := userVersion(t, path); got != baseVersion+1 {
		t.Errorf("user_version = %d, want %d", got, baseVersion+1)
	}
	assertSettled(t, path, "v0.2.0")
}

func TestVersionChangeWithoutStepsTakesBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	steps := testSteps(t, 0, 0)
	mustStart(t, path, "v0.1.0", steps)
	mustStart(t, path, "v0.1.1", steps)
	if got := upgradeBackups(t, path); len(got) != 1 {
		t.Errorf("backups = %v, want one", got)
	}
	assertSettled(t, path, "v0.1.1")
}

func TestPendingStepsOnSameDevBuildAreAnUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "dev", testSteps(t, 0, 0))
	mustStart(t, path, "dev", testSteps(t, 1, 0))
	backups := upgradeBackups(t, path)
	if len(backups) != 1 || !strings.Contains(backups[0], "pre-upgrade-dev-to-dev-") {
		t.Errorf("backups = %v", backups)
	}
	assertSettled(t, path, "dev")
}

// A build stamped with something other than a release tag, such as a commit hash, counts as dev.
func TestUntaggedBuildIsTrackedAsDev(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "8d7eb93f", testSteps(t, 0, 0))
	assertSettled(t, path, "dev")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	if got := upgradeBackups(t, path); len(got) != 1 {
		t.Errorf("backups = %v, want one", got)
	}
}

func TestFailedUpgradeRetriesWithoutSecondBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))

	for attempt := range 2 {
		err := startRelease(t, path, "v0.2.0", testSteps(t, 1, 1))
		if !errors.Is(err, errStep) {
			t.Fatalf("attempt %d = %v, want the injected failure", attempt, err)
		}
		backups := upgradeBackups(t, path)
		if len(backups) != 1 {
			t.Fatalf("attempt %d: backups = %v, want one", attempt, backups)
		}
		if !strings.Contains(err.Error(), backups[0]) {
			t.Errorf("attempt %d: error does not name the backup: %v", attempt, err)
		}
		if got := userVersion(t, path); got != len(testSteps(t, 1, 0)) {
			t.Errorf("attempt %d: user_version = %d, want the last successful step", attempt, got)
		}
		if got := settingAt(t, path, lastStartedVersionKey); got != "v0.1.0" {
			t.Errorf("attempt %d: last_started_version = %q", attempt, got)
		}
		if got := settingAt(t, path, preUpgradePendingKey); got != "v0.1.0->v0.2.0" {
			t.Errorf("attempt %d: marker = %q", attempt, got)
		}
	}

	mustStart(t, path, "v0.2.0", testSteps(t, 2, 0))
	if got := upgradeBackups(t, path); len(got) != 1 {
		t.Errorf("backups = %v, want one", got)
	}
	assertSettled(t, path, "v0.2.0")
}

func TestMarkerForAnotherTargetDoesNotSkipBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	if err := startRelease(t, path, "v0.2.0", testSteps(t, 0, 1)); !errors.Is(err, errStep) {
		t.Fatal(err)
	}
	mustStart(t, path, "v0.3.0", testSteps(t, 1, 0))
	backups := upgradeBackups(t, path)
	if len(backups) != 2 {
		t.Fatalf("backups = %v, want two", backups)
	}
	for _, backup := range backups {
		if got := settingAt(t, backup, preUpgradePendingKey); got != "" {
			t.Errorf("%s carries the marker %q", filepath.Base(backup), got)
		}
	}
}

// Going back to the old release clears the marker, so a later upgrade backs up the newer data.
func TestSuccessfulStartDropsStaleMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	if err := startRelease(t, path, "v0.2.0", testSteps(t, 0, 1)); !errors.Is(err, errStep) {
		t.Fatal(err)
	}
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	assertSettled(t, path, "v0.1.0")
	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	if got := upgradeBackups(t, path); len(got) != 2 {
		t.Errorf("backups = %v, want two", got)
	}
}

func TestRestoredRollbackFileIsBackedUpAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	first := upgradeBackups(t, path)
	restored, err := os.ReadFile(first[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, restored, 0o600); err != nil {
		t.Fatal(err)
	}
	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	if got := upgradeBackups(t, path); len(got) != 2 {
		t.Errorf("backups = %v, want two", got)
	}
}

func TestBackupFailureLeavesDatabaseUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	// A file where the backup directory belongs makes the backup fail.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "backups"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := startRelease(t, path, "v0.2.0", testSteps(t, 1, 0)); err == nil || !strings.Contains(err.Error(), "pre-upgrade backup") {
		t.Fatalf("start = %v, want a backup failure", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Errorf("database changed after a failed backup (%v)", err)
	}
}

func TestNewerSchemaNamesTheBackupToRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	backup := upgradeBackups(t, path)[0]

	err := startRelease(t, path, "v0.1.0", testSteps(t, 0, 0))
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), backup) {
		t.Errorf("start = %v, want ErrNewerSchema naming %s", err, backup)
	}
	err = startRelease(t, path, "v0.0.9", testSteps(t, 0, 0))
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), "no pre-upgrade backup") {
		t.Errorf("start = %v, want ErrNewerSchema saying none exists", err)
	}
}

func TestPrunePreUpgradeBackupsKeepsNewestByTimestamp(t *testing.T) {
	dir := t.TempDir()
	backups := filepath.Join(dir, "backups")
	if err := os.Mkdir(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"pre-upgrade-v0.9.0-to-v0.10.0-20260101T000000.000Z.db",
		"pre-upgrade-v0.10.0-to-v0.11.0-20260201T000000.000Z.db",
		"pre-upgrade-dev-to-dev-20260301T000000.000Z.db",
		"manual-20250101T000000.000Z.db",
		"pre-upgrade-notes.db",
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(backups, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PrunePreUpgradeBackups(t.Context(), dir, 2); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		_, err := os.Stat(filepath.Join(backups, name))
		if deleted := errors.Is(err, os.ErrNotExist); deleted != (i == 0) {
			t.Errorf("%s: deleted = %v (%v)", name, deleted, err)
		}
	}
	if err := PrunePreUpgradeBackups(t.Context(), t.TempDir(), 2); err != nil {
		t.Errorf("pruning without a backup directory: %v", err)
	}
}

// After a crash the log can exist without its shared index. Startup owns the database,
// so the upgrade must back up the logged rows instead of refusing as the backup command does.
func TestUpgradeBacksUpUnindexedWAL(t *testing.T) {
	source := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, source, "v0.1.0", testSteps(t, 0, 0))
	store := openTest(t, source)
	if err := store.InTx(t.Context(), func(tx domain.Tx) error { return tx.SetSetting(t.Context(), "logged", "yes") }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	for _, suffix := range []string{"", "-wal"} {
		content, err := os.ReadFile(source + suffix)
		if err != nil || len(content) == 0 {
			t.Fatalf("reading %s: %d bytes, %v", suffix, len(content), err)
		}
		if err := os.WriteFile(path+suffix, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	backups := upgradeBackups(t, path)
	if len(backups) != 1 || settingAt(t, backups[0], "logged") != "yes" {
		t.Errorf("backups = %v, want one holding the logged row", backups)
	}
}

// A clock that moved backwards must not make the newest upgrade backup the first one pruned.
func TestPreUpgradeBackupTimestampsNeverGoBackwards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	backups := filepath.Join(filepath.Dir(path), "backups")
	if err := os.Mkdir(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	future := "pre-upgrade-v0.0.1-to-v0.1.0-29990101T000000.000Z.db"
	if err := os.WriteFile(filepath.Join(backups, future), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mustStart(t, path, "v0.2.0", testSteps(t, 0, 0))
	if err := PrunePreUpgradeBackups(t.Context(), filepath.Dir(path), 1); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(backups, "pre-upgrade-v0.1.0-to-v0.2.0-29990101T000000.001Z.db")
	if got := upgradeBackups(t, path); len(got) != 1 || got[0] != want {
		t.Errorf("backups = %v, want %s", got, want)
	}
}

// B stops half way and C finishes. The copy taken for C is too new for A, so A must be sent to B's.
func TestNewerSchemaSkipsBackupsThisBinaryCannotOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	if err := startRelease(t, path, "v0.2.0", testSteps(t, 1, 1)); !errors.Is(err, errStep) {
		t.Fatal(err)
	}
	usable := upgradeBackups(t, path)[0]
	mustStart(t, path, "v0.3.0", testSteps(t, 2, 0))

	err := startRelease(t, path, "v0.1.0", testSteps(t, 0, 0))
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), usable) {
		t.Errorf("start = %v, want ErrNewerSchema naming %s", err, usable)
	}
}

func TestManualBackupDropsUpgradeMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	if err := startRelease(t, path, "v0.2.0", testSteps(t, 0, 1)); !errors.Is(err, errStep) {
		t.Fatal(err)
	}
	copyPath, err := Backup(t.Context(), path, BackupOptions{Kind: ManualBackup, KeepManual: 1, BusyTimeoutMS: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if got := settingAt(t, copyPath, preUpgradePendingKey); got != "" {
		t.Errorf("manual copy carries the marker %q", got)
	}
}

// The schema header of a damaged copy can still read, so the suggestion needs a full check.
func TestNewerSchemaSkipsDamagedBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chitragupta.db")
	mustStart(t, path, "v0.1.0", testSteps(t, 0, 0))
	mustStart(t, path, "v0.2.0", testSteps(t, 1, 0))
	backup := upgradeBackups(t, path)[0]
	content, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt the final page (table data) while keeping the schema pages intact.
	if len(content) < 8192 {
		t.Fatalf("expected multi-page backup, got %d bytes", len(content))
	}
	for i := len(content) - 4096; i < len(content); i++ {
		content[i] = 0xff
	}
	if err := os.WriteFile(backup, content, 0o600); err != nil {
		t.Fatal(err)
	}
	baseVersion := len(testSteps(t, 0, 0))
	if state, err := SchemaState(t.Context(), backup); err != nil || state.Version != baseVersion {
		t.Fatalf("the damaged copy must still report its schema: %+v, %v", state, err)
	}

	err = startRelease(t, path, "v0.1.0", testSteps(t, 0, 0))
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), "no pre-upgrade backup") {
		t.Errorf("start = %v, want no suggestion", err)
	}
}
