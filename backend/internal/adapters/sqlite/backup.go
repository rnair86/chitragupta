package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

type BackupKind string

const (
	ManualBackup     BackupKind = "manual"
	PreUpgradeBackup BackupKind = "pre-upgrade"

	backupTimestamp = "20060102T150405.000Z"
	backupLockFile  = ".backup.lock"
	backupRelease   = `(dev|v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?)`
)

var backupVersion = regexp.MustCompile("^" + backupRelease + "$")
var backupVersionPair = regexp.MustCompile("^" + backupRelease + "-to-" + backupRelease + "$")
var backupTempName = regexp.MustCompile(`^(manual|pre-upgrade-` + backupRelease + `-to-` + backupRelease +
	`)-[0-9]{8}T[0-9]{6}\.[0-9]{3}Z\.tmp(-journal|-wal|-shm)?$`)

type BackupOptions struct {
	Kind          BackupKind
	From, To      string
	KeepManual    int
	BusyTimeoutMS int
	Now           func() time.Time
	// Report runs under the backup lock after publication and retention.
	Report func(path string) error
}

// Backup publishes a verified snapshot of an existing, supported database.
// A nonempty result with an error means the copy was published but finalization failed.
func Backup(ctx context.Context, path string, opts BackupOptions) (string, error) {
	steps, err := loadSteps()
	if err != nil {
		return "", err
	}
	return writeBackup(ctx, path, opts, len(steps))
}

func writeBackup(ctx context.Context, path string, opts BackupOptions, supported int) (string, error) {
	prefix, err := opts.prefix()
	if err != nil {
		return "", err
	}
	query := url.Values{
		"mode": {"ro"}, "_pragma": {fmt.Sprintf("busy_timeout(%d)", opts.BusyTimeoutMS), "synchronous(FULL)"},
	}
	probe := query
	walSize, err := fileSize(path + "-wal")
	if err != nil {
		return "", err
	}
	if walSize == 0 {
		// SQLite may create sidecars even for a read-only probe of a closed WAL database.
		// Only the probe can skip WAL locking. The copy always uses the normal WAL reader.
		probe = url.Values{"mode": {"ro"}, "immutable": {"1"}}
	} else if _, err := os.Lstat(path + "-shm"); errors.Is(err, os.ErrNotExist) {
		// Opening this WAL would create a shared index before we could check the schema.
		return "", errors.New("the database has an unindexed WAL; start it with a compatible Chitragupta server before running backup")
	} else if err != nil {
		return "", fmt.Errorf("checking the backup source WAL index: %w", err)
	}
	state, err := schemaState(ctx, path, probe)
	if err != nil {
		return "", err
	}
	if state.Fresh {
		return "", errors.New("no initialized Chitragupta database to back up")
	}
	if state.Version > supported {
		return "", fmt.Errorf("%w: file is at version %d, this binary supports %d", ErrNewerSchema, state.Version, supported)
	}
	dsn, err := fileURI(path, query)
	if err != nil {
		return "", err
	}
	source, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", fmt.Errorf("opening the backup source: %w", err)
	}
	defer source.Close()

	now := opts.Now
	if now == nil {
		now = time.Now
	}
	dir := filepath.Join(filepath.Dir(path), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating the backup directory: %w", err)
	}
	lock, err := lockBackups(ctx, dir)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := cleanBackupTemps(dir); err != nil {
		return "", err
	}
	stamp := now().UTC()
	var previous []string
	if opts.Kind == ManualBackup {
		previous, err = backupNames(dir, prefix, func(version string) bool { return version == "" })
	} else {
		previous, err = preUpgradeBackupNames(dir)
	}
	if err != nil {
		return "", err
	}
	// Retention goes by filename timestamp, so a clock that moved back must not age the new copy.
	if len(previous) != 0 {
		date := strings.TrimSuffix(previous[0], ".db")
		latest, err := time.Parse(backupTimestamp, date[len(date)-len(backupTimestamp):])
		if err != nil {
			return "", fmt.Errorf("reading the latest backup timestamp: %w", err)
		}
		if !stamp.Truncate(time.Millisecond).After(latest) {
			stamp = latest.Add(time.Millisecond)
		}
	}
	copyPath, err := publishBackup(ctx, dir, prefix, stamp, state.Version, func(ctx context.Context, tempPath string) error {
		dest, err := fileURI(tempPath, nil)
		if err != nil {
			return err
		}
		if _, err := source.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
			return err
		}
		return dropUpgradeMarker(ctx, tempPath)
	})
	if err == nil && opts.Kind == ManualBackup {
		err = pruneBackups(dir, previous, opts.KeepManual-1)
	}
	if copyPath != "" && opts.Report != nil {
		err = errors.Join(err, opts.Report(copyPath))
	}
	return copyPath, err
}

// A restored copy must not claim that an upgrade backup was already taken for it.
func dropUpgradeMarker(ctx context.Context, path string) error {
	dsn, err := fileURI(path, url.Values{"_pragma": {"synchronous(FULL)"}})
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("opening the copied database: %w", err)
	}
	_, err = db.ExecContext(ctx, "DELETE FROM system_settings WHERE key = ?", preUpgradePendingKey)
	if err := errors.Join(err, db.Close()); err != nil {
		return fmt.Errorf("clearing the upgrade marker in the copy: %w", err)
	}
	return nil
}

func lockBackups(ctx context.Context, dir string) (io.Closer, error) {
	path := filepath.Join(dir, backupLockFile)
	retry := time.NewTicker(25 * time.Millisecond)
	defer retry.Stop()
	for ctx.Err() == nil {
		lock, err := tryLock(path)
		if !errors.Is(err, errLockBusy) {
			if err != nil {
				return nil, fmt.Errorf("locking the backup directory: %w", err)
			}
			return lock, nil
		}
		select {
		case <-ctx.Done():
		case <-retry.C:
		}
	}
	return nil, ctx.Err()
}

func cleanBackupTemps(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("listing temporary backups: %w", err)
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && backupTempName.MatchString(entry.Name()) {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("removing abandoned backup %s: %w", entry.Name(), err)
			}
		}
	}
	return nil
}

func (opts BackupOptions) prefix() (string, error) {
	switch opts.Kind {
	case ManualBackup:
		if opts.KeepManual < 1 {
			return "", errors.New("manual backup retention must be at least 1")
		}
		return "manual-", nil
	case PreUpgradeBackup:
		if !backupVersion.MatchString(opts.From) || !backupVersion.MatchString(opts.To) {
			return "", errors.New("pre-upgrade backup requires release tags or dev for both versions")
		}
		return "pre-upgrade-" + opts.From + "-to-" + opts.To + "-", nil
	default:
		return "", fmt.Errorf("unknown backup kind %q", opts.Kind)
	}
}

func publishBackup(ctx context.Context, dir, prefix string, timestamp time.Time, version int,
	copyDatabase func(context.Context, string) error) (_ string, err error) {
	final, temp, err := reserveBackup(ctx, dir, prefix, timestamp.UTC())
	if err != nil {
		return "", err
	}
	published := false
	defer func() {
		if err == nil || published {
			return
		}
		if removeErr := os.Remove(temp); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing the temporary backup: %w", removeErr))
		}
	}()
	if err := copyDatabase(ctx, temp); err != nil {
		return "", fmt.Errorf("running VACUUM INTO: %w", err)
	}
	if err := verifyBackup(ctx, temp, version); err != nil {
		return "", fmt.Errorf("verifying the backup: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(temp, final); err != nil {
		return "", fmt.Errorf("publishing the backup: %w", err)
	}
	published = true
	// Go's Windows file handles cannot sync a directory.
	if runtime.GOOS != "windows" {
		directory, err := os.Open(dir)
		if err != nil {
			return final, fmt.Errorf("opening the backup directory for sync: %w", err)
		}
		if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
			return final, fmt.Errorf("syncing the backup directory: %w", err)
		}
	}
	return final, nil
}

// The exclusive temporary file reserves a timestamp across concurrent invocations.
// Both an in-progress backup and a published backup cause a second call to advance by a millisecond.
func reserveBackup(ctx context.Context, dir, prefix string, timestamp time.Time) (final, temp string, err error) {
	for ; ctx.Err() == nil; timestamp = timestamp.Add(time.Millisecond) {
		final = filepath.Join(dir, prefix+timestamp.Format(backupTimestamp)+".db")
		temp = strings.TrimSuffix(final, ".db") + ".tmp"
		file, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", fmt.Errorf("reserving the temporary backup: %w", err)
		}
		closeErr := file.Close()
		_, statErr := os.Lstat(final)
		if closeErr == nil && errors.Is(statErr, os.ErrNotExist) {
			return final, temp, nil
		}
		if err := errors.Join(closeErr, statErr, os.Remove(temp)); err != nil {
			return "", "", fmt.Errorf("checking the backup reservation: %w", err)
		}
	}
	return "", "", ctx.Err()
}

func verifyBackup(ctx context.Context, path string, version int) error {
	return verifyBackupWith(ctx, path, version, url.Values{"mode": {"ro"}})
}

func verifyBackupWith(ctx context.Context, path string, version int, query url.Values) error {
	dsn, err := fileURI(path, query)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("opening the copied database: %w", err)
	}
	defer db.Close()
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		return fmt.Errorf("checking database integrity: %w", err)
	}
	if integrity != "ok" {
		return errors.New("database integrity check failed")
	}
	state, err := readSchemaState(ctx, db)
	if err != nil {
		return err
	}
	if state.Version != version {
		return fmt.Errorf("copied schema version %d, expected %d", state.Version, version)
	}
	return nil
}

// LatestPreUpgradeBackup returns the newest upgrade backup made from the given release whose
// schema is at most supported. An interrupted upgrade can leave later copies that the release
// cannot open. An empty path means there is no match.
func LatestPreUpgradeBackup(ctx context.Context, dataDir, from string, supported int) (string, error) {
	if !backupVersion.MatchString(from) {
		return "", errors.New("pre-upgrade backup lookup requires a release tag or dev")
	}
	dir := filepath.Join(dataDir, "backups")
	prefix := "pre-upgrade-" + from + "-to-"
	names, err := backupNames(dir, prefix, backupVersion.MatchString)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		state, err := schemaState(ctx, path, url.Values{"mode": {"ro"}, "immutable": {"1"}})
		// A damaged copy is no use for a rollback either, so the search goes on.
		usable := err == nil && !state.Fresh && state.Version <= supported && verifyBackup(ctx, path, state.Version) == nil
		// A canceled check must not read as a damaged copy.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if usable {
			return path, nil
		}
	}
	return "", nil
}

func preUpgradeBackupNames(dir string) ([]string, error) {
	return backupNames(dir, "pre-upgrade-", backupVersionPair.MatchString)
}

// pruneBackups removes the names after the first keep. The names are ordered newest first.
func pruneBackups(dir string, names []string, keep int) error {
	for _, name := range names[min(keep, len(names)):] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("pruning backup %s: %w", name, err)
		}
	}
	return nil
}

// backupNames lists regular backup files newest first, independent of any version in the filename.
func backupNames(dir, prefix string, validVersion func(string) bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing backups: %w", err)
	}
	type backupFile struct {
		name      string
		timestamp time.Time
	}
	var backups []backupFile
	for _, entry := range entries {
		name := entry.Name()
		match, hasPrefix := strings.CutPrefix(name, prefix)
		match, hasSuffix := strings.CutSuffix(match, ".db")
		if !entry.Type().IsRegular() || !hasPrefix || !hasSuffix || len(match) < len(backupTimestamp) {
			continue
		}
		version, date := match[:len(match)-len(backupTimestamp)], match[len(match)-len(backupTimestamp):]
		if version != "" {
			var hasSeparator bool
			version, hasSeparator = strings.CutSuffix(version, "-")
			if !hasSeparator || version == "" {
				continue
			}
		}
		timestamp, err := time.Parse(backupTimestamp, date)
		if err == nil && validVersion(version) {
			backups = append(backups, backupFile{name, timestamp})
		}
	}
	slices.SortStableFunc(backups, func(a, b backupFile) int { return b.timestamp.Compare(a.timestamp) })
	names := make([]string, 0, len(backups))
	for _, backup := range backups {
		names = append(names, backup.name)
	}
	return names, nil
}
