//go:build !linux

package typst

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

// Signals are how Linux reports limits; other hosts enforce none. These modes stand in for the
// Windows helper and the Typst child it waits for.
func fakeSignal(mode string) int {
	switch mode {
	case "parent":
		cmd := exec.Command(os.Args[0], "fake-helper", "child")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	case "child":
		time.Sleep(3 * time.Second)
		_ = os.WriteFile(os.Getenv("CHITRAGUPTA_TEST_MARKER"), nil, 0o600)
	}
	return 3
}
