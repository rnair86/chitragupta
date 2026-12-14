package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeepOutOfDumps(t *testing.T) {
	filter := filepath.Join(t.TempDir(), "coredump_filter")
	if err := os.WriteFile(filter, []byte("00000033"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keepOutOfDumps(filter); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filter); err != nil || string(got) != "0" {
		t.Errorf("filter = %q, %v", got, err)
	}
	// A kernel without core dumps has no such file, so there is nothing to leak.
	absent := filepath.Join(t.TempDir(), "coredump_filter")
	if err := keepOutOfDumps(absent); err != nil {
		t.Errorf("absent filter: %v", err)
	}
	if _, err := os.Stat(absent); err == nil {
		t.Error("the absent filter was created")
	}
	// A refused write means a dump could hold the resume, so Typst must not start.
	if err := keepOutOfDumps(t.TempDir()); err == nil {
		t.Error("a refused write was ignored")
	}
}
