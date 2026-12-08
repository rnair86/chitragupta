package domain

import "context"

// SettingsReader returns ErrNotFound for a key that was never set.
type SettingsReader interface {
	Setting(ctx context.Context, key string) (string, error)
}

// Reader groups the read methods of every repository.
type Reader interface {
	SettingsReader
}

// Tx is a unit of work. Its reads see its own writes.
type Tx interface {
	Reader
	SetSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error
}

// Store runs Reader calls outside any transaction. InTx commits when fn returns nil
// and rolls back on an error or a panic.
type Store interface {
	Reader
	InTx(ctx context.Context, fn func(Tx) error) error
}
