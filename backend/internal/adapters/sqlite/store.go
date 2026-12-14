package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// Store implements domain.Store with one writer connection and a pool of readers.
type Store struct {
	reader
	writer        *sql.DB
	readers       *sql.DB
	supported     int
	strictVersion bool
	// UpgradeBackup is the pre-upgrade backup this open wrote, empty when it wrote none.
	UpgradeBackup string
}

// Open classifies the file, brings its schema up to date and returns the store.
// A foreign or newer file is refused before any writable connection is opened,
// and an upgrade is backed up before one is.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	steps, err := loadSteps()
	if err != nil {
		return nil, err
	}
	return openWithSteps(ctx, path, opts, steps)
}

// OpenCurrent opens an existing Chitragupta database only when its user_version
// already matches this binary's supported schema version. It never runs migrations
// or modifies a mismatched database.
func OpenCurrent(ctx context.Context, path string, opts Options) (_ *Store, err error) {
	steps, err := loadSteps()
	if err != nil {
		return nil, err
	}
	state, err := SchemaState(ctx, path)
	if err != nil {
		return nil, err
	}
	supported := len(steps)
	switch {
	case state.Fresh:
		return nil, fmt.Errorf("%w: database is not initialized, want version %d", ErrSchemaMismatch, supported)
	case state.Version > supported:
		return nil, fmt.Errorf("%w: %w (file is at version %d, want %d)", ErrSchemaMismatch, ErrNewerSchema, state.Version, supported)
	case state.Version != supported:
		return nil, fmt.Errorf("%w: file is at version %d, want %d", ErrSchemaMismatch, state.Version, supported)
	}

	store := &Store{supported: supported, strictVersion: true}
	opened := false
	defer func() {
		if !opened {
			_ = store.Close()
		}
	}()

	if store.writer, err = openPool(path, opts, 1, url.Values{"_txlock": {"immediate"}, "mode": {"rw"}}); err != nil {
		return nil, err
	}
	if store.readers, err = openPool(path, opts, opts.Readers, url.Values{"mode": {"rw"}}); err != nil {
		return nil, err
	}
	store.reader = reader{store.readers}
	if _, err := store.Ready(ctx); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSchemaMismatch, err)
	}
	opened = true
	return store, nil
}

func openWithSteps(ctx context.Context, path string, opts Options, steps []step) (_ *Store, err error) {
	state, err := SchemaState(ctx, path)
	if err != nil {
		return nil, err
	}
	supported := len(steps)
	if state.Version > supported {
		return nil, newerSchemaError(ctx, path, opts.Version, state.Version, supported)
	}
	pending, err := prepareUpgrade(ctx, path, opts, state, supported)
	if err != nil {
		return nil, err
	}

	store := &Store{supported: supported}
	opened := false
	// Deferred rather than per return, so a panicking step also releases the connections.
	defer func() {
		if !opened {
			_ = store.Close()
		}
	}()

	if store.writer, err = openPool(path, opts, 1, url.Values{"_txlock": {"immediate"}}); err != nil {
		return nil, err
	}
	if pending != nil {
		store.UpgradeBackup = pending.backup
		err := store.InTx(ctx, func(tx domain.Tx) error {
			return tx.SetSetting(ctx, preUpgradePendingKey, pending.marker)
		})
		if err != nil {
			return nil, fmt.Errorf("marking the upgrade as backed up: %w", err)
		}
	}
	for _, s := range steps[state.Version:] {
		if err := applyStep(ctx, store.writer, s); err != nil {
			err = fmt.Errorf("migrating to version %d: %w", s.version, err)
			if pending != nil {
				err = pending.rollbackHint(path, err)
			}
			return nil, err
		}
	}
	// Only a start that ran every step records its release and drops the marker. The write also
	// reveals an unwritable file, which SQLite opens read-only without complaint.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.SetSetting(ctx, lastStartedVersionKey, releaseName(opts.Version)); err != nil {
			return err
		}
		return tx.DeleteSetting(ctx, preUpgradePendingKey)
	})
	if err != nil {
		return nil, fmt.Errorf("recording the started version: %w", err)
	}
	if store.readers, err = openPool(path, opts, opts.Readers, nil); err != nil {
		return nil, err
	}
	store.reader = reader{store.readers}
	opened = true
	return store, nil
}

func (s *Store) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}
	defer tx.Rollback()
	if s.strictVersion {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return fmt.Errorf("reading the schema version: %w", err)
		}
		if version != s.supported {
			return fmt.Errorf("%w: file is at version %d, want %d", ErrSchemaMismatch, version, s.supported)
		}
	}
	if err := fn(writer{reader{tx}}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}

// View runs fn in one deferred transaction on the reader pool, so every read sees the same
// snapshot and writers are not blocked.
func (s *Store) View(ctx context.Context, fn func(domain.Reader) error) error {
	tx, err := s.readers.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning a read transaction: %w", err)
	}
	defer tx.Rollback()
	return fn(reader{tx})
}

// Ready returns the schema version when the database answers and is at the version this binary expects.
func (s *Store) Ready(ctx context.Context) (int, error) {
	var version int
	if err := s.readers.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("reading the schema version: %w", err)
	}
	if version != s.supported {
		return 0, fmt.Errorf("schema is at version %d, want %d", version, s.supported)
	}
	return version, nil
}

func (s *Store) Close() error {
	var errs []error
	for _, db := range []*sql.DB{s.readers, s.writer} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}
