package typst

import (
	"fmt"
	"os"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

// How lines of Typst's stderr start when they matter here. Quoted source never starts a line:
// Typst puts a line number in front of it.
const (
	diagnosticLine = "error:"
	// A full disk or an unwritable folder: the server's fault, not the template's.
	writeFailedLine = "error: failed to write"
	// What the Rust runtime prints before it aborts.
	allocationLine = "memory allocation of"
)

// outcome reads stderr as it arrives and keeps only what it recognized: the output can be long,
// and it can quote profile text.
type outcome struct {
	diagnostic, writeFailed, allocationFailed bool

	line []byte // the start of the current line, no longer than the longest marker
	// The current line opens the first diagnostic. Later lines can be part of its message.
	firstError bool
}

func (o *outcome) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == '\n' {
			o.line, o.firstError = o.line[:0], false
			continue
		}
		if len(o.line) == len(writeFailedLine) {
			continue
		}
		o.line = append(o.line, b)
		switch string(o.line) {
		case diagnosticLine:
			o.firstError, o.diagnostic = !o.diagnostic, true
		case writeFailedLine:
			o.writeFailed = o.writeFailed || o.firstError
		case allocationLine:
			o.allocationFailed = true
		}
	}
	return len(p), nil
}

// failure maps a helper that did not succeed to a category (design 7.3). Anything else is an
// ordinary error.
func failure(state *os.ProcessState, stderr *outcome) error {
	switch stop := sandbox.StopOf(state); {
	case stop == sandbox.CPULimit:
		return domain.RenderFailed(domain.RenderTimeout)
	case stop == sandbox.FileLimit:
		return domain.RenderFailed(domain.RenderOutputTooLarge)
	case state.ExitCode() == sandbox.ExitNoTypst:
		return domain.RenderFailed(domain.RenderMissingBinary)
	case state.ExitCode() == 1:
		if stderr.diagnostic && !stderr.writeFailed {
			return domain.RenderFailed(domain.RenderTemplateError)
		}
	// The abort's signal varies (SIGSEGV for a container's PID 1), so the message decides.
	case stderr.allocationFailed:
		return domain.RenderFailed(domain.RenderMemoryLimit)
	}
	return fmt.Errorf("typst failed: %s", state)
}
