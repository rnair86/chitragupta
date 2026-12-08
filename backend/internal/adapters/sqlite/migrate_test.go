package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var testOptions = Options{BusyTimeoutMS: 5000, Readers: 4}

// rawExec builds a database fixture without going through the adapter.
func rawExec(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func openTest(t *testing.T, path string) *Store {
	t.Helper()
	store, err := Open(t.Context(), path, testOptions)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func pragma(t *testing.T, db *sql.DB, name string) (value string) {
	t.Helper()
	if err := db.QueryRow("PRAGMA " + name).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestOpenInitializesAndReopens(t *testing.T) {
	// The directory name checks that the path is escaped in the connection URI.
	dir := filepath.Join(t.TempDir(), "data dir #1 %")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "chitragupta.db")

	for _, run := range []string{"fresh", "restart"} {
		store, err := Open(t.Context(), path, testOptions)
		if err != nil {
			t.Fatalf("%s: %v", run, err)
		}
		version, err := store.Ready(t.Context())
		if err != nil || version != 1 {
			t.Errorf("%s: Ready = %d, %v, want 1", run, version, err)
		}
		if got := pragma(t, store.writer, "application_id"); got != "1128810320" {
			t.Errorf("%s: application_id = %s", run, got)
		}
		var strict int
		if err := store.writer.QueryRow(`SELECT strict FROM pragma_table_list('system_settings')`).Scan(&strict); err != nil || strict != 1 {
			t.Errorf("%s: system_settings strict = %d, %v", run, strict, err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("database was not created at the given path: %v", err)
	}
}

func TestConnectionSettings(t *testing.T) {
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), "db"), Options{BusyTimeoutMS: 1234, Readers: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	want := map[string]string{"busy_timeout": "1234", "journal_mode": "wal", "foreign_keys": "1", "cache_size": "-2000"}
	for pool, db := range map[string]*sql.DB{"writer": store.writer, "reader": store.readers} {
		for name, value := range want {
			if got := pragma(t, db, name); got != value {
				t.Errorf("%s %s = %s, want %s", pool, name, got, value)
			}
		}
	}
	if got := store.writer.Stats().MaxOpenConnections; got != 1 {
		t.Errorf("writer connections = %d, want 1", got)
	}
	if got := store.readers.Stats().MaxOpenConnections; got != 3 {
		t.Errorf("reader connections = %d, want 3", got)
	}
}

func TestSchemaState(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	state, err := SchemaState(t.Context(), missing)
	if err != nil || !state.Fresh {
		t.Errorf("missing file = %+v, %v, want fresh", state, err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Error("classifying a missing file created it")
	}

	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if state, err := SchemaState(t.Context(), empty); err != nil || !state.Fresh {
		t.Errorf("empty file = %+v, %v, want fresh", state, err)
	}

	current := filepath.Join(dir, "current")
	openTest(t, current)
	if state, err := SchemaState(t.Context(), current); err != nil || state.Fresh || state.Version != 1 {
		t.Errorf("migrated file = %+v, %v, want version 1", state, err)
	}
}

func TestOpenRefusesWithoutWriting(t *testing.T) {
	cases := map[string]struct {
		statements []string
		want       error
	}{
		"tables but no application_id": {[]string{"CREATE TABLE other (x)"}, ErrForeignDatabase},
		"other application_id":         {[]string{"PRAGMA application_id = 7"}, ErrForeignDatabase},
		"user_version only":            {[]string{"PRAGMA user_version = 3"}, ErrForeignDatabase},
		"newer schema": {[]string{
			"PRAGMA application_id = 0x43484750", "CREATE TABLE system_settings (key, value)", "PRAGMA user_version = 999",
		}, ErrNewerSchema},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			rawExec(t, path, tc.statements...)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Open(t.Context(), path, testOptions); !errors.Is(err, tc.want) {
				t.Errorf("Open = %v, want %v", err, tc.want)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("the refused file changed (%v)", err)
			}
		})
	}
}

func TestOpenRefusesNonDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	content := bytes.Repeat([]byte("not a database "), 100)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), path, testOptions); err == nil {
		t.Fatal("Open accepted a file that is not SQLite")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(content, after) {
		t.Errorf("the refused file changed (%v)", err)
	}
}

func TestFailingStepKeepsLastVersion(t *testing.T) {
	boom := errors.New("boom")
	base, err := loadSteps()
	if err != nil {
		t.Fatal(err)
	}
	create := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "CREATE TABLE half_done (x)")
		return err
	}
	cases := map[string]func(context.Context, *sql.Tx) error{
		"error": func(ctx context.Context, tx *sql.Tx) error {
			return errors.Join(create(ctx, tx), boom)
		},
		"panic": func(ctx context.Context, tx *sql.Tx) error {
			_ = create(ctx, tx)
			panic(boom)
		},
	}
	for name, failing := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			steps := append(base[:len(base):len(base)], step{version: 2, run: failing})
			func() {
				defer func() { _ = recover() }()
				if _, err := openWithSteps(t.Context(), path, testOptions, steps); !errors.Is(err, boom) {
					t.Errorf("Open = %v, want the step error", err)
				}
			}()

			state, err := SchemaState(t.Context(), path)
			if err != nil || state.Version != 1 {
				t.Errorf("state = %+v, %v, want version 1", state, err)
			}
			store := openTest(t, path)
			var tables int
			if err := store.writer.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name = 'half_done'`).Scan(&tables); err != nil || tables != 0 {
				t.Errorf("failed step left its table behind (%d, %v)", tables, err)
			}
		})
	}
}

func TestStepNumbering(t *testing.T) {
	noop := func(context.Context, *sql.Tx) error { return nil }
	cases := map[string][]step{
		"gap":       {{version: 1, run: noop}, {version: 3, run: noop}},
		"duplicate": {{version: 1, run: noop}, {version: 1, run: noop}},
		"from zero": {{version: 0, run: noop}},
	}
	for name, steps := range cases {
		if _, err := orderSteps(steps); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	steps, err := orderSteps([]step{{version: 2, run: noop}, {version: 1, run: noop}})
	if err != nil || steps[0].version != 1 {
		t.Errorf("orderSteps = %v, %v, want ascending order", steps, err)
	}
}
