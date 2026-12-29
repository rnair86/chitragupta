package typst

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestSuccessReturnsTheOutput(t *testing.T) {
	for mode, size := range map[string]int{"noisy-success": 10, "cap": domain.MaxArtifactBytes} {
		t.Run(mode, func(t *testing.T) {
			pdf, err := render(t, fake(t, mode), input())
			if err != nil || len(pdf) != size {
				t.Errorf("%d bytes, %v; want %d", len(pdf), err, size)
			}
		})
	}
}

func TestCompileRootAndArguments(t *testing.T) {
	cfg := fake(t, "record")
	cfg.Timeout = 5 * time.Second
	out, err := render(t, cfg, input())
	if err != nil {
		t.Fatal(err)
	}
	var args, env, paths []string
	for line := range strings.Lines(string(out)) {
		kind, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch kind {
		case "arg":
			args = append(args, rest)
		case "env":
			env = append(env, rest)
		case "path":
			paths = append(paths, rest)
		}
	}

	split := slices.Index(args, "--")
	if split < 0 {
		t.Fatalf("no -- in %q", args)
	}
	wantHelper := []string{"--memory-bytes", strconv.Itoa(512 << 20), "--cpu-seconds", "12",
		"--file-bytes", strconv.Itoa(20 << 20), "--proxy", "http://127.0.0.1:9", "--request-id", "req-1"}
	if !slices.Equal(args[:split], wantHelper) {
		t.Errorf("helper flags = %q, want %q", args[:split], wantHelper)
	}
	typst := args[split+1:]
	root := typst[slices.Index(typst, "--root")+1]
	work := filepath.Dir(root)
	want := []string{"compile", "--root", root, "--ignore-system-fonts", "--font-path", cfg.FontDir,
		"--package-path", filepath.Join(work, "packages"), "--package-cache-path", filepath.Join(work, "package-cache"),
		"--jobs", "2", "--creation-timestamp", "1786000000",
		filepath.Join(root, "main.typ"), filepath.Join(root, "out.pdf")}
	if !slices.Equal(typst, want) {
		t.Errorf("typst arguments =\n %q\nwant\n %q", typst, want)
	}

	// Windows reports no Unix permission bits.
	readOnly, dirMode, fileMode := "0500", "0700", "0600"
	if runtime.GOOS == "windows" {
		readOnly, dirMode, fileMode = "0555", "0777", "0666"
	}
	wantPaths := []string{
		"package-cache true " + readOnly,
		"packages true " + readOnly,
		"root true " + dirMode,
		"root/data.json false " + fileMode + ` {"kind":"resume"}`,
		"root/main.typ false " + fileMode + " = Fictional",
		"root/theme.json false " + fileMode + ` {"theme_version":1}`,
	}
	if runtime.GOOS == "windows" {
		for i, p := range wantPaths {
			wantPaths[i] = strings.Replace(p, "true 0555", "true 0777", 1)
		}
	}
	if !slices.Equal(paths, wantPaths) {
		t.Errorf("work folder =\n %q\nwant\n %q", paths, wantPaths)
	}

	if runtime.GOOS == "linux" {
		wantEnv := []string{"GOGC=off", "GOMAXPROCS=1", "GOMEMLIMIT=off", "PATH=" + os.Getenv("PATH")}
		if !slices.Equal(env, wantEnv) {
			t.Errorf("helper environment = %q, want %q", env, wantEnv)
		}
	} else if !slices.Contains(env, "GOGC=off") || len(env) < 5 {
		t.Errorf("helper environment = %q, want the inherited one with the Go settings", env)
	}
}

func TestRenderSVGAcceptsExactlyTheSizeCap(t *testing.T) {
	pages, err := renderSVG(t, fake(t, "svg-cap"), input())
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(pages))
	}
	if total := len(pages[0]) + len(pages[1]); total != domain.MaxArtifactBytes {
		t.Errorf("pages total %d bytes, want the cap %d", total, domain.MaxArtifactBytes)
	}
}

func TestRenderSVGOverCapBeforeReading(t *testing.T) {
	// The second mode makes page 1 unreadable, so reading any file before the size check fails
	// with an internal error instead of output_too_large.
	for _, mode := range []string{"svg-over-cap", "svg-over-cap-unreadable"} {
		t.Run(mode, func(t *testing.T) {
			pages, err := renderSVG(t, fake(t, mode), input())
			assertCategory(t, err, domain.RenderOutputTooLarge)
			if pages != nil {
				t.Errorf("returned %d pages with a failure", len(pages))
			}
		})
	}
}

func TestRenderSVGWithGlobCharactersInTempRoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tmp[render]")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	pages, err := New(fake(t, "svg-pages")).RenderSVG(context.Background(), input())
	assertEmpty(t, dir)
	if err != nil || len(pages) != 3 {
		t.Fatalf("RenderSVG = %d pages, %v; want 3 pages", len(pages), err)
	}
}

func TestRenderSVGCompilesPagesInNumericOrder(t *testing.T) {
	pages, err := renderSVG(t, fake(t, "svg-pages"), input())
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, page := range []int{1, 2, 10} {
		want = append(want, fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg">page %d — résumé</svg>`, page))
	}
	if !slices.Equal(pages, want) {
		t.Errorf("pages = %q, want %q", pages, want)
	}
}

func TestRenderSVGCompileArgumentsAndWorkFolder(t *testing.T) {
	cfg := fake(t, "record")
	cfg.Timeout = 5 * time.Second
	pages, err := renderSVG(t, cfg, input())
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("got %d pages, want 1", len(pages))
	}
	var args, env, paths []string
	for line := range strings.Lines(pages[0]) {
		kind, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch kind {
		case "arg":
			args = append(args, rest)
		case "env":
			env = append(env, rest)
		case "path":
			paths = append(paths, rest)
		}
	}

	split := slices.Index(args, "--")
	if split < 0 {
		t.Fatalf("no -- in %q", args)
	}
	wantHelper := []string{"--memory-bytes", strconv.Itoa(512 << 20), "--cpu-seconds", "12",
		"--file-bytes", strconv.Itoa(20 << 20), "--proxy", "http://127.0.0.1:9", "--request-id", "req-1"}
	if !slices.Equal(args[:split], wantHelper) {
		t.Errorf("helper flags = %q, want %q", args[:split], wantHelper)
	}
	typst := args[split+1:]
	root := typst[slices.Index(typst, "--root")+1]
	work := filepath.Dir(root)
	want := []string{"compile", "--format", "svg", "--root", root, "--ignore-system-fonts", "--font-path", cfg.FontDir,
		"--package-path", filepath.Join(work, "packages"), "--package-cache-path", filepath.Join(work, "package-cache"),
		"--jobs", "2", filepath.Join(root, "main.typ"), filepath.Join(root, "page-{p}.svg")}
	if !slices.Equal(typst, want) {
		t.Errorf("typst arguments =\n %q\nwant\n %q", typst, want)
	}

	// Windows reports no Unix permission bits.
	readOnly, dirMode, fileMode := "0500", "0700", "0600"
	if runtime.GOOS == "windows" {
		readOnly, dirMode, fileMode = "0555", "0777", "0666"
	}
	wantPaths := []string{
		"package-cache true " + readOnly,
		"packages true " + readOnly,
		"root true " + dirMode,
		"root/data.json false " + fileMode + ` {"kind":"resume"}`,
		"root/main.typ false " + fileMode + " = Fictional",
		"root/theme.json false " + fileMode + ` {"theme_version":1}`,
	}
	if runtime.GOOS == "windows" {
		for i, p := range wantPaths {
			wantPaths[i] = strings.Replace(p, "true 0555", "true 0777", 1)
		}
	}
	if !slices.Equal(paths, wantPaths) {
		t.Errorf("work folder =\n %q\nwant\n %q", paths, wantPaths)
	}

	if runtime.GOOS == "linux" {
		wantEnv := []string{"GOGC=off", "GOMAXPROCS=1", "GOMEMLIMIT=off", "PATH=" + os.Getenv("PATH")}
		if !slices.Equal(env, wantEnv) {
			t.Errorf("helper environment = %q, want %q", env, wantEnv)
		}
	} else if !slices.Contains(env, "GOGC=off") || len(env) < 5 {
		t.Errorf("helper environment = %q, want the inherited one with the Go settings", env)
	}
}

func TestRenderSVGFailuresRemoveTheWorkFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  string
		check func(*testing.T, error)
	}{
		"template error": {"template-error", func(t *testing.T, err error) {
			assertCategory(t, err, domain.RenderTemplateError)
		}},
		"no pages":             {"no-output", assertInternal},
		"unexpected page file": {"svg-bad-name", assertInternal},
	} {
		t.Run(name, func(t *testing.T) {
			pages, err := renderSVG(t, fake(t, tc.mode), input())
			if pages != nil {
				t.Errorf("returned %d pages with a failure", len(pages))
			}
			tc.check(t, err)
		})
	}
}

func TestSlowSVGRenderTimesOut(t *testing.T) {
	cfg := fake(t, "hang")
	cfg.Timeout = 200 * time.Millisecond
	started := time.Now()
	pages, err := renderSVG(t, cfg, input())
	assertCategory(t, err, domain.RenderTimeout)
	if pages != nil {
		t.Errorf("returned %d pages with a failure", len(pages))
	}
	if waited := time.Since(started); waited > 15*time.Second {
		t.Errorf("returned after %s", waited)
	}
}

func waitForRenderStart(t *testing.T, tempDir string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		entries, err := os.ReadDir(tempDir)
		if err == nil {
			for _, entry := range entries {
				if _, err := os.Stat(filepath.Join(tempDir, entry.Name(), "root", "started")); err == nil {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake helper did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A caller that cancels while Typst compiles gets its own context error and the work folder goes.
func TestCancelledSVGCallerGetsItsContextError(t *testing.T) {
	dir := tempRoot(t)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan struct {
		pages []string
		err   error
	}, 1)
	go func() {
		pages, err := New(fake(t, "hang-started")).RenderSVG(ctx, input())
		result <- struct {
			pages []string
			err   error
		}{pages, err}
	}()
	waitForRenderStart(t, dir)
	cancel()
	select {
	case got := <-result:
		if !errors.Is(got.err, context.Canceled) || !errors.Is(got.err, ctx.Err()) {
			t.Errorf("err = %v, want the caller's context.Canceled", got.err)
		}
		assertInternal(t, got.err)
		if got.pages != nil {
			t.Errorf("returned %d pages with a failure", len(got.pages))
		}
	case <-time.After(15 * time.Second):
		t.Fatal("cancelled RenderSVG did not return")
	}
	assertEmpty(t, dir)
}

func TestToolchainReportsTheVersion(t *testing.T) {
	got, err := New(fake(t, "version")).Toolchain(context.Background())
	if err != nil || got.TypstVersion != "0.15.1" || len(got.FontFingerprint) != 64 {
		t.Errorf("toolchain = %+v, %v", got, err)
	}
	_, err = New(fake(t, "no-typst")).Toolchain(context.Background())
	assertCategory(t, err, domain.RenderMissingBinary)
}

func fontDirectoryNamed(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Some.ttf"), []byte(name), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func recordedFontPaths(t *testing.T, out []byte) []string {
	t.Helper()
	var args []string
	for line := range strings.Lines(string(out)) {
		if rest, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "arg "); ok {
			args = append(args, rest)
		}
	}
	var paths []string
	for i, arg := range args {
		if arg == "--font-path" && i+1 < len(args) {
			paths = append(paths, args[i+1])
		}
	}
	return paths
}

func TestCompilePassesCustomFontPathWhenPresent(t *testing.T) {
	parent := t.TempDir()
	cfg := fake(t, "record")
	cfg.FontDir = fontDirectoryNamed(t, parent, "bundled")
	cfg.CustomFontDir = fontDirectoryNamed(t, parent, "custom")
	out, err := render(t, cfg, input())
	if err != nil {
		t.Fatal(err)
	}
	custom, err := filepath.EvalSymlinks(cfg.CustomFontDir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := recordedFontPaths(t, out), []string{cfg.FontDir, custom}; !slices.Equal(got, want) {
		t.Errorf("--font-path values = %q, want %q", got, want)
	}
}

func TestCompileOmitsAbsentCustomFontPaths(t *testing.T) {
	nonFont := t.TempDir()
	if err := os.WriteFile(filepath.Join(nonFont, "LICENSE.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, custom := range map[string]string{
		"unset":         "",
		"missing":       filepath.Join(t.TempDir(), "missing"),
		"empty":         t.TempDir(),
		"no font files": nonFont,
	} {
		t.Run(name, func(t *testing.T) {
			cfg := fake(t, "record")
			cfg.FontDir = fontDirectory(t)
			cfg.CustomFontDir = custom
			out, err := render(t, cfg, input())
			if err != nil {
				t.Fatal(err)
			}
			if got := recordedFontPaths(t, out); !slices.Equal(got, []string{cfg.FontDir}) {
				t.Errorf("--font-path values = %q, want only %q", got, cfg.FontDir)
			}
		})
	}
}

func TestFontsMergesSortsAndCachesDiscoveredFamilies(t *testing.T) {
	parent := t.TempDir()
	cfg := fake(t, "fonts")
	cfg.FontDir = fontDirectoryNamed(t, parent, "bundled")
	custom := fontDirectoryNamed(t, parent, "custom")
	cfg.CustomFontDir = custom

	r := New(cfg)
	want := []domain.FontFamily{
		{Family: "Alpha Serif", Source: domain.FontBundled},
		{Family: "Custom Display", Source: domain.FontCustom},
		{Family: "Shared Family", Source: domain.FontBundled},
		{Family: "Zeta Sans", Source: domain.FontBundled},
	}
	got, err := r.Fonts(context.Background())
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Fonts = %+v, %v; want %+v", got, err, want)
	}

	// Cached: removing the custom fonts does not change this renderer's answer.
	if err := os.Remove(filepath.Join(custom, "Some.ttf")); err != nil {
		t.Fatal(err)
	}
	if again, err := r.Fonts(context.Background()); err != nil || !slices.Equal(again, want) {
		t.Errorf("cached Fonts = %+v, %v; want %+v", again, err, want)
	}

	// A fresh renderer sees no custom fonts, so the colliding family stays bundled once.
	wantBundled := []domain.FontFamily{
		{Family: "Alpha Serif", Source: domain.FontBundled},
		{Family: "Shared Family", Source: domain.FontBundled},
		{Family: "Zeta Sans", Source: domain.FontBundled},
	}
	if got, err := New(cfg).Fonts(context.Background()); err != nil || !slices.Equal(got, wantBundled) {
		t.Errorf("Fonts without custom fonts = %+v, %v; want %+v", got, err, wantBundled)
	}
}

func TestFontsReportsDiscoveryFailuresWithoutCachingThem(t *testing.T) {
	parent := t.TempDir()
	for name, mode := range map[string]string{"bundled failure": "fonts-error", "custom failure": "fonts-custom-error"} {
		t.Run(name, func(t *testing.T) {
			cfg := fake(t, mode)
			cfg.FontDir = fontDirectoryNamed(t, parent, name+"-bundled")
			if mode == "fonts-custom-error" {
				cfg.CustomFontDir = fontDirectoryNamed(t, parent, "custom")
			}
			r := New(cfg)
			for range 2 { // a failure is not cached
				if _, err := r.Fonts(context.Background()); err == nil {
					t.Error("Fonts succeeded, want an error")
				}
			}
		})
	}

	t.Run("missing bundled fonts", func(t *testing.T) {
		cfg := fake(t, "fonts")
		cfg.FontDir = filepath.Join(t.TempDir(), "missing")
		if _, err := New(cfg).Fonts(context.Background()); err == nil {
			t.Error("Fonts succeeded without bundled fonts")
		}
	})
}

func countFontFiles(t *testing.T, dir, pattern string) int {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	return len(matches)
}

func waitFontFiles(t *testing.T, dir, pattern string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for countFontFiles(t, dir, pattern) < want {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d %s in %s", want, pattern, dir)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFontsCoalescesConcurrentDiscoveries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mode    string
		wantErr bool
	}{
		{"success", "fonts-gate", false},
		{"failure", "fonts-gate-error", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fake(t, tc.mode)
			cfg.FontDir = fontDirectoryNamed(t, t.TempDir(), "bundled")
			r := New(cfg)

			leader := make(chan error, 1)
			go func() {
				_, err := r.Fonts(context.Background())
				leader <- err
			}()
			waitFontFiles(t, cfg.FontDir, "started-*", 1)

			const callers = 5
			start := make(chan struct{})
			results := make([][]domain.FontFamily, callers)
			errs := make([]error, callers)
			var wg sync.WaitGroup
			wg.Add(callers)
			for i := range callers {
				go func() {
					defer wg.Done()
					<-start
					results[i], errs[i] = r.Fonts(context.Background())
				}()
			}
			close(start)
			time.Sleep(150 * time.Millisecond)
			if got := countFontFiles(t, cfg.FontDir, "started-*"); got != 1 {
				t.Fatalf("started %d discoveries while one was in flight, want 1", got)
			}
			if err := os.WriteFile(filepath.Join(cfg.FontDir, "release"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := <-leader; (err != nil) != tc.wantErr {
				t.Fatalf("leader error = %v, want error %v", err, tc.wantErr)
			}
			wg.Wait()
			if got := countFontFiles(t, cfg.FontDir, "started-*"); got != 1 {
				t.Errorf("started %d discoveries, want 1", got)
			}
			if tc.wantErr {
				for i, err := range errs {
					if err == nil {
						t.Errorf("caller %d error = nil, want the shared discovery error", i)
					}
				}
				if _, err := r.Fonts(context.Background()); err == nil {
					t.Error("a later call succeeded, want a fresh failed attempt")
				}
				if got := countFontFiles(t, cfg.FontDir, "started-*"); got != 2 {
					t.Errorf("retry started %d extra discoveries, want 1 more", got-1)
				}
				return
			}
			want := []domain.FontFamily{
				{Family: "Gate Sans", Source: domain.FontBundled},
				{Family: "Gate Serif", Source: domain.FontBundled},
			}
			for i := range callers {
				if errs[i] != nil || !slices.Equal(results[i], want) {
					t.Errorf("caller %d = %+v, %v; want %+v", i, results[i], errs[i], want)
				}
			}
		})
	}
}

func TestFontsWaiterStopsWhenItsContextIsCancelled(t *testing.T) {
	cfg := fake(t, "fonts-gate")
	cfg.FontDir = fontDirectoryNamed(t, t.TempDir(), "bundled")
	r := New(cfg)
	leader := make(chan error, 1)
	go func() {
		_, err := r.Fonts(context.Background())
		leader <- err
	}()
	waitFontFiles(t, cfg.FontDir, "started-*", 1)

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	waiter := make(chan error, 1)
	go func() {
		close(started)
		_, err := r.Fonts(ctx)
		waiter <- err
	}()
	<-started
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-waiter:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("waiting Fonts error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled waiter did not return")
	}
	if err := os.WriteFile(filepath.Join(cfg.FontDir, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-leader; err != nil {
		t.Errorf("leader Fonts error = %v", err)
	}
}

// Typst silently falls back to other fonts, and the first export is stored for good.
func TestNoFontsNoRender(t *testing.T) {
	for _, dir := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		cfg := fake(t, "noisy-success")
		cfg.FontDir = dir
		_, err := render(t, cfg, input())
		assertInternal(t, err)
	}
}

// ---- Real compiles through the real helper ----

const contracts = "../../../../docs/contracts/fixtures/template-data.v1/"

// realConfig skips without the pinned tools, except where CHITRAGUPTA_REQUIRE_TYPST=1 makes that a failure.
func realConfig(t *testing.T) Config {
	t.Helper()
	fonts := os.Getenv("BUNDLED_FONTS_DIR")
	if fonts == "" {
		fonts = "../../../../build/.cache/fonts"
	}
	fonts, err := filepath.Abs(fonts)
	if err != nil {
		t.Fatal(err)
	}
	missing := func(format string, args ...any) {
		if os.Getenv("CHITRAGUPTA_REQUIRE_TYPST") == "1" {
			t.Fatalf("CHITRAGUPTA_REQUIRE_TYPST=1 but "+format, args...)
		}
		t.Skipf("skipping: "+format, args...)
	}
	if _, err := exec.LookPath("typst"); err != nil {
		missing("Typst is not on PATH: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fonts, "source-sans-3")); err != nil {
		missing("the bundled fonts are not in %s", fonts)
	}
	cfg := Config{
		HelperPath:  helperPath,
		FontDir:     fonts,
		Timeout:     30 * time.Second, // the race build and a loaded runner are slow
		MemoryBytes: DefaultMemoryBytes,
		Proxy:       DefaultProxy,
	}
	got, err := New(cfg).Toolchain(context.Background())
	if err != nil {
		t.Fatalf("Typst does not run in the sandbox: %v", err)
	}
	if got.TypstVersion != "0.15.1" {
		missing("found Typst %s, need 0.15.1", got.TypstVersion)
	}
	return cfg
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func classicInput(t *testing.T, data string) domain.RenderInput {
	t.Helper()
	templates := "../../../templates/resume-classic/"
	return domain.RenderInput{
		Source:    read(t, templates+"main.typ"),
		Data:      read(t, data),
		Theme:     read(t, templates+"theme.json"),
		CreatedAt: time.Unix(1_786_000_000, 0),
	}
}

func TestSavedResumeCompilesReproducibly(t *testing.T) {
	cfg := realConfig(t)
	in := classicInput(t, contracts+"data.json")
	first, err := render(t, cfg, in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(first, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", first[:min(len(first), 16)])
	}
	time.Sleep(1100 * time.Millisecond) // an ignored timestamp must not match by landing in the same second
	second, err := render(t, cfg, in)
	if err != nil || !bytes.Equal(first, second) {
		t.Errorf("the second compile differs (%d and %d bytes, %v)", len(first), len(second), err)
	}
	in.CreatedAt = in.CreatedAt.Add(time.Hour)
	later, err := render(t, cfg, in)
	if err != nil || bytes.Equal(first, later) {
		t.Errorf("the revision time has no effect on the PDF (%v)", err)
	}
}

func TestThreePageResumeCompilesToOrderedSVGs(t *testing.T) {
	cfg := realConfig(t)
	pages, err := renderSVG(t, cfg, classicInput(t, "testdata/three-page.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Fatalf("got %d SVG pages, want 3", len(pages))
	}
	for i, page := range pages {
		t.Logf("page %d: %d bytes, prefix %q", i+1, len(page), page[:min(len(page), 60)])
		if !utf8.ValidString(page) {
			t.Errorf("page %d is not valid UTF-8", i+1)
		}
		if !strings.HasPrefix(page, "<svg ") || !strings.HasSuffix(page, "</svg>") {
			t.Errorf("page %d is not an SVG document: %q...", i+1, page[:min(len(page), 60)])
		}
	}
}

func TestLargerFixturesFitTheDefaultLimits(t *testing.T) {
	cfg := realConfig(t)
	for _, name := range []string{"all-types.json", "two-page.json"} {
		t.Run(name, func(t *testing.T) {
			if _, err := render(t, cfg, classicInput(t, "../../../templates/testdata/"+name)); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestBadTemplatesAreTemplateErrors(t *testing.T) {
	cfg := realConfig(t)
	for _, name := range []string{"invalid.typ", "preview-import.typ", "multiline-panic.typ"} {
		t.Run(name, func(t *testing.T) {
			in := input()
			in.Source = read(t, "testdata/"+name)
			_, err := render(t, cfg, in)
			assertCategory(t, err, domain.RenderTemplateError)
		})
	}
}

func TestRealToolchain(t *testing.T) {
	got, err := New(realConfig(t)).Toolchain(context.Background())
	if err != nil || got.TypstVersion != "0.15.1" {
		t.Errorf("toolchain = %+v, %v", got, err)
	}
}

func utf16BE(s string) []byte {
	b := make([]byte, 0, 2*len(s))
	for _, r := range s {
		b = append(b, byte(r>>8), byte(r))
	}
	return b
}

// writeRenamedFont copies a font with its family name replaced by a fictional one of equal length,
// keeping every font table the same size.
func writeRenamedFont(t *testing.T, src, dst, oldFamily, newFamily string) {
	t.Helper()
	if len(oldFamily) != len(newFamily) {
		t.Fatalf("family names %q and %q must have equal length", oldFamily, newFamily)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	old, replacement := utf16BE(oldFamily), utf16BE(newFamily)
	replaced := 0
	for i := 0; i+len(old) <= len(data); {
		if bytes.Equal(data[i:i+len(old)], old) {
			copy(data[i:i+len(old)], replacement)
			i += len(old)
			replaced++
			continue
		}
		i++
	}
	if replaced == 0 {
		t.Fatalf("font %s does not name %q", src, oldFamily)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func copyFontFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func legacyFontFingerprint(dir string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	var names []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains(fontExtensions, strings.ToLower(filepath.Ext(path))) {
			return err
		}
		rel, err := filepath.Rel(root, path)
		names = append(names, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		return "", err
	}
	slices.Sort(names)
	list := sha256.New()
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(list, "%s\x00%x\n", name, sha256.Sum256(data))
	}
	return hex.EncodeToString(list.Sum(nil)), nil
}

func TestRealFontsListsBundledFamiliesOnly(t *testing.T) {
	got, err := New(realConfig(t)).Fonts(context.Background())
	want := []domain.FontFamily{
		{Family: "IBM Plex Serif", Source: domain.FontBundled},
		{Family: "Inter", Source: domain.FontBundled},
		{Family: "Lato", Source: domain.FontBundled},
		{Family: "Source Sans 3", Source: domain.FontBundled},
		{Family: "Source Serif 4", Source: domain.FontBundled},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Fonts = %+v, %v; want %+v", got, err, want)
	}
}

func TestRealFontsIncludesCustomFontsAndKeepsBundledOnCollision(t *testing.T) {
	cfg := realConfig(t)
	custom := t.TempDir()
	writeRenamedFont(t,
		filepath.Join(cfg.FontDir, "source-sans-3", "SourceSans3-Regular.ttf"),
		filepath.Join(custom, "ZephyrSans3-Regular.ttf"), "Source Sans 3", "Zephyr Sans 3")
	copyFontFile(t, filepath.Join(cfg.FontDir, "lato", "Lato-Regular.ttf"), filepath.Join(custom, "Lato-Regular.ttf"))

	baseToolchain, err := New(cfg).Toolchain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.FontFamily{
		{Family: "IBM Plex Serif", Source: domain.FontBundled},
		{Family: "Inter", Source: domain.FontBundled},
		{Family: "Lato", Source: domain.FontBundled},
		{Family: "Source Sans 3", Source: domain.FontBundled},
		{Family: "Source Serif 4", Source: domain.FontBundled},
		{Family: "Zephyr Sans 3", Source: domain.FontCustom},
	}
	for _, tc := range []struct {
		name    string
		symlink bool
	}{{"direct directory", false}, {"symlink", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := custom
			if tc.symlink {
				link := filepath.Join(t.TempDir(), "custom-fonts")
				if err := os.Symlink(custom, link); err != nil {
					t.Fatalf("creating a directory symlink: %v", err)
				}
				dir = link
			}
			withCustom := cfg
			withCustom.CustomFontDir = dir
			r := New(withCustom)
			got, err := r.Fonts(context.Background())
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("Fonts = %+v, %v; want %+v", got, err, want)
			}
			toolchain, err := r.Toolchain(context.Background())
			if err != nil || toolchain.FontFingerprint == baseToolchain.FontFingerprint {
				t.Errorf("fingerprint = %q, %v; want a change from bundled-only %q",
					toolchain.FontFingerprint, err, baseToolchain.FontFingerprint)
			}
		})
	}
}

func TestRealBundledFingerprintStaysByteIdenticalWithoutCustomFonts(t *testing.T) {
	cfg := realConfig(t)
	want, err := New(cfg).Toolchain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := legacyFontFingerprint(cfg.FontDir)
	if err != nil {
		t.Fatal(err)
	}
	if want.FontFingerprint != legacy {
		t.Errorf("bundled-only fingerprint = %s, want pre-Phase 11 hash %s", want.FontFingerprint, legacy)
	}
	nonFont := t.TempDir()
	if err := os.WriteFile(filepath.Join(nonFont, "LICENSE.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, custom := range map[string]string{
		"missing":  filepath.Join(t.TempDir(), "missing"),
		"empty":    t.TempDir(),
		"non-font": nonFont,
	} {
		t.Run(name, func(t *testing.T) {
			withCustom := cfg
			withCustom.CustomFontDir = custom
			got, err := New(withCustom).Toolchain(context.Background())
			if err != nil || got.FontFingerprint != want.FontFingerprint {
				t.Errorf("fingerprint = %q, %v; want %q", got.FontFingerprint, err, want.FontFingerprint)
			}
		})
	}
}
