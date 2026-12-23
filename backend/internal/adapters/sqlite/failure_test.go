package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// A query that could not run must never look like an empty result or a missing row: callers act on
// ErrNotFound, for example by creating the signing key or a first revision.
func TestEveryPortCallReportsAQueryThatCouldNotRun(t *testing.T) {
	store := openTest(t, filepath.Join(t.TempDir(), "app.db"))
	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	check := func(t *testing.T, port reflect.Type, target any) {
		t.Helper()
		for i := range port.NumMethod() {
			name := port.Method(i).Name
			method := reflect.ValueOf(target).MethodByName(name)
			args := []reflect.Value{reflect.ValueOf(canceled)}
			for n := 1; n < method.Type().NumIn(); n++ {
				arg := reflect.New(method.Type().In(n)).Elem()
				// An empty ID list is answered without a query.
				if arg.Kind() == reflect.Slice {
					arg = reflect.Append(arg, reflect.ValueOf("id"))
				}
				args = append(args, arg)
			}
			out := method.Call(args)
			err, _ := out[len(out)-1].Interface().(error)
			if !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrNotFound) {
				t.Errorf("%s: error = %v, want context.Canceled", name, err)
			}
			for _, value := range out[:len(out)-1] {
				if !value.IsZero() {
					t.Errorf("%s: returned %v with its error", name, value)
				}
			}
		}
	}

	t.Run("outside a transaction", func(t *testing.T) {
		check(t, reflect.TypeFor[domain.Reader](), store)
	})
	t.Run("in a read snapshot", func(t *testing.T) {
		if err := store.View(t.Context(), func(r domain.Reader) error {
			check(t, reflect.TypeFor[domain.Reader](), r)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("in a write transaction", func(t *testing.T) {
		if err := store.InTx(t.Context(), func(tx domain.Tx) error {
			check(t, reflect.TypeFor[domain.Tx](), tx)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("the transaction itself", func(t *testing.T) {
		ran := false
		err := store.InTx(canceled, func(domain.Tx) error { ran = true; return nil })
		if !errors.Is(err, context.Canceled) || ran {
			t.Errorf("InTx: error = %v, ran = %v", err, ran)
		}
		err = store.View(canceled, func(domain.Reader) error { ran = true; return nil })
		if !errors.Is(err, context.Canceled) || ran {
			t.Errorf("View: error = %v, ran = %v", err, ran)
		}
	})
}
