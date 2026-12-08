package sqlite

import "errors"

// ErrLocked means another process, normally the running server, holds the data directory.
var ErrLocked = errors.New("the data directory is locked by a running server")

const lockFile = "chitragupta.lock"
