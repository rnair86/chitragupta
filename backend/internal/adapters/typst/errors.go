package typst

import (
	"bytes"
	"fmt"
	"os"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

// What the Rust runtime prints before aborting, and how Typst starts a diagnostic.
var (
	allocationFailed = []byte("memory allocation of")
	diagnostic       = []byte("error:")
)

// failure maps a helper that did not succeed to a category (design 7.3). Anything else is an
// ordinary error. stderr is inspected only: it can quote profile text.
func failure(state *os.ProcessState, stderr []byte) error {
	switch stop := sandbox.StopOf(state); {
	case stop == sandbox.CPULimit:
		return domain.RenderFailed(domain.RenderTimeout)
	case stop == sandbox.FileLimit:
		return domain.RenderFailed(domain.RenderOutputTooLarge)
	case state.ExitCode() == sandbox.ExitNoTypst:
		return domain.RenderFailed(domain.RenderMissingBinary)
	// A diagnostic exit quotes the source, which may say anything, so it is read first.
	case state.ExitCode() == 1:
		if bytes.Contains(stderr, diagnostic) {
			return domain.RenderFailed(domain.RenderTemplateError)
		}
	// The abort's signal varies (SIGSEGV for a container's PID 1), so the message decides.
	case bytes.Contains(stderr, allocationFailed):
		return domain.RenderFailed(domain.RenderMemoryLimit)
	}
	return fmt.Errorf("typst failed: %s", state)
}

// tail keeps the last bytes written, so a noisy template cannot grow the server's memory.
type tail struct{ buf []byte }

const tailBytes = 16 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - tailBytes; extra > 0 {
		t.buf = t.buf[:copy(t.buf, t.buf[extra:])]
	}
	return len(p), nil
}
