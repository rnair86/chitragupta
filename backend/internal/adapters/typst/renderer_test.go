package typst

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

func TestToolchainReportsTheVersion(t *testing.T) {
	got, err := New(fake(t, "version")).Toolchain(context.Background())
	if err != nil || got.TypstVersion != "0.15.1" || len(got.FontFingerprint) != 64 {
		t.Errorf("toolchain = %+v, %v", got, err)
	}
	_, err = New(fake(t, "no-typst")).Toolchain(context.Background())
	assertCategory(t, err, domain.RenderMissingBinary)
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
