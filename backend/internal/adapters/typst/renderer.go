// Package typst compiles documents with the Typst CLI, only ever through sandbox-exec
// (design 7.3).
package typst

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

const (
	DefaultTimeout     = 5 * time.Second
	DefaultMemoryBytes = 512 << 20
	DefaultProxy       = "http://127.0.0.1:9" // the discard port
)

// Config is set by the composition root.
type Config struct {
	HelperPath  string
	HelperArgs  []string // what turns HelperPath into the helper, e.g. "sandbox-exec"
	FontDir     string
	Timeout     time.Duration
	MemoryBytes uint64
	Proxy       string
	Logger      *slog.Logger // nil means slog.Default
}

// Renderer implements domain.Renderer.
type Renderer struct {
	cfg Config

	mu        sync.Mutex
	toolchain domain.Toolchain // filled in as each part is first read
}

var _ domain.Renderer = (*Renderer)(nil)

func New(cfg Config) *Renderer {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Renderer{cfg: cfg}
}

// RenderPDF compiles one document in a work folder of its own, which it removes.
func (r *Renderer) RenderPDF(ctx context.Context, in domain.RenderInput) ([]byte, error) {
	// Typst falls back to other fonts with only a warning, and the first export is kept for good.
	if _, err := r.fingerprint(); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "chitragupta-render-*")
	if err != nil {
		return nil, fmt.Errorf("creating the work folder: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(work); err != nil {
			r.cfg.Logger.WarnContext(ctx, "removing a render work folder failed", "error", err)
		}
	}()

	root := filepath.Join(work, "root")
	packages, cache := filepath.Join(work, "packages"), filepath.Join(work, "package-cache")
	// Empty and read-only: nothing to import, and nowhere to put a download.
	for dir, mode := range map[string]os.FileMode{root: 0o700, packages: 0o500, cache: 0o500} {
		if err := os.Mkdir(dir, mode); err != nil {
			return nil, fmt.Errorf("creating the work folder: %w", err)
		}
	}
	for name, content := range map[string][]byte{"main.typ": in.Source, "data.json": in.Data, "theme.json": in.Theme} {
		if err := os.WriteFile(filepath.Join(root, name), content, 0o600); err != nil {
			return nil, fmt.Errorf("writing %s: %w", name, err)
		}
	}

	out := filepath.Join(root, "out.pdf")
	err = r.run(ctx, in.RequestID, nil, "compile", "--root", root, "--ignore-system-fonts", "--font-path", r.cfg.FontDir,
		"--package-path", packages, "--package-cache-path", cache, "--jobs", "2",
		"--creation-timestamp", strconv.FormatInt(in.CreatedAt.Unix(), 10), filepath.Join(root, "main.typ"), out)
	if err != nil {
		return nil, err
	}
	// The size is checked first, so an oversized file is never read into memory.
	info, err := os.Stat(out)
	if err != nil {
		return nil, fmt.Errorf("typst wrote no output: %w", err)
	}
	if info.Size() > domain.MaxArtifactBytes {
		return nil, domain.RenderFailed(domain.RenderOutputTooLarge)
	}
	pdf, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("reading the output: %w", err)
	}
	return pdf, nil
}

// Toolchain reports the Typst version and font fingerprint artifacts are recorded with.
func (r *Renderer) Toolchain(ctx context.Context) (domain.Toolchain, error) {
	fonts, err := r.fingerprint()
	if err != nil {
		return domain.Toolchain{}, err
	}
	r.mu.Lock()
	version := r.toolchain.TypstVersion
	r.mu.Unlock()
	if version == "" {
		var out bytes.Buffer
		if err := r.run(ctx, "", &out, "--version"); err != nil {
			return domain.Toolchain{}, fmt.Errorf("reading the Typst version: %w", err)
		}
		fields := strings.Fields(out.String())
		if len(fields) < 2 || fields[0] != "typst" {
			return domain.Toolchain{}, errors.New("reading the Typst version: unexpected output")
		}
		version = fields[1]
		r.mu.Lock()
		r.toolchain.TypstVersion = version
		r.mu.Unlock()
	}
	return domain.Toolchain{TypstVersion: version, FontFingerprint: fonts}, nil
}

func (r *Renderer) fingerprint() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.toolchain.FontFingerprint == "" {
		sum, err := fontFingerprint(r.cfg.FontDir)
		if err != nil {
			return "", err
		}
		r.toolchain.FontFingerprint = sum
	}
	return r.toolchain.FontFingerprint, nil
}

// run starts the helper and waits for it, mapping its failure to a category.
func (r *Renderer) run(ctx context.Context, requestID string, stdout io.Writer, typstArgs ...string) error {
	limited, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()
	options := sandbox.Options{
		MemoryBytes: r.cfg.MemoryBytes,
		// CPU time adds up across Typst's threads, so the backstop is twice the timeout.
		CPUSeconds: uint64(math.Ceil((2*r.cfg.Timeout + 2*time.Second).Seconds())),
		FileBytes:  domain.MaxArtifactBytes,
		Proxy:      r.cfg.Proxy,
		RequestID:  requestID,
	}
	cmd := exec.CommandContext(limited, r.cfg.HelperPath, append(append([]string{}, r.cfg.HelperArgs...), options.Args(typstArgs...)...)...)
	cmd.Env = helperEnvironment()
	stderr := &tail{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second
	killWholeTree(cmd)

	err := cmd.Run()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("rendering: %w", ctx.Err())
	case limited.Err() != nil:
		return domain.RenderFailed(domain.RenderTimeout)
	case cmd.ProcessState == nil:
		return fmt.Errorf("starting the sandbox helper: %w", err)
	}
	return failure(cmd.ProcessState, stderr.buf)
}

// helperEnvironment keeps the helper's Go runtime small enough to set its limits (design 7.3).
func helperEnvironment() []string {
	env := []string{"GOMAXPROCS=1", "GOGC=off", "GOMEMLIMIT=off"}
	if runtime.GOOS == "linux" {
		return append(env, "PATH="+os.Getenv("PATH"))
	}
	return append(os.Environ(), env...)
}

// killWholeTree makes a cancel reach Typst on Windows, where the helper cannot replace itself
// and runs Typst as a child.
func killWholeTree(cmd *exec.Cmd) {
	if runtime.GOOS != "windows" {
		return
	}
	cmd.Cancel = func() error {
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
