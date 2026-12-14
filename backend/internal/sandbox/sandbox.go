// Package sandbox runs Typst under the limits of design 7.3. It backs the sandbox-exec helper
// and uses only the standard library.
package sandbox

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// Exit statuses of the helper itself. Typst uses 0 to 2, so 126 and 127 stay unambiguous.
const (
	exitUsage   = 2
	exitFailed  = 126
	ExitNoTypst = 127
)

// Options is what the renderer tells the helper about one Typst run.
type Options struct {
	MemoryBytes uint64
	CPUSeconds  uint64
	FileBytes   uint64
	Proxy       string
	RequestID   string
}

// Args returns the helper arguments that run Typst with typstArgs.
func (o Options) Args(typstArgs ...string) []string {
	args := []string{
		"--memory-bytes", strconv.FormatUint(o.MemoryBytes, 10),
		"--cpu-seconds", strconv.FormatUint(o.CPUSeconds, 10),
		"--file-bytes", strconv.FormatUint(o.FileBytes, 10),
		"--proxy", o.Proxy,
		"--request-id", o.RequestID,
		"--",
	}
	return append(args, typstArgs...)
}

// Main is the helper itself. It returns the exit status; on Linux it returns only on failure,
// because a successful run replaces the process with Typst.
func Main(args, environ []string, stderr io.Writer) int {
	var o Options
	flags := flag.NewFlagSet("sandbox-exec", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Uint64Var(&o.MemoryBytes, "memory-bytes", 0, "address space limit")
	flags.Uint64Var(&o.CPUSeconds, "cpu-seconds", 0, "CPU time limit")
	flags.Uint64Var(&o.FileBytes, "file-bytes", 0, "output file size limit")
	flags.StringVar(&o.Proxy, "proxy", "", "proxy every request is sent to")
	flags.StringVar(&o.RequestID, "request-id", "", "request ID for logs")
	if err := flags.Parse(args); err != nil {
		return exitUsage
	}
	if o.MemoryBytes == 0 || o.CPUSeconds == 0 || o.FileBytes == 0 || o.Proxy == "" {
		fmt.Fprintln(stderr, "sandbox-exec: --memory-bytes, --cpu-seconds, --file-bytes and --proxy are required")
		return exitUsage
	}
	typst, err := exec.LookPath("typst")
	if err != nil {
		if !errors.Is(err, exec.ErrNotFound) {
			fmt.Fprintln(stderr, "sandbox-exec:", err)
		}
		return ExitNoTypst
	}
	if err := run(o, typst, flags.Args(), environ); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		fmt.Fprintln(stderr, "sandbox-exec:", err)
		return exitFailed
	}
	return 0
}

// childVariables are what the helper adds to Typst's environment. The proxy is a black hole, so
// a package import cannot reach the network.
func (o Options) childVariables() []string {
	vars := []string{"HTTP_PROXY=" + o.Proxy, "HTTPS_PROXY=" + o.Proxy, "ALL_PROXY=" + o.Proxy, "NO_PROXY="}
	if o.RequestID != "" {
		vars = append(vars, "CHITRAGUPTA_REQUEST_ID="+o.RequestID)
	}
	return vars
}

// mergedEnvironment is environ with vars in place of any entry of the same name, whatever its case:
// HTTP clients also read the lower-case proxy names.
func mergedEnvironment(environ, vars []string) []string {
	name := func(entry string) string {
		key, _, _ := strings.Cut(entry, "=")
		return strings.ToUpper(key)
	}
	kept := slices.DeleteFunc(slices.Clone(environ), func(entry string) bool {
		return slices.ContainsFunc(vars, func(v string) bool { return name(v) == name(entry) })
	})
	return append(kept, vars...)
}

// Stop says how a helper or Typst process ended.
type Stop int

const (
	Exited    Stop = iota // any other way
	CPULimit              // RLIMIT_CPU
	FileLimit             // RLIMIT_FSIZE
)
