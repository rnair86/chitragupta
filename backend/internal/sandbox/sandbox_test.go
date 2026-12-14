package sandbox_test

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

// runHelper runs the helper with only the given PATH plus what a test adds, and returns its exit code.
func runHelper(t *testing.T, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(helperPath, args...)
	// As the renderer starts it: a small Go runtime, so nothing allocates under the limits.
	cmd.Env = append([]string{"GOMAXPROCS=1", "GOGC=off", "GOMEMLIMIT=off"}, env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
}

func options() sandbox.Options {
	return sandbox.Options{MemoryBytes: 512 << 20, CPUSeconds: 12, FileBytes: 20 << 20, Proxy: "http://127.0.0.1:9"}
}

func TestMissingTypstExits127(t *testing.T) {
	_, stderr, code := runHelper(t, []string{"PATH=" + t.TempDir(), "SystemRoot=" + os.Getenv("SystemRoot")},
		options().Args("--version")...)
	if code != 127 {
		t.Errorf("exit = %d, want 127; stderr %q", code, stderr)
	}
}

func TestBadFlagsExit2(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"--memory-bytes", "-1", "--", "--version"}, {"--version"}} {
		if _, stderr, code := runHelper(t, nil, args...); code != 2 {
			t.Errorf("args %q: exit = %d, want 2; stderr %q", args, code, stderr)
		}
	}
}
