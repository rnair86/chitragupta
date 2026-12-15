package typst

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

// fakeSignal ends the fake helper the way the kernel would end Typst: a shell takes over the
// process and signals itself, because the Go runtime would catch these signals.
func fakeSignal(mode string) int {
	script := map[string]string{
		"cpu-limit":  "kill -XCPU $$",
		"file-limit": "kill -XFSZ $$",
		"abort":      "echo 'memory allocation of 8 bytes failed' >&2; kill -ABRT $$",
		// abort() ends in a crash when SIGABRT is ignored, as it is for a container's PID 1.
		"crash":      "echo 'memory allocation of 8 bytes failed' >&2; kill -SEGV $$",
		"other-kill": "kill -KILL $$",
		"sleeper":    "/bin/sleep 60",
	}[mode]
	err := syscall.Exec("/bin/sh", []string{"sh", "-c", "ulimit -c 0; " + script}, nil)
	fmt.Fprintln(os.Stderr, mode, err)
	return 3
}

func TestSignalsBecomeCategories(t *testing.T) {
	for mode, want := range map[string]domain.RenderCategory{
		"cpu-limit":  domain.RenderTimeout,
		"file-limit": domain.RenderOutputTooLarge,
		"abort":      domain.RenderMemoryLimit,
		"crash":      domain.RenderMemoryLimit,
	} {
		t.Run(mode, func(t *testing.T) {
			_, err := render(t, fake(t, mode), input())
			assertCategory(t, err, want)
		})
	}
	_, err := render(t, fake(t, "other-kill"), input())
	assertInternal(t, err)
}

// healthyBeside renders the fixture and checks that it produced a PDF.
func healthyBeside(t *testing.T, renderer *Renderer) {
	t.Helper()
	pdf, err := renderer.RenderPDF(context.Background(), classicInput(t, contracts+"data.json"))
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("the healthy compile failed: %d bytes, %v", len(pdf), err)
	}
}

func TestHeavyCompileFailsAloneBesideAHealthyOne(t *testing.T) {
	renderer := New(realConfig(t))
	heavy := input()
	heavy.Source = read(t, "testdata/heavy.typ")
	dir := tempRoot(t)

	var wg sync.WaitGroup
	var heavyErr error
	wg.Go(func() { _, heavyErr = renderer.RenderPDF(context.Background(), heavy) })
	healthyBeside(t, renderer)
	wg.Wait()

	assertCategory(t, heavyErr, domain.RenderMemoryLimit)
	assertEmpty(t, dir)
}

// The proxy holds the package compile open, so the healthy one has to finish while it runs.
func TestPackageCompileFailsAloneBesideAHealthyOne(t *testing.T) {
	cfg := realConfig(t)
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cfg.Proxy = "http://" + listener.Addr().String()
	renderer := New(cfg)
	blocked := input()
	blocked.Source = read(t, "testdata/preview-import.typ")
	dir := tempRoot(t)

	ctx, cancel := context.WithCancel(context.Background())
	var blockedErr error
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, blockedErr = renderer.RenderPDF(ctx, blocked)
	}()
	// Whatever fails below, the render ends and its work folder goes before the test returns.
	defer func() {
		cancel()
		<-finished
	}()

	if err := listener.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatalf("the package compile never reached the proxy: %v", err)
	}
	defer conn.Close()
	healthyBeside(t, renderer)
	select {
	case <-finished:
		t.Fatalf("the package compile ended before the healthy one: %v", blockedErr)
	default:
	}
	listener.Close() // a retry is refused rather than left waiting
	conn.Close()

	<-finished
	assertCategory(t, blockedErr, domain.RenderTemplateError)
	assertEmpty(t, dir)
}

// closingProxy accepts and drops every connection, and counts them.
func closingProxy(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			conn.Close()
		}
	})
	t.Cleanup(func() {
		listener.Close()
		wg.Wait()
	})
	return "http://" + listener.Addr().String(), &hits
}

// The one-off probe of design 16: with a writable cache, a package import makes Typst go to the
// network, and the sandbox's proxy variables must be where it goes.
func TestPackageDownloadsGoToTheProxy(t *testing.T) {
	cfg := realConfig(t)
	proxy, hits := closingProxy(t)
	work := t.TempDir()
	cache := filepath.Join(work, "cache")
	if err := os.WriteFile(filepath.Join(work, "main.typ"), read(t, "testdata/preview-import.typ"), 0o600); err != nil {
		t.Fatal(err)
	}
	options := sandbox.Options{MemoryBytes: DefaultMemoryBytes, CPUSeconds: 60, FileBytes: domain.MaxArtifactBytes, Proxy: proxy}
	cmd := exec.Command(cfg.HelperPath, options.Args("compile", "--root", work, "--package-path", cache,
		"--package-cache-path", cache, filepath.Join(work, "main.typ"), filepath.Join(work, "out.pdf"))...)
	cmd.Env = helperEnvironment()
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "failed to download") {
		t.Fatalf("err = %v, output %s", err, out)
	}
	if hits.Load() == 0 {
		t.Error("Typst did not connect to the proxy")
	}
	var installed []string
	_ = filepath.WalkDir(cache, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			installed = append(installed, path)
		}
		return nil
	})
	if len(installed) != 0 {
		t.Errorf("package files were written: %q", installed)
	}
}

// The same import in the renderer fails without installing anything.
func TestRendererImportNeverLeavesTheHost(t *testing.T) {
	cfg := realConfig(t)
	cfg.Proxy, _ = closingProxy(t)
	in := input()
	in.Source = read(t, "testdata/preview-import.typ")
	_, err := render(t, cfg, in)
	assertCategory(t, err, domain.RenderTemplateError)
}
