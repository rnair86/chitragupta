package sqlite

import (
	"errors"
	"io"
	"path/filepath"
)

// ErrLocked means another process, normally the running server, holds the data directory.
var ErrLocked = errors.New("the data directory is locked by a running server")

const lockFile = "chitragupta.lock"

var errLockBusy = errors.New("lock is held")

// Lock takes the server lock in dir. Closing the result, or the process exiting, releases it.
func Lock(dir string) (io.Closer, error) {
	lock, err := tryLock(filepath.Join(dir, lockFile))
	if errors.Is(err, errLockBusy) {
		return nil, ErrLocked
	}
	return lock, err
}
