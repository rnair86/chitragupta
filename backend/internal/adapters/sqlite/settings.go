package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// querier is satisfied by both the reader pool and a transaction.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// reader holds every read method; writer embeds it so transactions read on their own connection.
type reader struct{ q querier }

type writer struct{ reader }

func (r reader) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := r.q.QueryRowContext(ctx, "SELECT value FROM system_settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading setting %s: %w", key, err)
	}
	return value, nil
}

func (w writer) SetSetting(ctx context.Context, key, value string) error {
	_, err := w.q.ExecContext(ctx, `INSERT INTO system_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("writing setting %s: %w", key, err)
	}
	return nil
}

// DeleteSetting succeeds when the key was never set.
func (w writer) DeleteSetting(ctx context.Context, key string) error {
	if _, err := w.q.ExecContext(ctx, "DELETE FROM system_settings WHERE key = ?", key); err != nil {
		return fmt.Errorf("deleting setting %s: %w", key, err)
	}
	return nil
}
