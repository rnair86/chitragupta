package typst

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// helperPath is the real helper, built once without the race detector (design 7.3).
var helperPath string

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == "fake-helper" {
		os.Exit(fakeHelper(os.Args[2], os.Args[3:]))
	}
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "typst-helper-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	helperPath = filepath.Join(dir, "helper.exe")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", helperPath, "../../sandbox/testhelper")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "building the test helper:", err)
		return 1
	}
	return m.Run()
}

// fakeHelper stands in for sandbox-exec, so the renderer's handling of each outcome can be tested
// without Typst. The last argument of a compile is the output file.
func fakeHelper(mode string, args []string) int {
	var out string
	if len(args) > 0 {
		out = args[len(args)-1]
	}
	write := func(size int) int {
		content := append([]byte("%PDF-"), make([]byte, size-5)...)
		if err := os.WriteFile(out, content, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		return 0
	}
	var root string
	for i, arg := range args {
		if arg == "--root" && i+1 < len(args) {
			root = args[i+1]
			break
		}
	}
	svgPath := func(page int) string {
		return strings.ReplaceAll(out, "{p}", strconv.Itoa(page))
	}
	writeSVGPages := func(sizes map[int]int) int {
		for page, size := range sizes {
			path := svgPath(page)
			if err := os.WriteFile(path, []byte("<svg>"), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 3
			}
			if err := os.Truncate(path, int64(size)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 3
			}
		}
		return 0
	}
	switch mode {
	case "version":
		fmt.Println("typst 0.15.1 (9dfd3a08)")
	case "no-typst":
		return 127
	case "template-error":
		fmt.Fprintln(os.Stderr, "error: unknown variable: Ada Example")
		return 1
	case "quoting-error":
		fmt.Fprintln(os.Stderr, "error: unknown variable\n1 │ memory allocation of 8 bytes failed")
		return 1
	case "long-diagnostic":
		fmt.Fprint(os.Stderr, "error: maximum function call depth exceeded\n", strings.Repeat("  help: in this call\n", 4000))
		return 1
	case "write-failure":
		fmt.Fprintln(os.Stderr, "error: failed to write PDF file (No space left on device (os error 28))")
		return 1
	case "silent-failure":
		return 1
	case "usage-error":
		fmt.Fprintln(os.Stderr, "error: unexpected argument")
		return 2
	case "alloc-failure":
		fmt.Fprintln(os.Stderr, "memory allocation of 6400000000 bytes failed")
		return 134
	case "noisy-success":
		for range 4000 {
			fmt.Fprintln(os.Stderr, "warning: unknown font family")
		}
		return write(10)
	case "cap":
		return write(domain.MaxArtifactBytes)
	case "over-cap":
		return write(domain.MaxArtifactBytes + 1)
	case "no-output":
	case "hang":
		time.Sleep(time.Minute)
	case "hang-started":
		if err := os.WriteFile(filepath.Join(root, "started"), nil, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		time.Sleep(time.Minute)
	case "svg-pages":
		for _, page := range []int{10, 2, 1} {
			path := svgPath(page)
			content := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg">page %d — résumé</svg>`, page)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 3
			}
		}
	case "svg-cap":
		return writeSVGPages(map[int]int{1: domain.MaxArtifactBytes / 2, 2: domain.MaxArtifactBytes / 2})
	case "svg-over-cap":
		return writeSVGPages(map[int]int{1: domain.MaxArtifactBytes/2 + 1, 2: domain.MaxArtifactBytes/2 + 1})
	case "svg-over-cap-unreadable":
		if err := os.Mkdir(svgPath(1), 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		path := svgPath(2)
		if err := os.WriteFile(path, []byte("<svg>"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		if err := os.Truncate(path, domain.MaxArtifactBytes+1); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
	case "svg-bad-name":
		if err := os.WriteFile(filepath.Join(filepath.Dir(out), "page-x.svg"), []byte("<svg/>"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
	case "record":
		if strings.Contains(out, "{p}") {
			out = strings.ReplaceAll(out, "{p}", "1")
		}
		return record(out, args)
	case "fonts":
		return fakeFonts(args, false)
	case "fonts-error":
		fmt.Fprintln(os.Stderr, "error: unknown font directory")
		return 1
	case "fonts-custom-error":
		return fakeFonts(args, true)
	case "fonts-gate":
		return fakeFontsGate(args, false)
	case "fonts-gate-error":
		return fakeFontsGate(args, true)
	default:
		return fakeSignal(mode)
	}
	return 0
}

// fakeFonts stands in for `typst fonts`, answering by the name of the directory it is given.
func fakeFonts(args []string, failCustom bool) int {
	if !slices.Contains(args, "fonts") || !slices.Contains(args, "--ignore-system-fonts") ||
		!slices.Contains(args, "--ignore-embedded-fonts") {
		fmt.Fprintln(os.Stderr, "error: unexpected fonts arguments")
		return 2
	}
	dir := ""
	for i, arg := range args {
		if arg == "--font-path" && i+1 < len(args) {
			dir = args[i+1]
		}
	}
	if failCustom && filepath.Base(dir) == "custom" {
		fmt.Fprintln(os.Stderr, "error: unreadable custom font directory")
		return 1
	}
	for _, family := range map[string][]string{
		"bundled": {"Zeta Sans", "Shared Family", "Alpha Serif"},
		"custom":  {"Custom Display", "Shared Family"},
	}[filepath.Base(dir)] {
		fmt.Println(family)
	}
	return 0
}

// fakeFontsGate records that it started and waits for a release file, so tests can observe
// whether concurrent callers started a second discovery while the first was in flight.
func fakeFontsGate(args []string, fail bool) int {
	if !slices.Contains(args, "fonts") || !slices.Contains(args, "--ignore-system-fonts") ||
		!slices.Contains(args, "--ignore-embedded-fonts") {
		fmt.Fprintln(os.Stderr, "error: unexpected fonts arguments")
		return 2
	}
	dir := ""
	for i, arg := range args {
		if arg == "--font-path" && i+1 < len(args) {
			dir = args[i+1]
		}
	}
	if dir == "" {
		fmt.Fprintln(os.Stderr, "error: no font path")
		return 2
	}
	marker, err := os.CreateTemp(dir, "started-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 3
	}
	marker.Close()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "error: timed out waiting for release")
			return 1
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fail {
		fmt.Fprintln(os.Stderr, "error: gated font discovery failure")
		return 1
	}
	fmt.Println("Gate Serif")
	fmt.Println("Gate Sans")
	return 0
}

// record writes what the renderer handed the helper into the output file.
func record(out string, args []string) int {
	var b strings.Builder
	b.WriteString("%PDF-\n")
	for _, a := range args {
		fmt.Fprintf(&b, "arg %s\n", a)
	}
	env := os.Environ()
	slices.Sort(env)
	for _, e := range env {
		fmt.Fprintf(&b, "env %s\n", e)
	}
	root := filepath.Dir(out)
	work := filepath.Dir(root)
	_ = filepath.WalkDir(work, func(path string, d os.DirEntry, err error) error {
		if err != nil || path == work {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(work, path)
		fmt.Fprintf(&b, "path %s %v %04o", filepath.ToSlash(rel), d.IsDir(), info.Mode().Perm())
		if !d.IsDir() {
			content, _ := os.ReadFile(path)
			fmt.Fprintf(&b, " %s", content)
		}
		b.WriteString("\n")
		return nil
	})
	if err := os.WriteFile(out, []byte(b.String()), 0o600); err != nil {
		return 3
	}
	return 0
}

// tempRoot sends the renderer's work folders to a folder of their own.
func tempRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	return dir
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("work folder left behind: %s", e.Name())
	}
}

func fontDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Some.ttf"), []byte("font"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fake(t *testing.T, mode string) Config {
	t.Helper()
	return Config{
		HelperPath:  os.Args[0],
		HelperArgs:  []string{"fake-helper", mode},
		FontDir:     fontDirectory(t),
		Timeout:     30 * time.Second,
		MemoryBytes: DefaultMemoryBytes,
		Proxy:       DefaultProxy,
	}
}

func input() domain.RenderInput {
	return domain.RenderInput{
		Source:    []byte("= Fictional"),
		Data:      []byte(`{"kind":"resume"}`),
		Theme:     []byte(`{"theme_version":1}`),
		CreatedAt: time.Unix(1_786_000_000, 987_000_000),
		RequestID: "req-1",
	}
}

func assertCategory(t *testing.T, err error, want domain.RenderCategory) {
	t.Helper()
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != domain.CodeRenderFailed || len(coded.Details) != 1 ||
		coded.Details[0].Category != string(want) {
		t.Errorf("err = %v, want render_failed %s", err, want)
	}
}

// assertInternal is for failures outside the five categories (render_document.v1 section 6).
func assertInternal(t *testing.T, err error) {
	t.Helper()
	var coded *domain.Error
	if err == nil || errors.As(err, &coded) {
		t.Errorf("err = %v, want an uncategorised error", err)
	}
}

func render(t *testing.T, cfg Config, in domain.RenderInput) ([]byte, error) {
	t.Helper()
	dir := tempRoot(t)
	pdf, err := New(cfg).RenderPDF(context.Background(), in)
	assertEmpty(t, dir)
	return pdf, err
}

func renderSVG(t *testing.T, cfg Config, in domain.RenderInput) ([]string, error) {
	t.Helper()
	dir := tempRoot(t)
	pages, err := New(cfg).RenderSVG(context.Background(), in)
	assertEmpty(t, dir)
	return pages, err
}
