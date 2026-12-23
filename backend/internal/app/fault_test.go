package app

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var errInjected = errors.New("injected failure")

// faults records the port calls of one operation and fails one of them. A nil *faults does nothing.
type faults struct {
	calls  []string
	failAt int // 1-based; 0 fails nothing
	// before runs once, ahead of the named call, to stand in for a concurrent request.
	before map[string]func()
}

func (f *faults) hit(name string) error {
	if f == nil {
		return nil
	}
	f.calls = append(f.calls, name)
	if change := f.before[name]; change != nil {
		delete(f.before, name)
		change()
	}
	if len(f.calls) == f.failAt {
		return errInjected
	}
	return nil
}

// storedState copies every row the fake holds, so a test can show that nothing was written.
func (s *fakeStore) storedState() any {
	return []any{
		maps.Clone(s.settings), maps.Clone(s.users), maps.Clone(s.sessions), maps.Clone(s.apiTokens),
		maps.Clone(s.profileBasics), maps.Clone(s.profileSections), maps.Clone(s.profileEntries),
		maps.Clone(s.profileRevisions), slices.Clone(s.checkpoints), maps.Clone(s.templates),
		maps.Clone(s.templateSources), maps.Clone(s.templateVersions), maps.Clone(s.documents),
		maps.Clone(s.revisions), maps.Clone(s.idempotency), maps.Clone(s.artifacts),
	}
}

// operation is one use case on a freshly prepared store.
type operation struct {
	store *fakeStore
	run   func() error
}

// exceptions names the calls whose failure a use case treats differently by design.
type exceptions struct {
	// unwrapped failures reach the caller as text only, so that a missing row of the server's own
	// data is not read as the caller's not_found.
	unwrapped []string
	// afterCommit failures happen once the use case has committed, so what it committed stays.
	afterCommit []string
}

// failEachStoreCall runs the operation once to list its store calls, then once per call with that
// call failing. Every failure must reach the caller and leave the store as it was.
func failEachStoreCall(t *testing.T, prepare func(t *testing.T) operation, except exceptions) {
	t.Helper()
	clean := prepare(t)
	recorded := &faults{}
	clean.store.faults = recorded
	if err := clean.run(); err != nil {
		t.Fatalf("without faults: %v", err)
	}
	clean.store.faults = nil
	if len(recorded.calls) == 0 {
		t.Fatal("the operation made no store call")
	}
	for i, name := range recorded.calls {
		op := prepare(t)
		before := op.store.storedState()
		op.store.faults = &faults{failAt: i + 1}
		err := op.run()
		op.store.faults = nil
		switch {
		case err == nil:
			t.Errorf("call %d %s: the failure was swallowed", i+1, name)
		case slices.Contains(except.unwrapped, name):
			if errors.Is(err, domain.ErrNotFound) || !strings.Contains(err.Error(), errInjected.Error()) {
				t.Errorf("call %d %s: error = %v", i+1, name, err)
			}
		case !errors.Is(err, errInjected):
			t.Errorf("call %d %s: error = %v, want the store's error", i+1, name, err)
		}
		if !slices.Contains(except.afterCommit, name) && !reflect.DeepEqual(before, op.store.storedState()) {
			t.Errorf("call %d %s: the failed operation changed stored state", i+1, name)
		}
	}
}
