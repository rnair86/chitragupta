package typst

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestFailureCategories(t *testing.T) {
	for mode, want := range map[string]domain.RenderCategory{
		"no-typst":       domain.RenderMissingBinary,
		"template-error": domain.RenderTemplateError,
		"over-cap":       domain.RenderOutputTooLarge,
		// A diagnostic quotes the source, which may say anything.
		"quoting-error": domain.RenderTemplateError,
		// Only the first line says it is an error, and the trace behind it is long.
		"long-diagnostic": domain.RenderTemplateError,
	} {
		t.Run(mode, func(t *testing.T) {
			pdf, err := render(t, fake(t, mode), input())
			assertCategory(t, err, want)
			if pdf != nil {
				t.Errorf("returned %d bytes with a failure", len(pdf))
			}
		})
	}
}

func TestUncategorisedFailures(t *testing.T) {
	for _, mode := range []string{"silent-failure", "usage-error", "no-output", "write-failure"} {
		t.Run(mode, func(t *testing.T) {
			_, err := render(t, fake(t, mode), input())
			assertInternal(t, err)
		})
	}
}

// Compiler output can quote profile text, so it stays out of errors and therefore logs.
func TestFailuresDoNotQuoteTheCompiler(t *testing.T) {
	for _, mode := range []string{"template-error", "usage-error", "alloc-failure"} {
		_, err := render(t, fake(t, mode), input())
		if err == nil || strings.Contains(err.Error(), "Ada") || strings.Contains(err.Error(), "argument") {
			t.Errorf("%s: err = %v", mode, err)
		}
	}
}

func TestSlowRenderTimesOut(t *testing.T) {
	cfg := fake(t, "hang")
	cfg.Timeout = 200 * time.Millisecond
	started := time.Now()
	_, err := render(t, cfg, input())
	assertCategory(t, err, domain.RenderTimeout)
	if waited := time.Since(started); waited > 15*time.Second {
		t.Errorf("returned after %s", waited)
	}
}

// A caller that goes away is not a render failure.
func TestCancelledCallerGetsItsContextError(t *testing.T) {
	dir := tempRoot(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := New(fake(t, "hang")).RenderPDF(ctx, input())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the caller's deadline", err)
	}
	assertInternal(t, err)
	assertEmpty(t, dir)
}

// Compiler output arrives in pieces of any size.
func TestMarkersSplitAcrossWrites(t *testing.T) {
	text := "warning: x\nerror: failed to write PDF file\nmemory allocation of 8 bytes failed\n"
	for _, size := range []int{1, 3, 7, len(text)} {
		var o outcome
		for rest := []byte(text); len(rest) > 0; rest = rest[min(size, len(rest)):] {
			if n, err := o.Write(rest[:min(size, len(rest))]); n != min(size, len(rest)) || err != nil {
				t.Fatalf("Write = %d, %v", n, err)
			}
		}
		if !o.diagnostic || !o.writeFailed || !o.allocationFailed {
			t.Errorf("pieces of %d: %+v", size, o)
		}
	}
	// Only the first error line is Typst's: a message can carry lines of its own.
	for _, text := range []string{
		"error: panicked\n3 | error: failed to write\n",
		"error: panicked with: x\nerror: failed to write\n",
	} {
		var spoofed outcome
		fmt.Fprint(&spoofed, text)
		if !spoofed.diagnostic || spoofed.writeFailed {
			t.Errorf("%q: %+v", text, spoofed)
		}
	}
}
