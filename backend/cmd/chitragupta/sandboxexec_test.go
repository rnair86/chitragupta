package main

import (
	"bytes"
	"context"
	"os"
	"testing"
)

// serve probes the renderer by running this binary as the helper. Here that is the test binary,
// which must neither run the tests again nor set limits under the race detector (design 7.3).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "sandbox-exec" {
		os.Exit(127)
	}
	os.Exit(m.Run())
}

func TestSandboxExecSubcommandRunsTheHelper(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no Typst, so the helper returns instead of replacing this process
	for want, args := range map[int][]string{
		2:   {"sandbox-exec", "--nope"},
		127: {"sandbox-exec", "--memory-bytes", "1", "--cpu-seconds", "1", "--file-bytes", "1", "--proxy", "p", "--", "--version"},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(context.Background(), args, env(nil), &stdout, &stderr); got != want {
			t.Errorf("%q: exit %d, want %d; stderr %s", args, got, want, &stderr)
		}
		if stdout.Len() != 0 {
			t.Errorf("%q wrote %q to stdout, which carries Typst's output", args, &stdout)
		}
	}
}
