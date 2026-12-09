package sqlite

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const validSchema = "PRAGMA application_id = 0x43484750; PRAGMA user_version = 1; " +
	"CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT); INSERT INTO system_settings VALUES ('sample', '%s')"

func writeDB(t *testing.T, path, statements string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), statements)
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
}

func readSample(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRowContext(t.Context(), "SELECT value FROM system_settings WHERE key='sample'").Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func newBackup(t *testing.T, name, value string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	writeDB(t, path, strings.Replace(validSchema, "%s", value, 1))
	return path
}

func restoreWith(t *testing.T, dir, source string, rename func(a, b string) error) (string, error) {
	t.Helper()
	lock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if rename == nil {
		rename = os.Rename
	}
	return restore(t.Context(), lock, dir, source, 1, RestoreOptions{
		Now: func() time.Time { return time.Date(2026, 12, 9, 1, 2, 3, 0, time.UTC) },
	}, rename)
}

func TestRestoreReplacesLiveFilesAndKeepsThem(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, databaseName)
	writeDB(t, live, strings.Replace(validSchema, "%s", "old", 1))
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(live+suffix, []byte("sidecar"+suffix), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldBytes, err := os.ReadFile(live)
	if err != nil {
		t.Fatal(err)
	}
	source := newBackup(t, "backup.db", "restored")
	sourceBytes, _ := os.ReadFile(source)

	replaced, err := restoreWith(t, dir, source, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "replaced-20261209T010203.000Z"); replaced != want {
		t.Fatalf("replaced = %q, want %q", replaced, want)
	}
	if got := readSample(t, live); got != "restored" {
		t.Errorf("restored value = %q", got)
	}
	if after, _ := os.ReadFile(source); !bytes.Equal(after, sourceBytes) {
		t.Error("backup source changed")
	}
	if kept, _ := os.ReadFile(filepath.Join(replaced, databaseName)); !bytes.Equal(kept, oldBytes) {
		t.Error("replaced database is not the original")
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if kept, err := os.ReadFile(filepath.Join(replaced, databaseName+suffix)); err != nil || string(kept) != "sidecar"+suffix {
			t.Errorf("replaced %s = %q, %v", suffix, kept, err)
		}
		if _, err := os.Lstat(live + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("live %s still present: %v", suffix, err)
		}
	}
	state, err := SchemaState(t.Context(), live)
	if err != nil || state.Version != 1 {
		t.Errorf("state = %+v, %v", state, err)
	}
	assertNoStaging(t, dir)
}

func TestRestoreIntoEmptyDataDirectory(t *testing.T) {
	dir := t.TempDir()
	replaced, err := restoreWith(t, dir, newBackup(t, "backup.db", "fresh"), nil)
	if err != nil || replaced != "" {
		t.Fatalf("Restore = %q, %v", replaced, err)
	}
	if got := readSample(t, filepath.Join(dir, databaseName)); got != "fresh" {
		t.Errorf("value = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "replaced-20261209T010203.000Z")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("recovery directory created without anything to move: %v", err)
	}
	assertNoStaging(t, dir)
}

func TestRestoreRefusesUnsupportedBackups(t *testing.T) {
	garbage := filepath.Join(t.TempDir(), "garbage.db")
	if err := os.WriteFile(garbage, bytes.Repeat([]byte("not a database "), 400), 0o600); err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(t.TempDir(), "damaged.db")
	writeDB(t, damaged, strings.Replace(validSchema, "%s", "x", 1)+
		"; CREATE TABLE big (v); WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 3000) INSERT INTO big SELECT hex(randomblob(40)) FROM n")
	data, err := os.ReadFile(damaged)
	if err != nil || len(data) < 3*4096 {
		t.Fatalf("fixture: %d bytes, %v", len(data), err)
	}
	for i := 4096; i < len(data); i += 7 {
		data[i] ^= 0xFF
	}
	if err := os.WriteFile(damaged, data, 0o600); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(t.TempDir(), "foreign.db")
	writeDB(t, foreign, "CREATE TABLE unrelated (value)")
	newer := filepath.Join(t.TempDir(), "newer.db")
	writeDB(t, newer, "PRAGMA application_id = 0x43484750; PRAGMA user_version = 2; CREATE TABLE system_settings (key, value)")
	empty := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for name, source := range map[string]string{"garbage": garbage, "damaged": damaged, "foreign": foreign, "newer": newer, "empty": empty,
		"missing": filepath.Join(t.TempDir(), "missing.db")} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			live := filepath.Join(dir, databaseName)
			writeDB(t, live, strings.Replace(validSchema, "%s", "old", 1))
			if err := os.WriteFile(live+"-wal", []byte("wal"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(live)
			if replaced, err := restoreWith(t, dir, source, nil); err == nil || replaced != "" {
				t.Fatalf("Restore = %q, %v, want an error", replaced, err)
			}
			if after, _ := os.ReadFile(live); !bytes.Equal(before, after) {
				t.Error("live database changed")
			}
			if wal, err := os.ReadFile(live + "-wal"); err != nil || string(wal) != "wal" {
				t.Errorf("live WAL = %q, %v", wal, err)
			}
			assertNoStaging(t, dir)
		})
	}
}

func TestRestoreErrorsForTooNewBackup(t *testing.T) {
	source := filepath.Join(t.TempDir(), "newer.db")
	writeDB(t, source, "PRAGMA application_id = 0x43484750; PRAGMA user_version = 2; CREATE TABLE system_settings (key, value)")
	if _, err := restoreWith(t, t.TempDir(), source, nil); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("err = %v, want ErrNewerSchema", err)
	}
}

func TestRestoreRefusesTheLiveDatabaseAsSource(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, databaseName)
	writeDB(t, live, strings.Replace(validSchema, "%s", "old", 1))
	if _, err := restoreWith(t, dir, live, nil); err == nil || !strings.Contains(err.Error(), "live database") {
		t.Errorf("err = %v", err)
	}
	if got := readSample(t, live); got != "old" {
		t.Errorf("live value = %q", got)
	}
}

func TestRestoreNeedsTheHeldLockOfTheDataDirectory(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	source := newBackup(t, "b.db", "x")
	released, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	released.Close()
	wrongDir, err := Lock(other)
	if err != nil {
		t.Fatal(err)
	}
	defer wrongDir.Close()
	for name, held := range map[string]*DataLock{"nil": nil, "released": released, "other directory": wrongDir} {
		if _, err := Restore(t.Context(), held, dir, source, RestoreOptions{}); err == nil {
			t.Errorf("%s: Restore succeeded", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, databaseName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("database installed without the lock: %v", err)
	}
}

func TestRestoreRefusesABackupWithAWALBesideIt(t *testing.T) {
	source := newBackup(t, "b.db", "x")
	if err := os.WriteFile(source+"-wal", []byte("committed data"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := restoreWith(t, dir, source, nil); err == nil || !strings.Contains(err.Error(), "-wal") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, databaseName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("database installed: %v", err)
	}
}

func TestRestoreKeepsOriginalRecoverableWhenInstallFails(t *testing.T) {
	for _, failAt := range []string{"move-wal", "install"} {
		t.Run(failAt, func(t *testing.T) {
			dir := t.TempDir()
			live := filepath.Join(dir, databaseName)
			writeDB(t, live, strings.Replace(validSchema, "%s", "old", 1))
			if err := os.WriteFile(live+"-wal", []byte("wal"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(live)
			rename := func(from, to string) error {
				if (failAt == "move-wal" && strings.HasSuffix(from, "-wal") && strings.Contains(to, "replaced-")) ||
					(failAt == "install" && filepath.Base(to) == databaseName && strings.Contains(from, ".restore-")) {
					return errors.New("injected failure")
				}
				return os.Rename(from, to)
			}
			if _, err := restoreWith(t, dir, newBackup(t, "backup.db", "new"), rename); err == nil || !strings.Contains(err.Error(), "injected failure") {
				t.Fatalf("err = %v", err)
			}
			if after, _ := os.ReadFile(live); !bytes.Equal(before, after) {
				t.Error("original database was not put back")
			}
			if wal, err := os.ReadFile(live + "-wal"); err != nil || string(wal) != "wal" {
				t.Errorf("original WAL = %q, %v", wal, err)
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), "replaced-") || strings.HasPrefix(e.Name(), ".restore-") {
					t.Errorf("leftover %s", e.Name())
				}
			}
		})
	}
}

func TestRestoreNeverReturnsTheDatabaseWithoutItsWALWhenRollbackFails(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, databaseName)
	writeDB(t, live, strings.Replace(validSchema, "%s", "old", 1))
	if err := os.WriteFile(live+"-wal", []byte("wal"), 0o600); err != nil {
		t.Fatal(err)
	}
	rename := func(from, to string) error {
		// Fail the move of the database back, after its sidecars were returned.
		if strings.Contains(from, ".restore-") || filepath.Base(from) == databaseName && strings.Contains(from, "replaced-") {
			return errors.New("injected failure")
		}
		return os.Rename(from, to)
	}
	_, err := restoreWith(t, dir, newBackup(t, "backup.db", "new"), rename)
	replaced := filepath.Join(dir, "replaced-20261209T010203.000Z")
	if err == nil || !strings.Contains(err.Error(), replaced) {
		t.Fatalf("err = %v, want the recovery directory named", err)
	}
	if _, statErr := os.Stat(live + "-wal"); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("a WAL was left beside the missing database: %v", statErr)
	}
	for _, name := range []string{databaseName, databaseName + "-wal"} {
		if _, statErr := os.Stat(filepath.Join(replaced, name)); statErr != nil {
			t.Errorf("%s not kept in the recovery directory: %v", name, statErr)
		}
	}
	if _, statErr := os.Stat(live); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("database was put back without its WAL: %v", statErr)
	}
}

func assertNoStaging(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".restore-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}
