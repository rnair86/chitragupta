package sqlite

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
)

// ErrLocked means another process, normally the running server, holds the data directory.
var ErrLocked = errors.New("the data directory is locked by a running server")

const lockFile = "chitragupta.lock"

var errLockBusy = errors.New("lock is held")

// DataLock is the exclusive lock on one data directory.
type DataLock struct {
	dir    string
	closer io.Closer
	mu     sync.Mutex // held for a whole restore, so Close cannot release the lock mid-operation
	closed bool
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
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	return l.closer.Close()
}

// use reports whether l is still held and covers dir. On success the caller must call l.mu.Unlock.
func (l *DataLock) use(dir string) bool {
	if l == nil {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil || abs != l.dir {
		return false
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return false
	}
	return true
}
