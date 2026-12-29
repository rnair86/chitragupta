package domain

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"
)

// BundledFontFamilies are the families build/fonts.lock ships. Until Phase 11 reads the font
// path, a theme may name only these (template-data.v1 section 3.2).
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
	if err := t.validate(); err != nil {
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
		return "", "", fmt.Errorf("theme fonts: %w: fonts needs body and heading", ErrInvalidInput)
	}
	return *theme.Fonts.Body, *theme.Fonts.Heading, nil
}

// MergeTheme applies a partial theme to a template's default theme, objects key by key, and
// returns the canonical result (template-data.v1 section 3.3).
func MergeTheme(defaultJSON, overridesJSON string) (string, error) {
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
	return CanonicalTheme(merged)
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

func (t themeDoc) validate() error {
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
	for _, family := range []string{*t.Fonts.Body, *t.Fonts.Heading} {
		if !slices.Contains(BundledFontFamilies, family) {
			return fmt.Errorf("font family %q is not bundled", family)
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
