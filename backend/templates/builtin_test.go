// This file is one of the two approved direct Typst calls (design §7.3).
package templates_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
		content, err := os.ReadFile(filepath.Join(fontDir, filepath.FromSlash(fields[1])))
		if err != nil {
			return toolchain{}, fmt.Errorf("bundled font %s is missing from %s (run build/fetch.sh fonts): %w", fields[1], fontDir, err)
		}
		if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != fields[0] {
			return toolchain{}, fmt.Errorf("bundled font %s in %s does not match the lock (run build/fetch.sh fonts)", fields[1], fontDir)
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
	if err := os.WriteFile(lock, []byte("# comment\n"+fmt.Sprintf("%x", sha256.Sum256([]byte("font")))+"  lato/Lato-Regular.ttf  https://example.com/x\n"), 0o600); err != nil {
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
	check("damaged font", found, pinned, "bundled font lato/Lato-Regular.ttf in "+dir+" does not match the lock")
	if err := os.WriteFile(filepath.Join(dir, "lato", "Lato-Regular.ttf"), []byte("font"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := findToolchain(found, pinned, dir, lock); err != nil {
		t.Errorf("complete toolchain: %v", err)
	}
}

func builtinByKey(t *testing.T, key string) domain.BuiltinTemplate {
	t.Helper()
	builtins := templates.Builtins()
	if len(builtins) != 2 {
		t.Fatalf("%d built-ins, want 2", len(builtins))
	}
	for _, b := range builtins {
		if b.Key == key {
			return b
		}
	}
	t.Fatalf("built-in %q not found", key)
	return domain.BuiltinTemplate{}
}

func classic(t *testing.T) domain.BuiltinTemplate {
	t.Helper()
	return builtinByKey(t, domain.BuiltinResumeKey)
}

func coverLetterClassic(t *testing.T) domain.BuiltinTemplate {
	t.Helper()
	return builtinByKey(t, domain.BuiltinCoverLetterKey)
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func loadSchema(t *testing.T, schemaFile string) *jsonschema.Schema {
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
	return &schema
}

func validate(t *testing.T, schemaFile string, document []byte) {
	t.Helper()
	schema := loadSchema(t, schemaFile)
	resolved, err := schema.Resolve(&jsonschema.ResolveOptions{
		Loader: func(u *url.URL) (*jsonschema.Schema, error) {
			name := filepath.Base(u.Path)
			return loadSchema(t, name), nil
		},
	})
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

// newRoot lays out the compile root of template-data.v1 section 1 for resume-classic.
func newRoot(t *testing.T, data, theme []byte) compileRoot {
	t.Helper()
	return newTemplateRoot(t, classic(t).Source, data, theme)
}

func newTemplateRoot(t *testing.T, source, data, theme []byte) compileRoot {
	t.Helper()
	r := compileRoot{tools: requireToolchain(t), dir: t.TempDir()}
	for name, content := range map[string][]byte{"main.typ": source, "data.json": data, "theme.json": theme} {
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
		"Data Engineer": "Mar 2022 – Present · 4 yrs 6 mos",
		"Data Analyst":  "Jun 2019 – Feb 2022 · 2 yrs 9 mos",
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
	if got := find(t, entries, "Lead"); !strings.HasSuffix(got, "Jan 2024 – Present · 2 yrs 8 mos") {
		t.Errorf("current role = %q", got)
	}
	if got := find(t, entries, "Engineer II"); !strings.HasSuffix(got, "May 2022 – Dec 2023 · 1 yr 8 mos") {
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
	for _, prefix := range []string{"English" + hostile + " (Native)", "French", "Hiking" + hostile} {
		find(t, entries, prefix)
	}
	values := newRoot(t, readFile(t, "testdata/all-types.json"), classic(t).DefaultTheme).texts(t, "par")
	if !slices.Contains(values, "Alpine") {
		t.Errorf("interest keywords are missing from %q", values)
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

// texts returns the plain text of every element of one kind, e.g. "par".
func (r compileRoot) texts(t *testing.T, selector string) []string {
	t.Helper()
	var elements []any
	if err := json.Unmarshal(r.run(t, "eval", "query("+selector+")", "--in", "main.typ"), &elements); err != nil {
		t.Fatalf("decoding the query result: %v", err)
	}
	var texts []string
	for _, el := range elements {
		texts = append(texts, plainText(el))
	}
	return texts
}

// edited returns the contract fixture with one change applied to its data.
func edited(t *testing.T, change func(data map[string]any)) []byte {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal(readFile(t, contracts+"fixtures/template-data.v1/data.json"), &data); err != nil {
		t.Fatal(err)
	}
	change(data)
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func object(v any, path ...any) map[string]any {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			v = v.(map[string]any)[key]
		case int:
			v = v.([]any)[key]
		}
	}
	return v.(map[string]any)
}

func TestClassicOmitsSummariesOfCompactEntries(t *testing.T) {
	r := newRoot(t, readFile(t, "testdata/all-types.json"), classic(t).DefaultTheme)
	if all := strings.Join(r.texts(t, "par"), "\n"); strings.Contains(all, "Hidden summary") {
		t.Error("a compact entry printed its summary")
	}
}

func TestClassicDurations(t *testing.T) {
	theme := classic(t).DefaultTheme
	for name, c := range map[string]struct {
		start, end, want string
	}{
		"days within one month":             {"2024-01-01", "2024-01-28", "Jan 2024 · 1 mo"},
		"one year":                          {"2023-01", "2023-12", "Jan 2023 – Dec 2023 · 1 yr"},
		"year precision":                    {"2019", "2021", "2019 – 2021"},
		"start after the revision":          {"2027-01", "", "Jan 2027 – Present"},
		"start later in the revision month": {"2026-08-31", "", "Aug 2026 – Present"},
		"ends before it starts":             {"2024-01-31", "2024-01-01", "Jan 2024"},
		"coarser end of the same month":     {"2024-01-31", "2024-01", "Jan 2024 · 1 mo"},
	} {
		t.Run(name, func(t *testing.T) {
			data := edited(t, func(data map[string]any) {
				fields := object(data, "sections", 0, "entries", 0, "fields")
				fields["startDate"] = c.start
				if c.end != "" {
					fields["endDate"] = c.end
				}
			})
			got := find(t, headings(newRoot(t, data, theme).blocks(t), 2), "Data Engineer")
			if !strings.HasSuffix(got, c.want) || strings.Count(got, "·") != strings.Count(c.want, "·") {
				t.Errorf("heading %q, want it to end with %q", got, c.want)
			}
		})
	}
}

func TestClassicLabelsFullTimeRoles(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		object(data, "sections", 0, "entries", 0, "fields")["employment_type"] = "full_time"
	})
	r := newRoot(t, data, classic(t).DefaultTheme)
	if all := strings.Join(r.texts(t, "par"), "\n"); !strings.Contains(all, "Full-time") {
		t.Errorf("no Full-time label in %q", all)
	}
}

func TestClassicPrintsAnUnknownTypeGenerically(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		section := object(data, "sections", 0)
		section["entry_type"] = "patent"
		entry := object(section, "entries", 0)
		entry["display_style"] = "full"
		entry["fields"] = map[string]any{"title": "Widget", "number": "US123", "kind": "Widget",
			"tags": []any{"alpha", "beta"}, "empty": []any{}, "nothing": nil}
		entry["highlights"] = []any{"Granted."}
		section["entries"] = []any{entry}
	})
	r := newRoot(t, data, classic(t).DefaultTheme)
	blocks := r.blocks(t)
	find(t, headings(blocks, 2), "Widget")
	if !slices.Contains(items(blocks), "Granted.") {
		t.Errorf("highlights = %q", items(blocks))
	}
	all := r.texts(t, "par")
	for _, want := range []string{"US123", "Widget", "alpha, beta"} {
		if !slices.Contains(all, want) {
			t.Errorf("field value %q is missing from %q", want, all)
		}
	}
}

func TestClassicIgnoresUnknownKeys(t *testing.T) {
	render := func(data, theme []byte) []byte {
		r := newRoot(t, data, theme)
		r.run(t, "compile", "main.typ", "out.pdf")
		return readFile(t, filepath.Join(r.dir, "out.pdf"))
	}
	added := edited(t, func(data map[string]any) {
		data["added_later"] = "x"
		object(data, "sections", 0, "entries", 0, "fields")["added_later"] = "x"
	})
	theme := classic(t).DefaultTheme
	changed := bytes.Replace(theme, []byte("{"), []byte(`{"added_later": 1,`), 1)
	if !bytes.Equal(render(added, changed), render(edited(t, func(map[string]any) {}), theme)) {
		t.Error("an unknown key changed the rendered resume")
	}
}

func TestClassicGroupsOnlyConsecutiveRoles(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		section := object(data, "sections", 0)
		var entries []any
		for _, role := range [][2]string{{"First", "Acme"}, {"Second", "Other Co"}, {"Third", "Acme"}} {
			var copied map[string]any
			raw, _ := json.Marshal(object(section, "entries", 0))
			if err := json.Unmarshal(raw, &copied); err != nil {
				t.Fatal(err)
			}
			object(copied, "fields")["position"], object(copied, "fields")["name"] = role[0], role[1]
			entries = append(entries, copied)
		}
		section["entries"] = entries
	})
	theme := bytes.Replace(classic(t).DefaultTheme, []byte(`"company_grouping": false`), []byte(`"company_grouping": true`), 1)
	blocks := newRoot(t, data, theme).blocks(t)
	for _, prefix := range []string{"First, Acme", "Second, Other Co", "Third, Acme"} {
		find(t, headings(blocks, 2), prefix)
	}
}

// A token with no break opportunity must wrap inside the margins, wherever user text can appear.
func TestClassicKeepsUnbrokenTextInsideThePage(t *testing.T) {
	long := strings.Repeat("W", 150)
	data := edited(t, func(data map[string]any) {
		basics := object(data, "basics")
		basics["name"], basics["headline"], basics["summary"] = long, long, long
		basics["links"] = []any{map[string]any{"label": long, "url": "https://example.com"}}
		work := object(data, "sections", 0)
		work["title"] = long
		entry := object(work, "entries", 0)
		object(entry, "fields")["position"], object(entry, "fields")["location"] = long, long
		entry["highlights"] = []any{long}
		skill := object(data, "sections", 1, "entries", 0, "fields")
		skill["name"], skill["keywords"] = long, []any{long}
	})
	// The default side margins are 16 mm, about 45 points.
	assertRightMarginClear(t, newRoot(t, data, classic(t).DefaultTheme), 43)
}

// narrowTheme is the tightest layout the theme schema allows with 40 mm side margins: A4 and 14 pt text.
func narrowTheme(t *testing.T, headingFont string) []byte {
	t.Helper()
	var theme map[string]any
	if err := json.Unmarshal(classic(t).DefaultTheme, &theme); err != nil {
		t.Fatal(err)
	}
	object(theme, "page")["paper"] = "a4"
	margins := object(theme, "page", "margins_mm")
	margins["left"], margins["right"] = 40, 40
	fonts := object(theme, "fonts")
	fonts["size_pt"], fonts["heading"] = 14, headingFont
	encoded, err := json.Marshal(theme)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, "template-data.v1.theme.schema.json", encoded)
	return encoded
}

// A name too short to look suspicious can still be wider than a narrow page with large text.
func TestClassicKeepsAShortWideNameInsideThePage(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		object(data, "basics")["name"] = strings.Repeat("W", 15)
	})
	// 40 mm is about 113 points.
	assertRightMarginClear(t, newRoot(t, data, narrowTheme(t, "Inter")), 111)
}

func TestClassicKeepsGluedWordsInsideThePage(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		glued := strings.Repeat("Platform\u00a0", 20)
		object(data, "basics")["name"], object(data, "basics")["summary"] = glued, glued
	})
	assertRightMarginClear(t, newRoot(t, data, classic(t).DefaultTheme), 43)
}

// A wide skill name leaves its values only half the row, so their tokens must wrap to that width.
func TestClassicKeepsSkillValuesInsideTheirColumn(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		section := object(data, "sections", 1)
		entry, err := json.Marshal(object(section, "entries", 0))
		if err != nil {
			t.Fatal(err)
		}
		var entries []any
		for n := 8; n <= 24; n++ {
			var copied map[string]any
			if err := json.Unmarshal(entry, &copied); err != nil {
				t.Fatal(err)
			}
			object(copied, "fields")["name"] = strings.Repeat("W", 40)
			object(copied, "fields")["keywords"] = []any{strings.Repeat("W", n) + "a"}
			entries = append(entries, copied)
		}
		section["entries"] = entries
	})
	assertRightMarginClear(t, newRoot(t, data, narrowTheme(t, "Source Sans 3")), 111)
}

// The dates take their own column, so a long title must wrap before it reaches them.
func TestClassicKeepsTitlesOutOfTheDateColumn(t *testing.T) {
	// datesArea renders the first role and crops the right end of its first line.
	datesArea := func(t *testing.T, position string) []uint32 {
		data := edited(t, func(data map[string]any) {
			section := object(data, "sections", 0)
			entry := object(section, "entries", 0)
			entry["display_style"] = "compact"
			fields := object(entry, "fields")
			fields["position"], fields["name"] = position, "A"
			section["entries"] = []any{entry}
		})
		r := newRoot(t, data, narrowTheme(t, "Inter"))
		var y string
		out := r.run(t, "eval", "query(heading.where(level: 2)).first().location().position().y", "--in", "main.typ")
		if err := json.Unmarshal(out, &y); err != nil {
			t.Fatalf("decoding the heading position %s: %v", out, err)
		}
		top, err := strconv.ParseFloat(strings.TrimSuffix(y, "pt"), 64)
		if err != nil {
			t.Fatal(err)
		}
		r.run(t, "compile", "main.typ", "page-{p}.png", "--ppi", "72")
		img, err := png.Decode(bytes.NewReader(readFile(t, filepath.Join(r.dir, "page-1.png"))))
		if err != nil {
			t.Fatal(err)
		}
		// The text ends at the 40 mm right margin, about 482 points; these dates start near 263.
		var pixels []uint32
		for x := 265; x < 482; x++ {
			for row := int(top); row < int(top)+14; row++ {
				red, _, _, _ := img.At(x, row).RGBA()
				pixels = append(pixels, red)
			}
		}
		return pixels
	}
	want := datesArea(t, "A")
	for n := 9; n <= 16; n++ {
		if !slices.Equal(datesArea(t, strings.Repeat("W", n)), want) {
			t.Errorf("a title of %d Ws runs into the dates", n)
		}
	}
	// Text pasted with non-breaking spaces is one unbreakable run.
	for _, title := range []string{
		"Chief\u00a0Information\u00a0Security\u00a0Officer (CISO)",
		"Senior\u202fSoftware\u202fDevelopment\u202fEngineer",
	} {
		if !slices.Equal(datesArea(t, title), want) {
			t.Errorf("title %q runs into the dates", title)
		}
	}
}

// manyProjects returns the fixture with one section of n projects, numbered in every value.
func manyProjects(t *testing.T, n int) []byte {
	return edited(t, func(data map[string]any) {
		var entries []any
		for i := range n {
			entries = append(entries, map[string]any{
				"display_style": "full", "is_featured": false, "highlights": []any{}, "custom": map[string]any{},
				"fields": map[string]any{
					"name": fmt.Sprintf("Project %02d", i), "status": "active", "category": nil, "url": nil,
					"description": fmt.Sprintf("Description %02d", i), "keywords": []any{fmt.Sprintf("Keyword %02d", i)},
					"startDate": "2024", "endDate": nil,
				},
			})
		}
		data["sections"] = []any{map[string]any{"slug": "projects", "title": "Projects", "entry_type": "project", "entries": entries}}
	})
}

// A short entry moves to the next page whole, never leaving its title or last line behind.
func TestClassicKeepsAShortEntryOnOnePage(t *testing.T) {
	data := manyProjects(t, 40)
	validate(t, "template-data.v1.data.schema.json", data)
	for _, lead := range []int{0, 1, 2, 3} {
		// Each summary line shifts where the page break falls.
		shifted := bytes.Replace(data, []byte(`"summary":"`), []byte(`"summary":"`+strings.Repeat(`Lead\n`, lead)), 1)
		r := newRoot(t, shifted, classic(t).DefaultTheme)
		var elements [][]any
		out := r.run(t, "eval", "query(selector(heading.where(level: 2)).or(par)).map(it => (it.body, it.location().page()))", "--in", "main.typ")
		if err := json.Unmarshal(out, &elements); err != nil {
			t.Fatalf("decoding the query result: %v", err)
		}
		pages := map[string]map[float64]bool{}
		for _, el := range elements {
			text := plainText(el[0])
			for i := range 40 {
				number := fmt.Sprintf("%02d", i)
				for _, prefix := range []string{"Project ", "Description ", "Keyword "} {
					if strings.HasPrefix(text, prefix+number) {
						if pages[number] == nil {
							pages[number] = map[float64]bool{}
						}
						pages[number][el[1].(float64)] = true
					}
				}
			}
		}
		if len(pages) != 40 {
			t.Fatalf("found %d of 40 projects", len(pages))
		}
		for number, on := range pages {
			if len(on) != 1 {
				t.Errorf("lead %d: project %s is split across pages %v", lead, number, on)
			}
		}
	}
}

// An entry taller than a page still has to break.
func TestClassicBreaksATallEntry(t *testing.T) {
	data := edited(t, func(data map[string]any) {
		entry := object(data, "sections", 0, "entries", 0)
		entry["display_style"] = "full"
		object(entry, "fields")["summary"] = strings.Repeat("A paragraph of a very long summary.\n\n", 80)
	})
	r := newRoot(t, data, classic(t).DefaultTheme)
	r.run(t, "compile", "main.typ", "page-{p}.png", "--ppi", "72")
	pages, err := filepath.Glob(filepath.Join(r.dir, "page-*.png"))
	if err != nil || len(pages) < 2 {
		t.Fatalf("%d pages, want at least 2 (%v)", len(pages), err)
	}
	for _, page := range pages {
		img, err := png.Decode(bytes.NewReader(readFile(t, page)))
		if err != nil {
			t.Fatal(err)
		}
		// The bottom margin is 15 mm, about 42 points.
		bounds := img.Bounds()
		for y := bounds.Max.Y - 40; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				if red, g, b, _ := img.At(x, y).RGBA(); red != 0xffff || g != 0xffff || b != 0xffff {
					t.Fatalf("%s has ink in the bottom margin at %d,%d", filepath.Base(page), x, y)
				}
			}
		}
	}
}

func TestClassicLaysOutATwoPageResume(t *testing.T) {
	data := readFile(t, "testdata/two-page.json")
	validate(t, "template-data.v1.data.schema.json", data)
	r := newRoot(t, data, classic(t).DefaultTheme)
	assertRightMarginClear(t, r, 43)
	if pages, err := filepath.Glob(filepath.Join(r.dir, "page-*.png")); err != nil || len(pages) != 2 {
		t.Errorf("%d pages, want 2 (%v)", len(pages), err)
	}
}

// assertRightMarginClear renders at 72 ppi, where a pixel is a point, and expects no ink in the margin.
func assertRightMarginClear(t *testing.T, r compileRoot, margin int) {
	t.Helper()
	r.run(t, "compile", "main.typ", "page-{p}.png", "--ppi", "72")
	pages, err := filepath.Glob(filepath.Join(r.dir, "page-*.png"))
	if err != nil || len(pages) == 0 {
		t.Fatalf("no rendered pages: %v", err)
	}
	for _, page := range pages {
		img, err := png.Decode(bytes.NewReader(readFile(t, page)))
		if err != nil {
			t.Fatal(err)
		}
		bounds := img.Bounds()
		for x := bounds.Max.X - margin; x < bounds.Max.X; x++ {
			for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
					t.Fatalf("%s has ink in the right margin at %d,%d", filepath.Base(page), x, y)
				}
			}
		}
	}
}

func TestCoverLetterClassicBuiltinMatchesTheContract(t *testing.T) {
	b := coverLetterClassic(t)
	if b.Key != domain.BuiltinCoverLetterKey || b.Kind != domain.DocumentCoverLetter || b.Name != "Classic" {
		t.Errorf("built-in = %q %q %q", b.Key, b.Kind, b.Name)
	}
	validate(t, "template-data.v1.theme.schema.json", b.DefaultTheme)
	got, err := domain.CanonicalTheme(b.DefaultTheme)
	if err != nil {
		t.Fatal(err)
	}
	want, err := domain.CanonicalTheme(readFile(t, contracts+"fixtures/template-data.v1/cover-letter-theme.json"))
	if err != nil || got != want {
		t.Errorf("default theme = %s\nwant the contract fixture %s (%v)", got, want, err)
	}
	validate(t, "template-data.v1.cover-letter.data.schema.json", readFile(t, contracts+"fixtures/template-data.v1/cover-letter-data.json"))

	source := string(b.Source)
	for _, banned := range []string{`\beval\(`, `\bread\(`, `\bimage\(`, `\bplugin\(`, `#import\b`, `#include\b`} {
		if regexp.MustCompile(banned).MatchString(source) {
			t.Errorf("cover-letter template source matches %s", banned)
		}
	}
	var loads []string
	for _, m := range regexp.MustCompile(`json\(([^)]*)\)`).FindAllStringSubmatch(source, -1) {
		loads = append(loads, m[1])
	}
	if !slices.Equal(loads, []string{`"data.json"`, `"theme.json"`}) {
		t.Errorf("json() calls = %v", loads)
	}
	for _, family := range domain.BundledFontFamilies {
		if strings.Contains(source, `"`+family+`"`) {
			t.Errorf("cover-letter template source names the font %q", family)
		}
	}
}

func (r compileRoot) compileSVG(t *testing.T) [][]byte {
	t.Helper()
	r.run(t, "compile", "main.typ", "page-{p}.svg")
	matches, err := filepath.Glob(filepath.Join(r.dir, "page-*.svg"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no SVG pages produced: %v", err)
	}
	slices.Sort(matches)
	pages := make([][]byte, 0, len(matches))
	for _, p := range matches {
		b := readFile(t, p)
		if !bytes.Contains(b, []byte("<svg")) {
			t.Fatalf("%s is not an SVG", filepath.Base(p))
		}
		pages = append(pages, b)
	}
	return pages
}

func (r compileRoot) allText(t *testing.T) string {
	t.Helper()
	out := r.run(t, "eval", `query(selector.or(par, list, enum))`, "--in", "main.typ")
	var elements []any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decoding query result: %v", err)
	}
	var b strings.Builder
	for _, el := range elements {
		b.WriteString(plainText(el))
		b.WriteByte('\n')
	}
	return b.String()
}

func TestCoverLetterClassicCompilesTheContractFixture(t *testing.T) {
	b := coverLetterClassic(t)
	data := readFile(t, contracts+"fixtures/template-data.v1/cover-letter-data.json")
	theme := readFile(t, contracts+"fixtures/template-data.v1/cover-letter-theme.json")

	r := newTemplateRoot(t, b.Source, data, theme)
	r.compile(t)
	r.compileSVG(t)
	// Default right margin is 22 mm (~62 pt).
	assertRightMarginClear(t, r, 60)

	rendered := r.allText(t)
	for _, want := range []string{
		"Jordan Example",
		"jordan@example.com",
		"+1 555 0100",
		"100 Main St",
		"Springfield, IL 62701",
		"2026-04-15",
		"José García",
		"VP, Engineering & Platform",
		"Platform Engineering, Suite #400",
		"200 Market St, Chicago, IL 60601",
		"Re: Senior C# / Go Data Engineer: https://acme.example/jobs#42",
		"Dear José García,",
		"“Streaming Platform”",
		"architecture notes",
		"jobs@acme.example",
		"C# and Go systems (ref #42, team@acme.example):",
		"deterministic",
		"snake_case_jobs",
		"Reliability under load across multi-region clusters.",
		"Mentorship and clear runbooks for on-call engineers.",
		"Sincerely,",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered cover letter is missing %q", want)
		}
	}

	// Verify inline link destinations, bold, and italic elements are emitted (template-data.v1 §2.4).
	linkOut := r.run(t, "eval", `query(link).map(it => it.dest)`, "--in", "main.typ")
	var dests []string
	if err := json.Unmarshal(linkOut, &dests); err != nil {
		t.Fatalf("decoding links: %v", err)
	}
	wantDests := []string{"https://acme.example/blog#streaming", "mailto:jobs@acme.example"}
	if !slices.Equal(dests, wantDests) {
		t.Errorf("link dests = %v, want %v", dests, wantDests)
	}
	if strongs := r.texts(t, "strong"); len(strongs) < 2 {
		t.Errorf("strong elements = %q, want at least 2", strongs)
	}
	if emphs := r.texts(t, "emph"); len(emphs) < 2 {
		t.Errorf("emph elements = %q, want at least 2", emphs)
	}
}

func TestCoverLetterClassicCompilesMinimalNullFrontMatter(t *testing.T) {
	b := coverLetterClassic(t)
	inRaw := readFile(t, contracts+"fixtures/cover-letter-content.v1/minimal.json")
	var content domain.CoverLetterContent
	if err := json.Unmarshal(inRaw, &content); err != nil {
		t.Fatal(err)
	}
	data, err := domain.CoverLetterTemplateData(content)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, "template-data.v1.cover-letter.data.schema.json", data)

	r := newTemplateRoot(t, b.Source, data, b.DefaultTheme)
	r.compile(t)
	r.compileSVG(t)

	rendered := r.allText(t)
	if !strings.Contains(rendered, "C# platform team at team@acme.example.") {
		t.Errorf("minimal cover letter text = %q", rendered)
	}
	if strings.Contains(rendered, "·") {
		t.Errorf("minimal cover letter left stray contact separator: %q", rendered)
	}
}

func TestCoverLetterClassicIgnoresCompanyGroupingAndUnknownKeys(t *testing.T) {
	b := coverLetterClassic(t)
	baseData := readFile(t, contracts+"fixtures/template-data.v1/cover-letter-data.json")
	baseTheme := b.DefaultTheme

	render := func(data, theme []byte) []byte {
		r := newTemplateRoot(t, b.Source, data, theme)
		r.run(t, "compile", "main.typ", "out.pdf")
		return readFile(t, filepath.Join(r.dir, "out.pdf"))
	}

	var modifiedData map[string]any
	if err := json.Unmarshal(baseData, &modifiedData); err != nil {
		t.Fatal(err)
	}
	modifiedData["added_later"] = "ignored"
	encodedData, err := json.Marshal(modifiedData)
	if err != nil {
		t.Fatal(err)
	}
	changedTheme := bytes.Replace(baseTheme, []byte(`"company_grouping": false`), []byte(`"company_grouping": true`), 1)
	changedTheme = bytes.Replace(changedTheme, []byte("{"), []byte(`{"added_later": 1,`), 1)

	if !bytes.Equal(render(encodedData, changedTheme), render(baseData, baseTheme)) {
		t.Error("company_grouping or unknown keys changed the rendered cover letter")
	}
}

func TestCoverLetterClassicCompilesEveryBundledFontAndPaper(t *testing.T) {
	b := coverLetterClassic(t)
	data := readFile(t, contracts+"fixtures/template-data.v1/cover-letter-data.json")
	theme := string(b.DefaultTheme)
	for _, family := range domain.BundledFontFamilies {
		t.Run(family, func(t *testing.T) {
			changed := strings.ReplaceAll(theme, "Source Serif 4", family)
			changed = strings.ReplaceAll(changed, "Source Sans 3", family)
			changed = strings.Replace(changed, "us-letter", "a4", 1)
			newTemplateRoot(t, b.Source, data, []byte(changed)).compile(t)
		})
	}
}

func TestCoverLetterClassicWrapsUnbrokenTokensAndHonorsEnumStart(t *testing.T) {
	b := coverLetterClassic(t)
	long := strings.Repeat("W", 120)
	// A token slightly narrower than full text-width (~487 pt) but wider than indented list/enum items.
	edge := strings.Repeat("W", 44)
	content := domain.CoverLetterContent{
		SchemaVersion: domain.CoverLetterSchemaVersion,
		Document:      domain.ContentDocument{Title: "Overflow and Enum Start"},
		Markdown:      "placeholder",
		FrontMatter: domain.CoverLetterFrontMatter{
			SenderName:       "Jordan" + hostile,
			SenderEmail:      "jordan@example.com",
			RecipientName:    "Alex" + hostile,
			RecipientAddress: "Line 1" + hostile + "\nLine 2" + hostile,
			Subject:          "Subject" + hostile,
			Salutation:       "Dear Alex" + hostile + ",",
			Closing:          "Best" + hostile + ",",
			Signature:        "Jordan" + hostile,
		},
		Blocks: []domain.CoverLetterBlock{
			{Type: "paragraph", Inlines: []domain.CoverLetterInline{{Type: "text", Text: long + " Body" + hostile}}},
			{Type: "bullet_list", Items: []domain.CoverLetterListItem{
				{Inlines: []domain.CoverLetterInline{{Type: "text", Text: edge}}},
				{Inlines: []domain.CoverLetterInline{{Type: "text", Text: long}}},
			}},
			{Type: "numbered_list", Start: 7, Items: []domain.CoverLetterListItem{
				{Inlines: []domain.CoverLetterInline{{Type: "text", Text: edge}}},
			}},
			{Type: "numbered_list", Start: 9999, Items: []domain.CoverLetterListItem{
				{Inlines: []domain.CoverLetterInline{{Type: "text", Text: edge}}},
			}},
		},
	}
	data, err := domain.CoverLetterTemplateData(content)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, "template-data.v1.cover-letter.data.schema.json", data)

	r := newTemplateRoot(t, b.Source, data, b.DefaultTheme)
	// Default right margin is 22 mm (~62 pt).
	assertRightMarginClear(t, r, 60)

	// Verify numbered_list start values are preserved in the laid-out document.
	out := r.run(t, "eval", `query(enum).map(it => it.start)`, "--in", "main.typ")
	var starts []int
	if err := json.Unmarshal(out, &starts); err != nil {
		t.Fatalf("decoding enum starts: %v", err)
	}
	if !slices.Equal(starts, []int{7, 9999}) {
		t.Errorf("enum starts = %v, want [7 9999]", starts)
	}

	// Verify hostile Typst syntax prints literally across front matter and body.
	rendered := r.allText(t)
	for _, want := range []string{
		"Jordan" + hostile,
		"Alex" + hostile,
		"Line 1" + hostile,
		"Line 2" + hostile,
		"Subject" + hostile,
		"Dear Alex" + hostile + ",",
		"Body" + hostile,
		"Best" + hostile + ",",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("hostile string %q missing from rendered cover letter", want)
		}
	}
}
