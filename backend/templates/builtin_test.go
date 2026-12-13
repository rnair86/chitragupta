// This file is one of the two approved direct Typst calls (design §7.3).
package templates_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

const (
	typstVersion = "typst 0.15.1 "
	contracts    = "../../docs/contracts/"
	fontLock     = "../../build/fonts.lock"
	// hostile is the tail every string in testdata/all-types.json that tests text-as-data carries.
	hostile = ` #panic("x") $y$ *b* _i_ @ref <label> \ ] [ ` + "`raw`" + ` = -- ~`
)

type toolchain struct{ typst, fonts string }

// findToolchain reports why the pinned compile cannot run.
func findToolchain(lookPath func(string) (string, error), version func(string) (string, error), fontDir, lockPath string) (toolchain, error) {
	typst, err := lookPath("typst")
	if err != nil {
		return toolchain{}, fmt.Errorf("typst is not on PATH: %w", err)
	}
	got, err := version(typst)
	if err != nil {
		return toolchain{}, fmt.Errorf("running %s --version: %w", typst, err)
	}
	if !strings.HasPrefix(got, typstVersion) {
		return toolchain{}, fmt.Errorf("found %q, need Typst 0.15.1", strings.TrimSpace(got))
	}
	lock, err := os.ReadFile(lockPath)
	if err != nil {
		return toolchain{}, fmt.Errorf("reading the font lock: %w", err)
	}
	for line := range strings.Lines(string(lock)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if _, err := os.Stat(filepath.Join(fontDir, filepath.FromSlash(fields[1]))); err != nil {
			return toolchain{}, fmt.Errorf("bundled font %s is missing from %s (run build/fetch.sh fonts): %w", fields[1], fontDir, err)
		}
	}
	return toolchain{typst: typst, fonts: fontDir}, nil
}

// requireToolchain skips without the pinned tools, except where CHITRAGUPTA_REQUIRE_TYPST=1 makes that a failure.
func requireToolchain(t *testing.T) toolchain {
	t.Helper()
	fontDir := os.Getenv("BUNDLED_FONTS_DIR")
	if fontDir == "" {
		fontDir = "../../build/.cache/fonts"
	}
	fontDir, err := filepath.Abs(fontDir)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := findToolchain(exec.LookPath, func(path string) (string, error) {
		out, err := exec.Command(path, "--version").Output()
		return string(out), err
	}, fontDir, fontLock)
	if err != nil {
		if os.Getenv("CHITRAGUPTA_REQUIRE_TYPST") == "1" {
			t.Fatalf("CHITRAGUPTA_REQUIRE_TYPST=1 but the built-in template cannot be compiled: %v", err)
		}
		t.Skipf("skipping the template compile: %v", err)
	}
	return tools
}

func TestFindToolchainSaysWhatIsMissing(t *testing.T) {
	found := func(string) (string, error) { return "typst", nil }
	pinned := func(string) (string, error) { return typstVersion + "(abc)\n", nil }
	dir := t.TempDir()
	lock := filepath.Join(dir, "fonts.lock")
	if err := os.WriteFile(lock, []byte("# comment\nabc  lato/Lato-Regular.ttf  https://example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(name string, lookPath, version func(string) (string, error), want string) {
		t.Helper()
		_, err := findToolchain(lookPath, version, dir, lock)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to mention %q", name, err, want)
		}
	}
	check("no typst", func(string) (string, error) { return "", exec.ErrNotFound }, pinned, "typst is not on PATH")
	check("other version", found, func(string) (string, error) { return "typst 0.14.2 (x)", nil }, "need Typst 0.15.1")
	check("broken binary", found, func(string) (string, error) { return "", errors.New("boom") }, "--version")
	check("no fonts", found, pinned, "bundled font lato/Lato-Regular.ttf is missing")

	if err := os.MkdirAll(filepath.Join(dir, "lato"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lato", "Lato-Regular.ttf"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := findToolchain(found, pinned, dir, lock); err != nil {
		t.Errorf("complete toolchain: %v", err)
	}
}

func classic(t *testing.T) domain.BuiltinTemplate {
	t.Helper()
	builtins := templates.Builtins()
	if len(builtins) != 1 {
		t.Fatalf("%d built-ins, want 1", len(builtins))
	}
	return builtins[0]
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validate(t *testing.T, schemaFile string, document []byte) {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(readFile(t, contracts+"schemas/"+schemaFile), &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "$id") // a bare file name, which the validator cannot use as a base URI
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(encoded, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(document, &value); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(value); err != nil {
		t.Errorf("not valid against %s: %v", schemaFile, err)
	}
}

func TestClassicBuiltinMatchesTheContract(t *testing.T) {
	b := classic(t)
	if b.Key != "resume-classic" || b.Kind != domain.DocumentResume || b.Name != "Classic" {
		t.Errorf("built-in = %q %q %q", b.Key, b.Kind, b.Name)
	}
	validate(t, "template-data.v1.theme.schema.json", b.DefaultTheme)
	got, err := domain.CanonicalTheme(b.DefaultTheme)
	if err != nil {
		t.Fatal(err)
	}
	want, err := domain.CanonicalTheme(readFile(t, contracts+"fixtures/template-data.v1/theme.json"))
	if err != nil || got != want {
		t.Errorf("default theme = %s\nwant the contract fixture %s (%v)", got, want, err)
	}
	validate(t, "template-data.v1.data.schema.json", readFile(t, "testdata/all-types.json"))
	validate(t, "template-data.v1.data.schema.json", readFile(t, contracts+"fixtures/template-data.v1/data.json"))

	// Templates read only the two JSON files and never turn data into code (template-data.v1 section 4).
	source := string(b.Source)
	for _, banned := range []string{`\beval\(`, `\bread\(`, `\bimage\(`, `\bplugin\(`, `#import\b`, `#include\b`} {
		if regexp.MustCompile(banned).MatchString(source) {
			t.Errorf("template source matches %s", banned)
		}
	}
	var loads []string
	for _, m := range regexp.MustCompile(`json\(([^)]*)\)`).FindAllStringSubmatch(source, -1) {
		loads = append(loads, m[1])
	}
	if !slices.Equal(loads, []string{`"data.json"`, `"theme.json"`}) {
		t.Errorf("json() calls = %v", loads)
	}
	// Every font comes from the theme.
	for _, family := range domain.BundledFontFamilies {
		if strings.Contains(source, `"`+family+`"`) {
			t.Errorf("template source names the font %q", family)
		}
	}
}

type compileRoot struct {
	tools toolchain
	dir   string
}

// newRoot lays out the compile root of template-data.v1 section 1.
func newRoot(t *testing.T, data, theme []byte) compileRoot {
	t.Helper()
	r := compileRoot{tools: requireToolchain(t), dir: t.TempDir()}
	for name, content := range map[string][]byte{"main.typ": classic(t).Source, "data.json": data, "theme.json": theme} {
		if err := os.WriteFile(filepath.Join(r.dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// run calls Typst with only the bundled fonts and no packages; any diagnostic, warnings included, fails the test.
func (r compileRoot) run(t *testing.T, args ...string) []byte {
	t.Helper()
	empty := filepath.Join(r.dir, "packages")
	args = append(args, "--root", r.dir, "--ignore-system-fonts", "--ignore-embedded-fonts", "--font-path", r.tools.fonts,
		"--package-path", empty, "--package-cache-path", empty, "--creation-timestamp", "1786000000")
	cmd := exec.Command(r.tools.typst, args...)
	cmd.Dir = r.dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stderr.Len() > 0 {
		t.Fatalf("typst %v: %v\n%s", args[0], err, stderr.String())
	}
	return stdout.Bytes()
}

func (r compileRoot) compile(t *testing.T) {
	t.Helper()
	r.run(t, "compile", "main.typ", "out.pdf")
	if pdf := readFile(t, filepath.Join(r.dir, "out.pdf")); !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("the compile did not produce a PDF")
	}
}

// block is a heading or a highlight list of the laid-out document, in reading order.
type block struct {
	level int // 0 for a list
	text  string
	items []string
}

func (r compileRoot) blocks(t *testing.T) []block {
	t.Helper()
	out := r.run(t, "eval", "query(selector(heading).or(list))", "--in", "main.typ")
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decoding the query result: %v", err)
	}
	var blocks []block
	for _, el := range elements {
		if el["func"] == "list" {
			b := block{}
			for _, child := range el["children"].([]any) {
				b.items = append(b.items, plainText(child))
			}
			blocks = append(blocks, b)
			continue
		}
		blocks = append(blocks, block{level: int(el["level"].(float64)), text: strings.TrimSpace(plainText(el["body"]))})
	}
	return blocks
}

func plainText(content any) string {
	el, ok := content.(map[string]any)
	if !ok {
		return ""
	}
	switch el["func"] {
	case "text":
		return el["text"].(string)
	case "space", "linebreak", "h":
		return " "
	}
	if children, ok := el["children"].([]any); ok {
		var b strings.Builder
		for _, child := range children {
			b.WriteString(plainText(child))
		}
		return b.String()
	}
	for _, key := range []string{"body", "child"} {
		if inner, ok := el[key]; ok {
			return plainText(inner)
		}
	}
	return ""
}

func headings(blocks []block, level int) []string {
	var out []string
	for _, b := range blocks {
		if b.level == level {
			out = append(out, b.text)
		}
	}
	return out
}

func items(blocks []block) []string {
	var out []string
	for _, b := range blocks {
		out = append(out, b.items...)
	}
	return out
}

func find(t *testing.T, texts []string, prefix string) string {
	t.Helper()
	for _, s := range texts {
		if strings.HasPrefix(s, prefix) {
			return s
		}
	}
	t.Errorf("no heading starts with %q in %q", prefix, texts)
	return ""
}

func TestBundledFontsAreTheFiveFamilies(t *testing.T) {
	tools := requireToolchain(t)
	out, err := exec.Command(tools.typst, "fonts", "--ignore-system-fonts", "--ignore-embedded-fonts", "--font-path", tools.fonts).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(out), "\r", "")), "\n")
	slices.Sort(got)
	if !slices.Equal(got, domain.BundledFontFamilies) {
		t.Errorf("fonts on the font path = %q, want %q", got, domain.BundledFontFamilies)
	}
}

func TestClassicCompilesTheContractFixture(t *testing.T) {
	r := newRoot(t, readFile(t, contracts+"fixtures/template-data.v1/data.json"), readFile(t, contracts+"fixtures/template-data.v1/theme.json"))
	r.compile(t)

	blocks := r.blocks(t)
	if got := headings(blocks, 1); !slices.Equal(got, []string{"Work", "Skills", "Education"}) {
		t.Errorf("section headings = %q", got)
	}
	entries := headings(blocks, 2)
	for prefix, date := range map[string]string{
		"Data Engineer": "Mar 2022 – Present",
		"Data Analyst":  "Jun 2019 – Feb 2022",
		"BSc":           "Sep 2015 – May 2019",
	} {
		if got := find(t, entries, prefix); !strings.HasSuffix(got, date) {
			t.Errorf("heading %q does not end with %q", got, date)
		}
	}
	want := []string{
		"Moved 40 telemetry feeds to a streaming pipeline with exactly-once delivery.",
		"Cut nightly batch time from 4 hours to 50 minutes.",
		"Mentored two junior engineers.",
	}
	if got := items(blocks); !slices.Equal(got, want) {
		t.Errorf("highlights = %q", got)
	}
}

func allTypes(t *testing.T, grouping bool) []block {
	t.Helper()
	theme := classic(t).DefaultTheme
	if grouping {
		changed := bytes.Replace(theme, []byte(`"company_grouping": false`), []byte(`"company_grouping": true`), 1)
		if bytes.Equal(changed, theme) {
			t.Fatal("default theme has no company_grouping: false")
		}
		theme = changed
	}
	r := newRoot(t, readFile(t, "testdata/all-types.json"), theme)
	r.compile(t)
	return r.blocks(t)
}

func TestClassicPrintsEveryEntryTypeAsData(t *testing.T) {
	blocks := allTypes(t, false)

	wantSections := []string{"Work" + hostile, "Education", "Projects", "Skills", "Certificates", "Awards",
		"Publications", "Volunteer", "Languages", "Interests", "Speaking", "Empty Section"}
	if got := headings(blocks, 1); !slices.Equal(got, wantSections) {
		t.Errorf("section headings = %q", got)
	}
	entries := headings(blocks, 2)
	// Each type's heading carries its text unchanged, markup characters included.
	for _, prefix := range []string{
		"Lead" + hostile + ", Northwind" + hostile,
		"Engineer II, Northwind" + hostile,
		"MSc, Computing, Example University" + hostile,
		"Atlas" + hostile,
		"Cloud" + hostile,
		"Prize" + hostile,
		"Paper" + hostile,
		"Mentor, Workshop" + hostile,
		"Keynote" + hostile,
	} {
		find(t, entries, prefix)
	}
	if got := find(t, entries, "Lead"); !strings.HasSuffix(got, "Jan 2024 – Present") {
		t.Errorf("current role = %q", got)
	}
	if got := find(t, entries, "Engineer II"); !strings.HasSuffix(got, "May 2022 – Dec 2023") {
		t.Errorf("day-precision start = %q", got)
	}
	if got := find(t, entries, "Cloud"); !strings.HasSuffix(got, "Mar 5, 2024") {
		t.Errorf("certificate date = %q", got)
	}
	if got := find(t, entries, "Intern,"); !strings.HasSuffix(got, "2019") || strings.Contains(got, "–") {
		t.Errorf("same start and end = %q, want one date", got)
	}

	highlights := items(blocks)
	for _, want := range []string{"Highlight one" + hostile, "Thesis highlight", "Project highlight", "Volunteer highlight", "Talk highlight"} {
		if !slices.Contains(highlights, want) {
			t.Errorf("highlight %q is missing from %q", want, highlights)
		}
	}
	// A compact entry keeps position, company and dates and drops the rest.
	find(t, entries, "Compact Role, Contoso")
	if slices.Contains(highlights, "Hidden highlight") {
		t.Error("a compact entry printed its highlights")
	}
}

func TestClassicGroupsRolesByCompanyWhenTheThemeAsks(t *testing.T) {
	blocks := allTypes(t, true)

	// Two consecutive roles at one company share a heading; each role moves one level down.
	companies := headings(blocks, 2)
	if got := find(t, companies, "Northwind"); got != "Northwind"+hostile {
		t.Errorf("company heading = %q", got)
	}
	find(t, companies, "Contoso")
	roles := headings(blocks, 3)
	for _, prefix := range []string{"Lead", "Engineer II", "Compact Role", "Intern"} {
		if got := find(t, roles, prefix); strings.Contains(got, "Northwind") || strings.Contains(got, "Contoso") {
			t.Errorf("grouped role %q repeats its company", got)
		}
	}
}

func TestClassicPrintsFeaturedSkillsFirst(t *testing.T) {
	r := newRoot(t, readFile(t, "testdata/all-types.json"), classic(t).DefaultTheme)
	lines := r.blocks(t)
	var skills []string
	in := false
	for _, b := range lines {
		if b.level == 1 {
			in = b.text == "Skills"
		} else if in && b.level == 2 {
			skills = append(skills, b.text)
		}
	}
	if len(skills) != 2 || !strings.HasPrefix(skills[0], "Featured group") || !strings.HasPrefix(skills[1], "Plain group") {
		t.Errorf("skill order = %q, want the featured group first", skills)
	}
}

func TestClassicCompilesEveryBundledFontAndPaper(t *testing.T) {
	data := readFile(t, "testdata/all-types.json")
	theme := string(classic(t).DefaultTheme)
	for _, family := range domain.BundledFontFamilies {
		t.Run(family, func(t *testing.T) {
			changed := strings.ReplaceAll(theme, "Source Sans 3", family)
			changed = strings.Replace(changed, "us-letter", "a4", 1)
			newRoot(t, data, []byte(changed)).compile(t)
		})
	}
}
