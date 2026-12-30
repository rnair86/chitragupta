package domain

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"unicode/utf8"
)

// BundledFontFamilies are the families build/fonts.lock ships. A built-in default theme may name
// only these (template-data.v1 section 3.2).
var BundledFontFamilies = []string{"IBM Plex Serif", "Inter", "Lato", "Source Sans 3", "Source Serif 4"}

// BuiltinTemplate is a template shipped in the binary, as the composition root hands it over.
type BuiltinTemplate struct {
	Key          string
	Kind         DocumentKind
	Name         string
	Source       []byte
	DefaultTheme []byte
}

// TemplateVisibility says who may pick a template.
type TemplateVisibility string

const (
	TemplatePrivate TemplateVisibility = "private"
	TemplateShared  TemplateVisibility = "shared"
)

// Template is the stable identity that versions hang off. Built-ins have a BuiltinKey and no owner.
type Template struct {
	ID          string
	BuiltinKey  string
	OwnerUserID string
	Kind        DocumentKind
	Name        string
	Visibility  TemplateVisibility
}

// TemplateVersion is one immutable version of a template's source and default theme.
type TemplateVersion struct {
	TemplateID       string
	Version          int
	SourceHash       string
	DefaultThemeJSON string
	CreatedAt        time.Time
}

// Pointers tell a missing or null key from a zero value.
type themeDoc struct {
	Version *int `json:"theme_version"`
	Page    *struct {
		Paper   *string `json:"paper"`
		Margins *struct {
			Top    *float64 `json:"top"`
			Right  *float64 `json:"right"`
			Bottom *float64 `json:"bottom"`
			Left   *float64 `json:"left"`
		} `json:"margins_mm"`
	} `json:"page"`
	Fonts *struct {
		Body    *string  `json:"body"`
		Heading *string  `json:"heading"`
		SizePt  *float64 `json:"size_pt"`
	} `json:"fonts"`
	Colors *struct {
		Text   *string `json:"text"`
		Accent *string `json:"accent"`
	} `json:"colors"`
	Layout *struct {
		CompanyGrouping *bool `json:"company_grouping"`
	} `json:"layout"`
}

// CanonicalTheme checks a complete theme.json against template-data.v1 section 3 and returns it
// in one fixed layout, so two spellings of the same theme compare equal.
func CanonicalTheme(data []byte) (string, error) {
	var t themeDoc
	if err := json.Unmarshal(data, &t, json.RejectUnknownMembers(true)); err != nil {
		return "", fmt.Errorf("decoding theme: %w: %w", ErrInvalidInput, err)
	}
	err := t.validateStructure()
	if err == nil {
		err = t.validateBundledFonts()
	}
	if err != nil {
		return "", fmt.Errorf("theme: %w: %w", ErrInvalidInput, err)
	}
	out, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("encoding theme: %w", err)
	}
	return string(out), nil
}

// ThemeFontFamilies extracts the body and heading font families from a canonical theme snapshot.
func ThemeFontFamilies(themeJSON []byte) (body, heading string, err error) {
	var theme struct {
		Fonts *struct {
			Body    *string `json:"body"`
			Heading *string `json:"heading"`
		} `json:"fonts"`
	}
	if err := json.Unmarshal(themeJSON, &theme); err != nil {
		return "", "", fmt.Errorf("decoding theme fonts: %w", err)
	}
	if theme.Fonts == nil || theme.Fonts.Body == nil || theme.Fonts.Heading == nil ||
		*theme.Fonts.Body == "" || *theme.Fonts.Heading == "" {
		return "", "", errors.New("theme fonts: fonts needs body and heading")
	}
	return *theme.Fonts.Body, *theme.Fonts.Heading, nil
}

// MergeThemeWithFonts applies a partial theme to a template's default theme, objects key by key,
// and returns the canonical result, whose fonts must be among availableFonts (template-data.v1
// sections 3.2 and 3.3). suppliedOverrides says the overrides came with this request, so a font
// they name is reported on theme_overrides rather than on theme.
func MergeThemeWithFonts(defaultJSON, overridesJSON string, availableFonts []string, suppliedOverrides bool) (string, error) {
	var base, overrides map[string]any
	if err := json.Unmarshal([]byte(defaultJSON), &base); err != nil {
		return "", fmt.Errorf("decoding default theme: %w", err)
	}
	if err := json.Unmarshal([]byte(overridesJSON), &overrides); err != nil {
		return "", fmt.Errorf("decoding theme overrides: %w", err)
	}
	mergeObjects(base, overrides)
	merged, err := json.Marshal(base)
	if err != nil {
		return "", fmt.Errorf("encoding merged theme: %w", err)
	}
	var t themeDoc
	err = json.Unmarshal(merged, &t, json.RejectUnknownMembers(true))
	if err == nil {
		err = t.validateStructure()
	}
	if err != nil {
		return "", InvalidField("theme_overrides", nil, "does not fit the template's theme: %v", err)
	}
	canonical, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("encoding theme: %w", err)
	}
	supplied := map[string]bool{}
	if fonts, ok := overrides["fonts"].(map[string]any); ok && suppliedOverrides {
		for key := range fonts {
			supplied[key] = true
		}
	}
	if err := ValidateThemeFonts(string(canonical), availableFonts, supplied); err != nil {
		return "", err
	}
	return string(canonical), nil
}

// ValidateThemeFonts checks that both families of a complete theme are among availableFonts.
// suppliedOverrides holds the font keys ("body", "heading") this request's overrides named.
func ValidateThemeFonts(themeJSON string, availableFonts []string, suppliedOverrides map[string]bool) error {
	body, heading, err := ThemeFontFamilies([]byte(themeJSON))
	if err != nil {
		return err
	}
	for _, font := range []struct{ key, family string }{{"body", body}, {"heading", heading}} {
		if slices.Contains(availableFonts, font.family) {
			continue
		}
		field := "theme.fonts." + font.key
		if suppliedOverrides[font.key] {
			field = "theme_overrides.fonts." + font.key
		}
		return InvalidField(field, nil, "font family %q is not available", font.family)
	}
	return nil
}

// ValidatePartialTheme checks theme overrides against $defs.partial_theme of template-data.v1
// and returns them in one fixed layout.
func ValidatePartialTheme(raw []byte) (string, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", InvalidField("theme_overrides", nil, "must be an object")
	}
	if err := checkPartial("theme_overrides", value, partialThemeShape); err != nil {
		return "", err
	}
	var t partialTheme
	if err := json.Unmarshal(raw, &t); err != nil {
		return "", fmt.Errorf("decoding theme overrides: %w", err)
	}
	out, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("encoding theme overrides: %w", err)
	}
	return string(out), nil
}

// partialTheme fixes the key order of stored overrides, leaving out what was not sent.
type partialTheme struct {
	Page *struct {
		Paper   *string `json:"paper,omitzero"`
		Margins *struct {
			Top    *float64 `json:"top,omitzero"`
			Right  *float64 `json:"right,omitzero"`
			Bottom *float64 `json:"bottom,omitzero"`
			Left   *float64 `json:"left,omitzero"`
		} `json:"margins_mm,omitzero"`
	} `json:"page,omitzero"`
	Fonts *struct {
		Body    *string  `json:"body,omitzero"`
		Heading *string  `json:"heading,omitzero"`
		SizePt  *float64 `json:"size_pt,omitzero"`
	} `json:"fonts,omitzero"`
	Colors *struct {
		Text   *string `json:"text,omitzero"`
		Accent *string `json:"accent,omitzero"`
	} `json:"colors,omitzero"`
	Layout *struct {
		CompanyGrouping *bool `json:"company_grouping,omitzero"`
	} `json:"layout,omitzero"`
}

// themeRule returns what is wrong with a value, "" if nothing is.
type themeRule func(value any) string

// partialThemeShape maps each key to its rule, or to the keys of its object.
var partialThemeShape = map[string]any{
	"page": map[string]any{
		"paper": themeRule(paperRule),
		"margins_mm": map[string]any{
			"top": numberRule(5, 40), "right": numberRule(5, 40), "bottom": numberRule(5, 40), "left": numberRule(5, 40),
		},
	},
	"fonts":  map[string]any{"body": themeRule(familyRule), "heading": themeRule(familyRule), "size_pt": numberRule(8, 14)},
	"colors": map[string]any{"text": themeRule(colorRule), "accent": themeRule(colorRule)},
	"layout": map[string]any{"company_grouping": themeRule(boolRule)},
}

func checkPartial(path string, value any, shape any) error {
	if rule, ok := shape.(themeRule); ok {
		if problem := rule(value); problem != "" {
			return InvalidField(path, nil, "%s", problem)
		}
		return nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return InvalidField(path, nil, "must be an object")
	}
	for _, key := range slices.Sorted(maps.Keys(object)) {
		next, known := shape.(map[string]any)[key]
		if !known {
			return InvalidField(path+"."+key, nil, "Unknown field")
		}
		if err := checkPartial(path+"."+key, object[key], next); err != nil {
			return err
		}
	}
	return nil
}

func paperRule(value any) string {
	if value == "us-letter" || value == "a4" {
		return ""
	}
	return "must be us-letter or a4"
}

func numberRule(low, high float64) themeRule {
	return func(value any) string {
		if n, ok := value.(float64); ok && n >= low && n <= high {
			return ""
		}
		return fmt.Sprintf("must be a number from %v to %v", low, high)
	}
}

func familyRule(value any) string {
	if s, ok := value.(string); ok && s != "" && utf8.RuneCountInString(s) <= 100 {
		return ""
	}
	return "must be a font family name of 1 to 100 characters"
}

func colorRule(value any) string {
	if s, ok := value.(string); ok && isHexColor(s) {
		return ""
	}
	return "must be lowercase #rrggbb"
}

func boolRule(value any) string {
	if _, ok := value.(bool); ok {
		return ""
	}
	return "must be true or false"
}

func mergeObjects(base, overrides map[string]any) {
	for key, value := range overrides {
		next, isObject := value.(map[string]any)
		if current, ok := base[key].(map[string]any); ok && isObject {
			mergeObjects(current, next)
			continue
		}
		base[key] = value
	}
}

func (t themeDoc) validateStructure() error {
	switch {
	case t.Version == nil || *t.Version != 1:
		return fmt.Errorf("theme_version must be 1")
	case t.Page == nil || t.Page.Paper == nil || t.Page.Margins == nil:
		return fmt.Errorf("page needs paper and margins_mm")
	case t.Fonts == nil || t.Fonts.Body == nil || t.Fonts.Heading == nil || t.Fonts.SizePt == nil:
		return fmt.Errorf("fonts needs body, heading and size_pt")
	case t.Colors == nil || t.Colors.Text == nil || t.Colors.Accent == nil:
		return fmt.Errorf("colors needs text and accent")
	case t.Layout == nil || t.Layout.CompanyGrouping == nil:
		return fmt.Errorf("layout needs company_grouping")
	}
	if p := *t.Page.Paper; p != "us-letter" && p != "a4" {
		return fmt.Errorf("page.paper must be us-letter or a4")
	}
	m := t.Page.Margins
	for _, side := range []*float64{m.Top, m.Right, m.Bottom, m.Left} {
		if side == nil || *side < 5 || *side > 40 {
			return fmt.Errorf("page.margins_mm needs top, right, bottom and left from 5 to 40")
		}
	}
	if s := *t.Fonts.SizePt; s < 8 || s > 14 {
		return fmt.Errorf("fonts.size_pt must be from 8 to 14")
	}
	for _, color := range []string{*t.Colors.Text, *t.Colors.Accent} {
		if !isHexColor(color) {
			return fmt.Errorf("color %q must be lowercase #rrggbb", color)
		}
	}
	return nil
}

// validateBundledFonts holds built-in default themes to the shipped families, which startup
// can check without running Typst. t must have passed validateStructure.
func (t themeDoc) validateBundledFonts() error {
	for _, family := range []string{*t.Fonts.Body, *t.Fonts.Heading} {
		if !slices.Contains(BundledFontFamilies, family) {
			return fmt.Errorf("font family %q is not bundled", family)
		}
	}
	return nil
}

func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
