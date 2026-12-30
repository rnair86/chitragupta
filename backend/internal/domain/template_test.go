package domain

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

const validTheme = `{
  "theme_version": 1,
  "page": { "paper": "us-letter", "margins_mm": { "top": 15, "right": 16, "bottom": 15, "left": 16 } },
  "fonts": { "body": "Source Sans 3", "heading": "Source Sans 3", "size_pt": 10.5 },
  "colors": { "text": "#1a1a1a", "accent": "#1f4e79" },
  "layout": { "company_grouping": false }
}`

func TestCanonicalThemeIgnoresFormatting(t *testing.T) {
	got, err := CanonicalTheme([]byte(validTheme))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"theme_version":1,"page":{"paper":"us-letter","margins_mm":{"top":15,"right":16,"bottom":15,"left":16}},` +
		`"fonts":{"body":"Source Sans 3","heading":"Source Sans 3","size_pt":10.5},` +
		`"colors":{"text":"#1a1a1a","accent":"#1f4e79"},"layout":{"company_grouping":false}}`
	if got != want {
		t.Errorf("canonical theme = %s\nwant %s", got, want)
	}
	again, err := CanonicalTheme([]byte(got))
	if err != nil || again != got {
		t.Errorf("canonical form is not stable: %s, %v", again, err)
	}
}

func TestCanonicalThemeRejectsThemesOutsideTheContract(t *testing.T) {
	replace := func(old, new string) string {
		t.Helper()
		if !strings.Contains(validTheme, old) {
			t.Fatalf("fixture has no %q", old)
		}
		return strings.Replace(validTheme, old, new, 1)
	}
	cases := map[string]string{
		"not json":            `{`,
		"not an object":       `[]`,
		"two values":          validTheme + `{}`,
		"version 2":           replace(`"theme_version": 1`, `"theme_version": 2`),
		"missing version":     replace(`"theme_version": 1,`, ``),
		"unknown key":         replace(`"theme_version": 1,`, `"theme_version": 1, "extra": 1,`),
		"key in other case":   replace(`"layout"`, `"Layout"`),
		"duplicate key":       replace(`"theme_version": 1,`, `"theme_version": 1, "theme_version": 1,`),
		"unknown paper":       replace(`"us-letter"`, `"legal"`),
		"missing margin":      replace(`"top": 15, `, ``),
		"null margin":         replace(`"top": 15`, `"top": null`),
		"margin too small":    replace(`"top": 15`, `"top": 4.9`),
		"margin too large":    replace(`"left": 16`, `"left": 40.1`),
		"size too small":      replace(`"size_pt": 10.5`, `"size_pt": 7.9`),
		"size too large":      replace(`"size_pt": 10.5`, `"size_pt": 14.1`),
		"size as string":      replace(`"size_pt": 10.5`, `"size_pt": "10.5"`),
		"font not bundled":    replace(`"body": "Source Sans 3"`, `"body": "Comic Sans MS"`),
		"font in other case":  replace(`"heading": "Source Sans 3"`, `"heading": "source sans 3"`),
		"uppercase color":     replace(`"#1f4e79"`, `"#1F4E79"`),
		"short color":         replace(`"#1a1a1a"`, `"#111"`),
		"color with newline":  replace(`"#1a1a1a"`, `"#1a1a1a\n"`),
		"missing grouping":    replace(`"company_grouping": false`, ``),
		"grouping as integer": replace(`"company_grouping": false`, `"company_grouping": 0`),
		"missing colors":      replace(`"colors": { "text": "#1a1a1a", "accent": "#1f4e79" },`, ``),
	}
	for name, theme := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := CanonicalTheme([]byte(theme)); !errors.Is(err, ErrInvalidInput) {
				t.Errorf("CanonicalTheme = %q, %v, want ErrInvalidInput", got, err)
			}
		})
	}
}

// The families are a constant kept beside build/fonts.lock (template-data.v1 section 3.2).
func TestBundledFontFamiliesMatchTheFontLock(t *testing.T) {
	lock, err := os.ReadFile("../../../build/fonts.lock")
	if err != nil {
		t.Fatal(err)
	}
	// The lock names files; each family owns one folder.
	folders := map[string]string{
		"Inter": "inter", "IBM Plex Serif": "ibm-plex-serif", "Lato": "lato",
		"Source Sans 3": "source-sans-3", "Source Serif 4": "source-serif-4",
	}
	var locked []string
	for line := range strings.Lines(string(lock)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		folder, _, _ := strings.Cut(fields[1], "/")
		if !slices.Contains(locked, folder) {
			locked = append(locked, folder)
		}
	}
	var want []string
	for _, family := range BundledFontFamilies {
		folder, ok := folders[family]
		if !ok {
			t.Fatalf("no folder known for family %q", family)
		}
		want = append(want, folder)
	}
	slices.Sort(locked)
	slices.Sort(want)
	if !slices.Equal(locked, want) {
		t.Errorf("fonts.lock folders = %v, families cover %v", locked, want)
	}
}

func TestThemeFontFamiliesReadsBodyAndHeading(t *testing.T) {
	theme := strings.Replace(validTheme, `"heading": "Source Sans 3"`, `"heading": "Lato"`, 1)
	body, heading, err := ThemeFontFamilies([]byte(theme))
	if err != nil || body != "Source Sans 3" || heading != "Lato" {
		t.Errorf("ThemeFontFamilies = %q, %q, %v", body, heading, err)
	}
}

func TestThemeFontFamiliesRejectsThemesWithoutBothFonts(t *testing.T) {
	replace := func(old, new string) string {
		t.Helper()
		if !strings.Contains(validTheme, old) {
			t.Fatalf("fixture has no %q", old)
		}
		return strings.Replace(validTheme, old, new, 1)
	}
	cases := map[string]string{
		"not json":        `{`,
		"not an object":   `[]`,
		"missing fonts":   `{"theme_version":1}`,
		"null fonts":      replace(`"fonts": { "body": "Source Sans 3", "heading": "Source Sans 3", "size_pt": 10.5 }`, `"fonts": null`),
		"missing body":    replace(`"body": "Source Sans 3", `, ``),
		"null heading":    replace(`"heading": "Source Sans 3"`, `"heading": null`),
		"empty heading":   replace(`"heading": "Source Sans 3"`, `"heading": ""`),
		"number as body":  replace(`"body": "Source Sans 3"`, `"body": 3`),
		"missing heading": replace(`, "heading": "Source Sans 3"`, ``),
	}
	for name, theme := range cases {
		t.Run(name, func(t *testing.T) {
			body, heading, err := ThemeFontFamilies([]byte(theme))
			if err == nil || body != "" || heading != "" || errors.Is(err, ErrInvalidInput) {
				t.Errorf("ThemeFontFamilies = %q, %q, %v; want an error that is not invalid input", body, heading, err)
			}
		})
	}
}

func TestMergeThemeRefusesUnreadableJSON(t *testing.T) {
	for label, pair := range map[string][2]string{
		"default theme": {`{`, `{}`},
		"overrides":     {validTheme, `[]`},
	} {
		if got, err := MergeThemeWithFonts(pair[0], pair[1], BundledFontFamilies, true); err == nil || got != "" {
			t.Errorf("%s: MergeTheme = %q, %v; want a failure", label, got, err)
		}
	}
}

func TestMergeThemeRefusesAResultWithoutItsSections(t *testing.T) {
	for _, overrides := range []string{`{"page":null}`, `{"fonts":null}`, `{"page":{"paper":null}}`} {
		got, err := MergeThemeWithFonts(validTheme, overrides, BundledFontFamilies, true)
		if !errors.Is(err, ErrInvalidInput) || got != "" {
			t.Errorf("MergeTheme(%s) = %q, %v; want invalid input", overrides, got, err)
		}
	}
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var de *Error
	if !errors.Is(err, ErrInvalidInput) || !errors.As(err, &de) || len(de.Details) != 1 || de.Details[0].Field != field {
		t.Errorf("err = %v, want invalid_input on %q", err, field)
	}
}

func TestValidatePartialThemeAcceptsAnySubset(t *testing.T) {
	for raw, want := range map[string]string{
		`{}`: `{}`,
		`{ "colors": { "accent": "#000000" }, "fonts": { "body": "Newsreader" } }`:                    `{"fonts":{"body":"Newsreader"},"colors":{"accent":"#000000"}}`,
		`{"page":{"paper":"a4","margins_mm":{"top":5,"left":40}},"layout":{"company_grouping":true}}`: `{"page":{"paper":"a4","margins_mm":{"top":5,"left":40}},"layout":{"company_grouping":true}}`,
	} {
		if got, err := ValidatePartialTheme([]byte(raw)); err != nil || got != want {
			t.Errorf("ValidatePartialTheme(%s) = %s, %v; want %s", raw, got, err, want)
		}
	}
}

func TestValidatePartialThemeNamesTheBadKey(t *testing.T) {
	for raw, field := range map[string]string{
		`[]`:                                     "theme_overrides",
		`null`:                                   "theme_overrides",
		`{"theme_version":1}`:                    "theme_overrides.theme_version",
		`{"extra":1}`:                            "theme_overrides.extra",
		`{"page":{"bogus":1}}`:                   "theme_overrides.page.bogus",
		`{"page":null}`:                          "theme_overrides.page",
		`{"page":{"paper":"a5"}}`:                "theme_overrides.page.paper",
		`{"page":{"margins_mm":{"top":4.9}}}`:    "theme_overrides.page.margins_mm.top",
		`{"page":{"margins_mm":{"right":"10"}}}`: "theme_overrides.page.margins_mm.right",
		`{"fonts":{"size_pt":15}}`:               "theme_overrides.fonts.size_pt",
		`{"fonts":{"heading":""}}`:               "theme_overrides.fonts.heading",
		`{"colors":{"accent":"#ABCDEF"}}`:        "theme_overrides.colors.accent",
		`{"layout":{"company_grouping":"yes"}}`:  "theme_overrides.layout.company_grouping",
	} {
		t.Run(raw, func(t *testing.T) {
			got, err := ValidatePartialTheme([]byte(raw))
			if got != "" {
				t.Errorf("got %s", got)
			}
			wantField(t, err, field)
		})
	}
}

func TestMergeThemeWithFontsAllowsInstalledCustomFonts(t *testing.T) {
	fonts := []string{"Newsreader", "Source Sans 3"}
	got, err := MergeThemeWithFonts(validTheme, `{"fonts":{"body":"Newsreader"}}`, fonts, true)
	if err != nil || !strings.Contains(got, `"body":"Newsreader","heading":"Source Sans 3"`) {
		t.Fatalf("merged = %s, %v", got, err)
	}

	_, err = MergeThemeWithFonts(validTheme, `{"fonts":{"heading":"Gone"}}`, fonts, true)
	wantField(t, err, "theme_overrides.fonts.heading")
	_, err = MergeThemeWithFonts(validTheme, `{"fonts":{"heading":"Gone"}}`, fonts, false)
	wantField(t, err, "theme.fonts.heading")
	// The template default is inherited even when this request supplied other overrides.
	_, err = MergeThemeWithFonts(validTheme, `{"fonts":{"heading":"Newsreader"}}`, []string{"Newsreader"}, true)
	wantField(t, err, "theme.fonts.body")
	var de *Error
	if errors.As(err, &de); de.Details[0].Message != `font family "Source Sans 3" is not available` {
		t.Errorf("message = %q", de.Details[0].Message)
	}

	_, err = MergeThemeWithFonts(validTheme, `{"colors":{"accent":"red"}}`, fonts, false)
	wantField(t, err, "theme_overrides")
}

func TestValidateThemeFontsChecksAFrozenTheme(t *testing.T) {
	if err := ValidateThemeFonts(validTheme, []string{"Source Sans 3"}, nil); err != nil {
		t.Error(err)
	}
	wantField(t, ValidateThemeFonts(validTheme, []string{"Inter"}, nil), "theme.fonts.body")
}

func TestValidatePartialThemeBoundsFontNamesInRunes(t *testing.T) {
	name := func(runes int) []byte {
		return []byte(`{"fonts":{"body":"` + strings.Repeat("\u00e9", runes) + `"}}`)
	}
	if _, err := ValidatePartialTheme(name(100)); err != nil {
		t.Errorf("100 runes: %v", err)
	}
	_, err := ValidatePartialTheme(name(101))
	wantField(t, err, "theme_overrides.fonts.body")
}
