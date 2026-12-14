package sandbox_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fakeTypst puts a shell script named typst on a private PATH and returns that PATH entry.
func fakeTypst(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "typst"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + dir
}

func TestChildGetsOnlyTheDocumentedEnvironment(t *testing.T) {
	path := fakeTypst(t, "/bin/cat /proc/$$/environ")
	o := options()
	o.RequestID = "req-1"
	stdout, stderr, code := runHelper(t, []string{path, "SECRET=hunter2", "HOME=/root", "no_proxy=*"}, o.Args()...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	got := strings.Split(strings.TrimRight(stdout, "\x00"), "\x00")
	slices.Sort(got)
	want := []string{
		"ALL_PROXY=http://127.0.0.1:9",
		"CHITRAGUPTA_REQUEST_ID=req-1",
		"HTTPS_PROXY=http://127.0.0.1:9",
		"HTTP_PROXY=http://127.0.0.1:9",
		"NO_PROXY=",
	}
	if !slices.Equal(got, want) {
		t.Errorf("environment = %q, want %q", got, want)
	}
}

func TestArgumentsAndExitStatusPassThrough(t *testing.T) {
	path := fakeTypst(t, `printf '%s|' "$@"; exit 1`)
	stdout, _, code := runHelper(t, []string{path}, options().Args("compile", "a b", "--jobs", "2", "--")...)
	if code != 1 || stdout != "compile|a b|--jobs|2|--|" {
		t.Errorf("exit %d, arguments %q", code, stdout)
	}
}

func TestLimitsAreSetOnTheChild(t *testing.T) {
	path := fakeTypst(t, "/bin/cat /proc/$$/limits /proc/$$/coredump_filter /proc/$$/oom_score_adj")
	stdout, stderr, code := runHelper(t, []string{path}, options().Args()...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{
		`Max address space\s+536870912\s+536870912`,
		`Max cpu time\s+12\s+13`,
		`Max file size\s+20971520\s+20971520`,
		`Max core file size\s+0\s+0`, // a core dump would keep profile text
		`\n00000000\n1000\n$`,        // nothing mapped goes into a dump, piped collectors included
	} {
		if !regexp.MustCompile(want).MatchString(stdout) {
			t.Errorf("limits do not match %q:\n%s", want, stdout)
		}
	}
}

// With the soft limit at an inherited hard limit the kernel sends SIGKILL, not SIGXCPU.
func TestLowerInheritedCPULimitStillSignalsFirst(t *testing.T) {
	path := fakeTypst(t, "/bin/cat /proc/$$/limits")
	cmd := exec.Command("/bin/sh", append([]string{"-c", `ulimit -t 5 && exec "$0" "$@"`, helperPath}, options().Args()...)...)
	cmd.Env = []string{"GOMAXPROCS=1", "GOGC=off", "GOMEMLIMIT=off", path}
	out, err := cmd.CombinedOutput()
	if err != nil || !regexp.MustCompile(`Max cpu time\s+4\s+5`).Match(out) {
		t.Errorf("err = %v, limits:\n%s", err, out)
	}
}
