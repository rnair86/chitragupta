package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBackupLeavesDatabaseWithUnindexedWALUntouched(t *testing.T) {
	const fixturePath = "CHITRAGUPTA_TEST_UNINDEXED_WAL"
	if path := os.Getenv(fixturePath); path != "" {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`PRAGMA locking_mode=EXCLUSIVE; PRAGMA journal_mode=WAL;
			PRAGMA application_id=0x43484750; PRAGMA user_version=999;
			CREATE TABLE system_settings (key, value)`); err != nil {
			t.Fatal(err)
		}
		os.Exit(3) // Simulate a stopped process that did not checkpoint the WAL.
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "db")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBackupLeavesDatabaseWithUnindexedWALUntouched$")
	cmd.Env = append(os.Environ(), fixturePath+"="+path)
	var exit *exec.ExitError
	if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("preparing unindexed WAL: %v: %s", err, out)
	}
	assertBackupFiles(t, dir, []string{"db", "db-wal"})
	before := make(map[string][]byte)
	for _, file := range []string{path, path + "-wal"} {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before[file] = content
	}
	got, err := Backup(t.Context(), path, BackupOptions{Kind: ManualBackup, KeepManual: 5})
	if got != "" || err == nil || !strings.Contains(err.Error(), "unindexed WAL") {
		t.Fatalf("Backup = %q, %v, want refusal", got, err)
	}
	assertBackupFiles(t, dir, []string{"db", "db-wal"})
	for file, content := range before {
		if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, content) {
			t.Errorf("%s changed: %v", filepath.Base(file), err)
		}
	}
}

var backupTime = time.Date(2026, 12, 8, 14, 5, 6, 712345678, time.FixedZone("EST", -5*60*60))

func TestBackupCopiesCommittedWALData(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test#db")
	store := openTest(t, path)
	if _, err := store.writer.ExecContext(ctx, "INSERT INTO system_settings VALUES ('probe', 'fictional')"); err != nil {
		t.Fatal(err)
	}
	tx, err := store.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE system_settings SET value='uncommitted' WHERE key='probe'"); err != nil {
		t.Fatal(err)
	}

	copyPath, err := Backup(ctx, path, BackupOptions{
		Kind: ManualBackup, KeepManual: 5, Now: func() time.Time { return backupTime },
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "manual-20261208T190506.712Z.db"; filepath.Base(copyPath) != want {
		t.Fatalf("filename = %q, want %q", filepath.Base(copyPath), want)
	}
	sourceState, err := SchemaState(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	copyState, err := SchemaState(ctx, copyPath)
	if err != nil || copyState != sourceState {
		t.Fatalf("copy state = %+v, %v, source = %+v", copyState, err, sourceState)
	}
	dsn, err := fileURI(copyPath, url.Values{"mode": {"ro"}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRowContext(ctx, "SELECT value FROM system_settings WHERE key='probe'").Scan(&value); err != nil || value != "fictional" {
		t.Fatalf("copied value = %q, error = %v", value, err)
	}
	assertBackupFiles(t, filepath.Dir(copyPath), []string{".backup.lock", filepath.Base(copyPath)})
}

func TestBackupKeepsNewestManualFiles(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "db")
	openTest(t, path)
	when := func(offset int) func() time.Time {
		return func() time.Time { return backupTime.Add(time.Duration(offset) * time.Second) }
	}
	// The older copy names the higher version, so ordering by name would pick it.
	olderUpgrade, err := Backup(ctx, path, BackupOptions{
		Kind: PreUpgradeBackup, From: "v0.9.0", To: "v0.10.9", Now: when(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	newerUpgrade, err := Backup(ctx, path, BackupOptions{
		Kind: PreUpgradeBackup, From: "v0.9.0", To: "v0.10.1", Now: when(9),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(newerUpgrade)
	const unrelated = "manual-future.db"
	if err := os.WriteFile(filepath.Join(dir, unrelated), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"manual-20261208T190505.000Z.tmp",
		"manual-20261208T190505.000Z.tmp-journal",
		"pre-upgrade-dev-to-v0.11.0-20261208T190505.000Z.tmp",
		"manual-not-a-timestamp.tmp",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, offset := range []int{1, 3, 2, 0} {
		if _, err := Backup(ctx, path, BackupOptions{
			Kind: ManualBackup, KeepManual: 2, Now: when(offset),
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertBackupFiles(t, dir, []string{
		".backup.lock",
		"manual-20261208T190509.713Z.db",
		"manual-20261208T190509.714Z.db",
		unrelated,
		"manual-not-a-timestamp.tmp",
		filepath.Base(newerUpgrade),
		filepath.Base(olderUpgrade),
	})
	steps, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	latest, err := LatestPreUpgradeBackup(ctx, filepath.Dir(path), "v0.9.0", len(steps))
	if err != nil || latest != newerUpgrade || filepath.Base(latest) != "pre-upgrade-v0.9.0-to-v0.10.1-20261208T190515.712Z.db" {
		t.Fatalf("latest upgrade backup = %q, %v, want %q", latest, err, newerUpgrade)
	}
}

func TestBackupSameTimestampReportsBothCopiesBeforeRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	openTest(t, path)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := Backup(t.Context(), path, BackupOptions{
				Kind: ManualBackup, KeepManual: 1, BusyTimeoutMS: 5000, Now: func() time.Time { return backupTime },
				Report: func(path string) error {
					assertBackupFiles(t, filepath.Dir(path), []string{".backup.lock", filepath.Base(path)})
					lock, err := tryLock(filepath.Join(filepath.Dir(path), backupLockFile))
					if lock != nil {
						lock.Close()
					}
					if !errors.Is(err, errLockBusy) {
						t.Errorf("backup lock while reporting = %v, want it held", err)
					}
					return nil
				},
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	assertBackupFiles(t, filepath.Join(filepath.Dir(path), "backups"), []string{
		".backup.lock",
		"manual-20261208T190506.713Z.db",
	})
}

func TestBackupDoesNotPublishAnUnverifiedCopy(t *testing.T) {
	for _, step := range []string{"vacuum", "verifying"} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			path, err := publishBackup(t.Context(), dir, "manual-", backupTime, 1, func(_ context.Context, tempPath string) error {
				if err := os.WriteFile(tempPath, []byte("incomplete backup"), 0o600); err != nil {
					return err
				}
				if step == "vacuum" {
					return errors.New("vacuum failed")
				}
				return nil
			})
			if path != "" || err == nil || !strings.Contains(err.Error(), step) {
				t.Fatalf("publishBackup = %q, %v, want %s failure", path, err, step)
			}
			assertBackupFiles(t, dir, nil)
		})
	}
}

func assertBackupFiles(t *testing.T, dir string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
}
