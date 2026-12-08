package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	lastStartedVersionKey = "last_started_version"
	preUpgradePendingKey  = "pre_upgrade_pending"
)

// upgrade describes a start that moves an initialized database to another release or schema.
type upgrade struct {
	from, to string
	marker   string // what pre_upgrade_pending holds once the backup exists
	backup   string // empty when an earlier attempt wrote it
}

// releaseName maps a build that is not a release tag, such as a commit hash, to "dev",
// so that it is safe in backup filenames.
func releaseName(version string) string {
	if backupVersion.MatchString(version) {
		return version
	}
	return "dev"
}

// prepareUpgrade writes the pre-upgrade backup, unless an earlier attempt at the same upgrade did.
// It returns nil when there is no upgrade, and never writes to the database at path.
func prepareUpgrade(ctx context.Context, path string, opts Options, state State, supported int) (*upgrade, error) {
	if state.Fresh {
		return nil, nil
	}
	dsn, err := fileURI(path, url.Values{"mode": {"ro"}, "_pragma": {fmt.Sprintf("busy_timeout(%d)", opts.BusyTimeoutMS)}})
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening the database read-only: %w", err)
	}
	defer db.Close()
	settings := reader{db}

	from, err := settings.Setting(ctx, lastStartedVersionKey)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil // the first install was interrupted
	}
	if err != nil {
		return nil, err
	}
	to := releaseName(opts.Version)
	if from == to && state.Version == supported {
		return nil, nil
	}
	pending := &upgrade{from: from, to: to, marker: from + "->" + to}
	marker, err := settings.Setting(ctx, preUpgradePendingKey)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if marker == pending.marker {
		return pending, nil
	}
	pending.backup, err = writeBackup(ctx, path, BackupOptions{
		Kind: PreUpgradeBackup, From: from, To: to, BusyTimeoutMS: opts.BusyTimeoutMS,
	}, supported)
	if err != nil {
		return nil, fmt.Errorf("writing the pre-upgrade backup: %w", err)
	}
	return pending, nil
}

// rollbackHint adds the backup of an interrupted upgrade to the error that stopped it.
func (u *upgrade) rollbackHint(path string, cause error) error {
	dir := filepath.Join(filepath.Dir(path), "backups")
	names, err := backupNames(dir, "pre-upgrade-"+u.from+"-to-"+u.to+"-", func(version string) bool { return version == "" })
	if err != nil || len(names) == 0 {
		return errors.Join(cause, err)
	}
	return fmt.Errorf("%w (to roll back, restore %s)", cause, filepath.Join(dir, names[0]))
}

func newerSchemaError(ctx context.Context, path, running string, version, supported int) error {
	cause := fmt.Errorf("%w: file is at version %d, this binary supports %d", ErrNewerSchema, version, supported)
	backup, err := LatestPreUpgradeBackup(ctx, filepath.Dir(path), releaseName(running), supported)
	switch {
	case err != nil:
		return errors.Join(cause, err)
	case backup == "":
		return fmt.Errorf("%w; no pre-upgrade backup exists for %s", cause, releaseName(running))
	}
	return fmt.Errorf("%w; restore %s", cause, backup)
}

// PrunePreUpgradeBackups removes all but the newest keep upgrade backups in dataDir.
func PrunePreUpgradeBackups(ctx context.Context, dataDir string, keep int) error {
	dir := filepath.Join(dataDir, "backups")
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	lock, err := lockBackups(ctx, dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	names, err := preUpgradeBackupNames(dir)
	if err != nil {
		return err
	}
	return pruneBackups(dir, names, keep)
}
