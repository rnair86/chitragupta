// Package sqlite is the relational store adapter. It owns the connections, the schema and the SQL.
package sqlite

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

type Options struct {
	BusyTimeoutMS int
	Readers       int
	// Version is the running release, compared with the one that last started this database.
	Version string
}

const cacheSizeKiB = 2000

// fileURI escapes the path, so characters such as # or ? in DATA_DIR cannot change the options.
func fileURI(path string, query url.Values) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving the database path: %w", err)
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed // a Windows drive letter
	}
	return (&url.URL{Scheme: "file", Path: slashed, RawQuery: query.Encode()}).String(), nil
}

// openPool applies the same settings to every connection. The driver runs busy_timeout first,
// so the switch to WAL waits for a lock instead of failing.
func openPool(path string, opts Options, connections int, extra url.Values) (*sql.DB, error) {
	query := url.Values{"_pragma": {
		fmt.Sprintf("busy_timeout(%d)", opts.BusyTimeoutMS),
		"journal_mode(wal)",
		"foreign_keys(1)",
		fmt.Sprintf("cache_size(-%d)", cacheSizeKiB),
	}}
	for key, values := range extra {
		query[key] = values
	}
	dsn, err := fileURI(path, query)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(connections)
	return db, nil
}
