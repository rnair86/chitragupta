package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var _ domain.Store = (*Store)(nil)

func newStore(t *testing.T) *Store {
	t.Helper()
	return openTest(t, filepath.Join(t.TempDir(), "db"))
}

func assertSetting(t *testing.T, r domain.Reader, key, want string) {
	t.Helper()
	got, err := r.Setting(context.Background(), key)
	if want == "" {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("Setting(%q) = %q, %v, want ErrNotFound", key, got, err)
		}
		return
	}
	if err != nil || got != want {
		t.Errorf("Setting(%q) = %q, %v, want %q", key, got, err, want)
	}
}

func TestInTxReadsItsOwnWritesAndCommits(t *testing.T) {
	store := newStore(t)
	err := store.InTx(t.Context(), func(tx domain.Tx) error {
		assertSetting(t, tx, "k", "")
		for _, value := range []string{"first", "second"} {
			if err := tx.SetSetting(t.Context(), "k", value); err != nil {
				return err
			}
			assertSetting(t, tx, "k", value)
		}
		assertSetting(t, store, "k", "") // readers see only committed data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertSetting(t, store, "k", "second")
}

func TestDeleteSetting(t *testing.T) {
	store := newStore(t)
	err := store.InTx(t.Context(), func(tx domain.Tx) error {
		if err := tx.SetSetting(t.Context(), "k", "v"); err != nil {
			return err
		}
		// The second call covers a key that does not exist.
		for range 2 {
			if err := tx.DeleteSetting(t.Context(), "k"); err != nil {
				return err
			}
			assertSetting(t, tx, "k", "")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertSetting(t, store, "k", "")
}

func TestInTxRollsBack(t *testing.T) {
	store := newStore(t)
	boom := errors.New("boom")
	write := func(tx domain.Tx) {
		if err := tx.SetSetting(t.Context(), "k", "v"); err != nil {
			t.Fatal(err)
		}
	}

	err := store.InTx(t.Context(), func(tx domain.Tx) error { write(tx); return boom })
	if !errors.Is(err, boom) {
		t.Errorf("InTx = %v, want the callback error", err)
	}
	assertSetting(t, store, "k", "")

	func() {
		defer func() {
			if recover() != boom {
				t.Error("the panic did not propagate")
			}
		}()
		_ = store.InTx(t.Context(), func(tx domain.Tx) error { write(tx); panic(boom) })
	}()
	assertSetting(t, store, "k", "")

	// The single writer connection must have been returned to the pool.
	if err := store.InTx(t.Context(), func(tx domain.Tx) error { write(tx); return nil }); err != nil {
		t.Fatal(err)
	}
}

// A deferred transaction would let another writer in before this one's first write.
func TestInTxTakesTheWriteLockAtBegin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	store := openTest(t, path)
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	err = store.InTx(t.Context(), func(domain.Tx) error {
		if _, err := other.Exec("BEGIN IMMEDIATE"); err == nil {
			t.Error("a second writer began while InTx was open")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInTxSerializesWriters(t *testing.T) {
	store := newStore(t)
	ctx := t.Context()
	const writers = 20

	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			err := store.InTx(ctx, func(tx domain.Tx) error {
				value, err := tx.Setting(ctx, "count")
				if errors.Is(err, domain.ErrNotFound) {
					value = "0"
				} else if err != nil {
					return err
				}
				n, err := strconv.Atoi(value)
				if err != nil {
					return err
				}
				return tx.SetSetting(ctx, "count", strconv.Itoa(n+1))
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	assertSetting(t, store, "count", strconv.Itoa(writers))
}

func TestReadyFailsWhenTheDatabaseIsUnavailable(t *testing.T) {
	store := newStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ready(t.Context()); err == nil {
		t.Error("Ready succeeded on a closed store")
	}
}
