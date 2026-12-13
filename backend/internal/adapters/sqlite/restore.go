package sqlite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	databaseName   = "chitragupta.db"
	restoreTempFmt = ".restore-%s.tmp"
)

// RestoreOptions configures Restore.
type RestoreOptions struct {
	Now func() time.Time
}

// Restore installs a validated backup as the live database in dataDir.
// The caller must hold the data-directory lock (see Lock) and pass it as held, so a restore
// can never run beside a server. The current database and its sidecars are moved to a
// replaced-<timestamp> directory, whose path is returned (empty when there was nothing to move).
// Migrations are left to the next start.
func Restore(ctx context.Context, held *DataLock, dataDir, source string, opts RestoreOptions) (string, error) {
	steps, err := loadSteps()
	if err != nil {
		return "", err
	}
	return restore(ctx, held, dataDir, source, len(steps), opts, os.Rename)
}

func restore(ctx context.Context, held *DataLock, dataDir, source string, supported int, opts RestoreOptions,
	rename func(oldPath, newPath string) error) (_ string, err error) {
	if !held.use(dataDir) {
		return "", errors.New("restore requires the held lock of the data directory")
	}
	defer held.mu.Unlock()
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	live := filepath.Join(dataDir, databaseName)
	if err := checkRestoreSource(source, live); err != nil {
		return "", err
	}
	if err := checkRestoreCandidate(ctx, source, supported); err != nil {
		return "", err
	}

	stamp := now().UTC()
	staged := filepath.Join(dataDir, fmt.Sprintf(restoreTempFmt, stamp.Format(backupTimestamp)))
	if err := copyExclusive(source, staged); err != nil {
		return "", err
	}
	installed := false
	defer func() {
		if installed {
			return
		}
		if removeErr := os.Remove(staged); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing the staged copy: %w", removeErr))
		}
	}()
	// The staged file is what gets installed, so it is the one that must be sound.
	if err := checkRestoreCandidate(ctx, staged, supported); err != nil {
		return "", fmt.Errorf("checking the staged copy: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	var existing []string
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Lstat(live + suffix); err == nil {
			existing = append(existing, live+suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("checking %s: %w", filepath.Base(live+suffix), err)
		}
	}
	var replaced string
	if len(existing) > 0 {
		if replaced, err = makeReplacedDir(dataDir, stamp); err != nil {
			return "", err
		}
	}
	var moved [][2]string // original, new location
	rollback := func(cause error) error {
		// Sidecars go back first and the database last, and the first failure stops the
		// rollback, so a database is never put back without its WAL.
		for i := len(moved) - 1; i >= 0; i-- {
			if err := rename(moved[i][1], moved[i][0]); err != nil {
				// Sidecars already returned would sit beside a missing database, so send them back.
				var stuck []string
				for _, m := range moved[i+1:] {
					if undoErr := rename(m[0], m[1]); undoErr != nil {
						stuck = append(stuck, filepath.Base(m[0]))
					}
				}
				msg := fmt.Errorf("%w; moving the originals back failed (%w); the original files are in %s, move them back together",
					cause, err, replaced)
				if len(stuck) > 0 {
					msg = fmt.Errorf("%w; %s could not be returned there and remain in %s", msg, strings.Join(stuck, ", "), dataDir)
				}
				return msg
			}
		}
		if replaced != "" {
			if err := os.Remove(replaced); err != nil {
				return errors.Join(cause, fmt.Errorf("removing the empty recovery directory: %w", err))
			}
		}
		return cause
	}
	for _, path := range existing {
		target := filepath.Join(replaced, filepath.Base(path))
		if err := rename(path, target); err != nil {
			return "", rollback(fmt.Errorf("moving %s aside: %w", filepath.Base(path), err))
		}
		moved = append(moved, [2]string{path, target})
	}
	if err := rename(staged, live); err != nil {
		return "", rollback(fmt.Errorf("installing the backup: %w", err))
	}
	installed = true
	if err := syncDir(dataDir); err != nil {
		return replaced, err
	}
	return replaced, nil
}

// checkRestoreSource refuses anything that is not a plain file other than the live database.
func checkRestoreSource(source, live string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("reading the backup: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	if !info.Mode().IsRegular() {
		return errors.New("the backup must be a regular file")
	}
	if liveInfo, err := os.Stat(live); err == nil && os.SameFile(info, liveInfo) {
		return errors.New("the backup is the live database")
	}
	// A backup is one standalone file; a log beside it holds data the copy would lose.
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(source + suffix); err == nil {
			return fmt.Errorf("the backup has a %s file beside it; restore a standalone backup", suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("checking the backup sidecars: %w", err)
		}
	}
	return nil
}

// checkRestoreCandidate opens path read-only and requires a supported, sound Chitragupta database.
// The connection is closed before it returns. immutable stops SQLite from creating sidecars
// beside the user's backup file or reading from one.
func checkRestoreCandidate(ctx context.Context, path string, supported int) error {
	query := url.Values{"mode": {"ro"}, "immutable": {"1"}}
	state, err := schemaState(ctx, path, query)
	if err != nil {
		return err
	}
	if state.Fresh {
		return errors.New("the backup is not an initialized Chitragupta database")
	}
	if state.Version > supported {
		return fmt.Errorf("%w: file is at version %d, this binary supports %d", ErrNewerSchema, state.Version, supported)
	}
	return verifyBackupWith(ctx, path, state.Version, query)
}

func makeReplacedDir(dataDir string, stamp time.Time) (string, error) {
	for ; ; stamp = stamp.Add(time.Millisecond) {
		dir := filepath.Join(dataDir, "replaced-"+stamp.Format(backupTimestamp))
		err := os.Mkdir(dir, 0o700)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("creating the recovery directory: %w", err)
		}
		return dir, nil
	}
}

// copyExclusive copies source to a new file at dest and syncs it. It never overwrites.
func copyExclusive(source, dest string) (err error) {
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("opening the backup: %w", err)
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("staging the backup: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, out.Close(), os.Remove(dest))
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("copying the backup: %w", err)
	}
	if err := out.Sync(); err != nil {
		return fmt.Errorf("syncing the staged copy: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("closing the staged copy: %w", err)
	}
	return nil
}

// syncDir flushes directory entries. Go's Windows file handles cannot sync a directory.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" || strings.TrimSpace(dir) == "" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("opening the data directory for sync: %w", err)
	}
	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("syncing the data directory: %w", err)
	}
	return nil
}
