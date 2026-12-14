package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

// run replaces the process with Typst. The child gets only the sandbox's own variables.
//
// The address space limit is far below what this Go process has already reserved, so nothing may
// allocate once it is set: everything execve needs is prepared first, and both calls are raw.
func run(o Options, typst string, args, _ []string) error {
	// Best effort: without it the kernel may pick the server rather than Typst when memory runs out.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0)
	if err := keepOutOfDumps("/proc/self/coredump_filter"); err != nil {
		return err
	}

	path, err := syscall.BytePtrFromString(typst)
	if err != nil {
		return err
	}
	argv, err := syscall.SlicePtrFromStrings(append([]string{typst}, args...))
	if err != nil {
		return err
	}
	env, err := syscall.SlicePtrFromStrings(o.childVariables())
	if err != nil {
		return err
	}
	// The CPU hard limit is one second above the soft one, so the kernel sends SIGXCPU first.
	limits := [...]struct {
		resource int
		value    syscall.Rlimit
	}{
		{syscall.RLIMIT_CPU, syscall.Rlimit{Cur: o.CPUSeconds, Max: o.CPUSeconds + 1}},
		// A core dump would leave the resume's text behind.
		{syscall.RLIMIT_CORE, syscall.Rlimit{}},
		{syscall.RLIMIT_FSIZE, syscall.Rlimit{Cur: o.FileBytes, Max: o.FileBytes}},
		{syscall.RLIMIT_AS, syscall.Rlimit{Cur: o.MemoryBytes, Max: o.MemoryBytes}},
	}
	for i := range limits {
		// An unprivileged process cannot raise a hard limit, so a lower inherited one stays.
		var current syscall.Rlimit
		if err := syscall.Getrlimit(limits[i].resource, &current); err != nil {
			return fmt.Errorf("reading a resource limit: %w", err)
		}
		limits[i].value.Max = min(limits[i].value.Max, current.Max)
		limits[i].value.Cur = min(limits[i].value.Cur, limits[i].value.Max)
		// At the hard limit the kernel kills outright, which would not read as a timeout.
		if v := &limits[i].value; limits[i].resource == syscall.RLIMIT_CPU && v.Cur == v.Max && v.Max > 1 {
			v.Cur--
		}
	}

	for i := range limits {
		_, _, errno := syscall.RawSyscall6(syscall.SYS_PRLIMIT64, 0, uintptr(limits[i].resource),
			uintptr(unsafe.Pointer(&limits[i].value)), 0, 0, 0)
		if errno != 0 {
			return errno
		}
	}
	_, _, errno := syscall.RawSyscall(syscall.SYS_EXECVE, uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(&argv[0])), uintptr(unsafe.Pointer(&env[0])))
	return errno
}

// StopOf reads how the process ended from the signals the limits raise.
func StopOf(state *os.ProcessState) Stop {
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return Exited
	}
	switch status.Signal() {
	case syscall.SIGXCPU:
		return CPULimit
	case syscall.SIGXFSZ:
		return FileLimit
	}
	return Exited
}

// keepOutOfDumps leaves every mapping out of a core dump. A dump piped to a collector ignores
// RLIMIT_CORE; this setting binds it too, and both carry over execve.
func keepOutOfDumps(filter string) error {
	// No O_CREATE: a kernel without core dumps has no filter file.
	f, err := os.OpenFile(filter, os.O_WRONLY|os.O_TRUNC, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		_, err = f.WriteString("0")
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		return fmt.Errorf("keeping the render out of core dumps: %w", err)
	}
	return nil
}
