//go:build !linux

package sandbox

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// run is a pass-through for development hosts: Typst gets the helper's environment and no limits,
// which CI and production enforce on Linux.
func run(o Options, typst string, args, environ []string) error {
	env := mergedEnvironment(environ, o.childVariables())
	if runtime.GOOS != "windows" {
		return syscall.Exec(typst, append([]string{typst}, args...), env)
	}
	// Windows has no execve, so Typst runs as a child.
	cmd := exec.Command(typst, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// StopOf reports an exit status: without limits there is no limit signal to tell apart.
func StopOf(*os.ProcessState) Stop { return Exited }
