package sqlite

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

const applicationID = 0x43484750

var (
	ErrForeignDatabase = errors.New("not a Chitragupta database")
	ErrNewerSchema     = errors.New("database schema is newer than this binary")
	ErrSchemaMismatch  = errors.New("database schema version does not match this binary")
	ErrOrphanedLog     = errors.New("a write-ahead log exists without its database")
	ErrSymlink         = errors.New("the database file must not be a symlink")
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type step struct {
	version int
	run     func(context.Context, *sql.Tx) error
}

// State describes a database file before anything is allowed to write to it.
type State struct {
	Fresh   bool
	Version int
}

// SchemaState reads the identity of the file at path over a read-only connection.
// A missing or empty file is fresh. A file belonging to something else returns ErrForeignDatabase.
func SchemaState(ctx context.Context, path string) (State, error) {
	return schemaState(ctx, path, url.Values{"mode": {"ro"}})
}

func schemaState(ctx context.Context, path string, query url.Values) (State, error) {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return State{}, ErrSymlink
	}
	size, err := fileSize(path)
	if err != nil {
		return State{}, err
	}
	if size == 0 {
		// SQLite would discard a log left beside it, so refuse and leave that to the operator.
		logSize, err := fileSize(path + "-wal")
		if err != nil {
			return State{}, err
		}
		if logSize > 0 {
			return State{}, ErrOrphanedLog
		}
		return State{Fresh: true}, nil
	}
	dsn, err := fileURI(path, query)
	if err != nil {
		return State{}, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return State{}, fmt.Errorf("opening the database read-only: %w", err)
	}
	defer db.Close()

	return readSchemaState(ctx, db)
}

func readSchemaState(ctx context.Context, db *sql.DB) (State, error) {
	var id, version, objects int
	err := db.QueryRowContext(ctx, `SELECT
		(SELECT application_id FROM pragma_application_id),
		(SELECT user_version FROM pragma_user_version),
		(SELECT count(*) FROM sqlite_schema)`).Scan(&id, &version, &objects)
	if err != nil {
		return State{}, fmt.Errorf("reading the schema identity: %w", err)
	}
	switch {
	case id == 0 && version == 0 && objects == 0:
		return State{Fresh: true}, nil
	// Step 1 sets both pragmas in one transaction, so our ID never goes with a version below 1.
	case id != applicationID || version < 1:
		return State{}, ErrForeignDatabase
	}
	return State{Version: version}, nil
}

// fileSize treats a missing file as empty.
func fileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("checking %s: %w", path, err)
	}
	return info.Size(), nil
}

func loadSteps() ([]step, error) {
	steps := slices.Clone(goSteps)
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("listing migrations: %w", err)
	}
	for _, name := range names {
		number, _, _ := strings.Cut(strings.TrimPrefix(name, "migrations/"), "_")
		version, err := strconv.Atoi(number)
		if err != nil {
			return nil, fmt.Errorf("numbering migration %s: %w", name, err)
		}
		script, err := migrationFiles.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("reading migration %s: %w", name, err)
		}
		steps = append(steps, step{version: version, run: func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, string(script))
			return err
		}})
	}
	return orderSteps(steps)
}

// orderSteps sorts the steps and requires the numbers 1..n, each exactly once.
func orderSteps(steps []step) ([]step, error) {
	slices.SortFunc(steps, func(a, b step) int { return cmp.Compare(a.version, b.version) })
	for i, s := range steps {
		if s.version != i+1 {
			return nil, fmt.Errorf("migration steps must be numbered 1..%d once each, found %d at position %d", len(steps), s.version, i+1)
		}
	}
	return steps, nil
}

// applyStep runs one step and records its number in the same transaction.
func applyStep(ctx context.Context, db *sql.DB, s step) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning: %w", err)
	}
	defer tx.Rollback()
	if err := s.run(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(s.version)); err != nil {
		return fmt.Errorf("recording the version: %w", err)
	}
	return tx.Commit()
}
