package domain

import (
	"errors"
	"testing"
)

// The freezer writes each pair together, so a mismatch can only be built by hand.
func TestCheckOverridePairing(t *testing.T) {
	text, yes := "a", true
	highlight := func(id string) []HighlightOverride { return []HighlightOverride{{ID: id, Text: "t"}} }
	entry := func(o, s *EntryOverrides) ResumeContent {
		return ResumeContent{Sections: []ContentSection{{Entries: []ContentEntry{{Overrides: o, Source: s}}}}}
	}
	paired := entry(
		&EntryOverrides{DisplayStyle: "full", IsFeatured: &yes, Fields: map[string]string{"a": ""}, Highlights: highlight("x")},
		&EntryOverrides{DisplayStyle: "compact", IsFeatured: &yes, Fields: map[string]string{"a": "b"}, Highlights: highlight("x")},
	)
	if err := checkOverridePairing(paired); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]ResumeContent{
		"basics without source":   {Basics: ContentBasics{Overrides: &BasicsText{Headline: &text}}},
		"basics other key":        {Basics: ContentBasics{Overrides: &BasicsText{Headline: &text}, Source: &BasicsText{Summary: &text}}},
		"section without source":  {Sections: []ContentSection{{Overrides: &SectionText{Title: "a"}}}},
		"entry without overrides": entry(nil, &EntryOverrides{DisplayStyle: "full"}),
		"display style":           entry(&EntryOverrides{DisplayStyle: "full"}, &EntryOverrides{}),
		"is featured":             entry(&EntryOverrides{IsFeatured: &yes}, &EntryOverrides{}),
		"field key":               entry(&EntryOverrides{Fields: map[string]string{"a": ""}}, &EntryOverrides{Fields: map[string]string{"b": ""}}),
		"highlight ID":            entry(&EntryOverrides{Highlights: highlight("x")}, &EntryOverrides{Highlights: highlight("y")}),
	} {
		err := checkOverridePairing(content)
		if err == nil || errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want a server fault", name, err)
		}
	}
}
