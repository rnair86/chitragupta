package sqlite

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync/atomic"
)

// ErrLocked means another process, normally the running server, holds the data directory.
var ErrLocked = errors.New("the data directory is locked by a running server")

const lockFile = "chitragupta.lock"

var errLockBusy = errors.New("lock is held")

// DataLock is the exclusive lock on one data directory.
type DataLock struct {
	dir    string
	closer io.Closer
	closed atomic.Bool
}

// Lock takes the server lock in dir. Closing the result, or the process exiting, releases it.
func Lock(dir string) (*DataLock, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolving the data directory: %w", err)
	}
	closer, err := tryLock(filepath.Join(abs, lockFile))
	if errors.Is(err, errLockBusy) {
		return nil, ErrLocked
	}
	if err != nil {
		return nil, err
	}
	return &DataLock{dir: abs, closer: closer}, nil
}

func (l *DataLock) Close() error {
	if l.closed.Swap(true) {
		return nil
	}
	return l.closer.Close()
}

// holds reports whether l is still held and covers dir.
func (l *DataLock) holds(dir string) bool {
	abs, err := filepath.Abs(dir)
	return l != nil && !l.closed.Load() && err == nil && abs == l.dir
}
