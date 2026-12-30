package domain_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// fixtureProfile loads the contract's member profile as the stored rows would read.
func fixtureProfile(t *testing.T) domain.Profile {
	t.Helper()
	var doc struct {
		Basics struct {
			Name     string                  `json:"name"`
			Title    string                  `json:"title"`
			Email    string                  `json:"email"`
			Phone    string                  `json:"phone"`
			Location domain.Location         `json:"location"`
			Links    []domain.Link           `json:"links"`
			Variants []domain.SummaryVariant `json:"summary_variants"`
			Custom   map[string]any          `json:"custom"`
		} `json:"basics"`
		Sections []struct {
			ID        string           `json:"id"`
			Slug      string           `json:"slug"`
			Title     string           `json:"title"`
			EntryType domain.EntryType `json:"entry_type"`
			Entries   []struct {
				ID           string         `json:"id"`
				Data         map[string]any `json:"data"`
				DisplayStyle string         `json:"display_style"`
				IsFeatured   bool           `json:"is_featured"`
				Version      int            `json:"version"`
			} `json:"entries"`
		} `json:"sections"`
	}
	dec := json.NewDecoder(bytes.NewReader(fixture(t, "profile.json")))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	b := doc.Basics
	p := domain.Profile{Basics: domain.ProfileBasics{
		Name: b.Name, Title: b.Title, Email: b.Email, Phone: b.Phone, Location: b.Location,
		Links: b.Links, SummaryVariants: b.Variants, Custom: b.Custom, Version: 3,
	}}
	for _, s := range doc.Sections {
		section := domain.ProfileSection{ID: s.ID, Slug: s.Slug, Title: s.Title, EntryType: s.EntryType, Version: 1}
		for _, e := range s.Entries {
			section.Entries = append(section.Entries, domain.ProfileEntry{
				ID: e.ID, SectionID: s.ID, EntryType: s.EntryType, Data: e.Data,
				DisplayStyle: e.DisplayStyle, IsFeatured: e.IsFeatured, Version: e.Version,
			})
		}
		p.Sections = append(p.Sections, section)
	}
	return p
}

func selection(t *testing.T, raw []byte) domain.ResumeSelection {
	t.Helper()
	req, err := domain.ParseSaveResume(raw)
	if err != nil {
		t.Fatal(err)
	}
	return req.Content
}

func decoded(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFreezeResumeMatchesTheContractFixtures(t *testing.T) {
	meta := domain.ContentDocument{Title: "Acme Corp - Senior Data Engineer", Company: "Acme Corp", Role: "Senior Data Engineer"}
	for _, name := range []string{"create", "append"} {
		t.Run(name, func(t *testing.T) {
			content, err := domain.FreezeResume(fixtureProfile(t), selection(t, fixture(t, "save_resume/"+name+".json")), meta)
			if err != nil {
				t.Fatal(err)
			}
			got, err := content.CanonicalJSON()
			if err != nil {
				t.Fatal(err)
			}
			want := fixture(t, "resume-content.v1/"+name+".json")
			// These two fixtures are Phase 6 revisions, which predate the source version keys.
			if !reflect.DeepEqual(withoutSourceVersions(t, decoded(t, got)), decoded(t, want)) {
				t.Errorf("content = %s\nwant %s", got, want)
			}
		})
	}
}

// withoutSourceVersions removes the two version keys, failing when current output lacks one.
func withoutSourceVersions(t *testing.T, content any) any {
	t.Helper()
	remove := func(obj any, key string) {
		t.Helper()
		m := obj.(map[string]any)
		if _, ok := m[key]; !ok {
			t.Errorf("content has no %s", key)
		}
		delete(m, key)
	}
	c := content.(map[string]any)
	remove(c["basics"], "basics_version")
	for _, s := range c["sections"].([]any) {
		remove(s, "section_version")
	}
	return c
}

func TestFreezeResumeHeadlineSummaryAndEmptyValues(t *testing.T) {
	profile := fixtureProfile(t)
	freeze := func(variant string) domain.ResumeContent {
		t.Helper()
		content, err := domain.FreezeResume(profile, domain.ResumeSelection{SummaryVariantID: variant}, domain.ContentDocument{Title: "T"})
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	none := freeze("")
	if none.Basics.Headline != "Data Engineer" || none.Basics.Summary != "" || none.Basics.SummaryVariantID != "" {
		t.Errorf("no variant = %+v", none.Basics)
	}
	plain := freeze("01960a3e-b000-7d00-8000-000000000401")
	if plain.Basics.Headline != "Data Engineer" || plain.Basics.Summary == "" {
		t.Errorf("variant without headline = %+v", plain.Basics)
	}

	empty, err := domain.FreezeResume(domain.Profile{}, domain.ResumeSelection{}, domain.ContentDocument{Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := empty.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"basics":{"basics_version":0,"custom":{},"email":"","headline":"","links":[],"location":{},"name":"","phone":""},` +
		`"content_schema_version":1,"document":{"company":"","role":"","title":"T"},"sections":[]}`
	if string(raw) != want {
		t.Errorf("canonical = %s\nwant %s", raw, want)
	}
}

func TestFreezeResumeDoesNotShareProfileData(t *testing.T) {
	profile := fixtureProfile(t)
	content, err := domain.FreezeResume(profile, selection(t, fixture(t, "save_resume/create.json")), domain.ContentDocument{Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(profile.Sections[0].Entries[0].Data["highlights"].([]any)); got != 3 {
		t.Errorf("freezing changed the profile: %d highlights", got)
	}
	if _, ok := content.Sections[0].Entries[1].Data["highlights"]; ok {
		t.Error("highlight_ids [] kept the highlights key")
	}
}

func TestFreezeResumeRejectsReferences(t *testing.T) {
	const (
		unknown  = "01960a3e-9000-7b00-8000-0000000009ff"
		variantX = "01960a3e-b000-7d00-8000-0000000009ff"
		work     = "01960a3e-8000-7a00-8000-000000000101"
		skills   = "01960a3e-8000-7a00-8000-000000000104"
		analyst  = "01960a3e-9000-7b00-8000-000000000203"
		skill    = "01960a3e-9000-7b00-8000-000000000205"
		hlOfA    = "01960a3e-a000-7c00-8000-000000000303"
		hlOfB    = "01960a3e-a000-7c00-8000-000000000304"
	)
	freeze := func(sel domain.ResumeSelection) *domain.Error {
		t.Helper()
		_, err := domain.FreezeResume(fixtureProfile(t), sel, domain.ContentDocument{Title: "T"})
		return domainError(t, err)
	}
	fields := func(e *domain.Error) []string {
		var out []string
		for _, d := range e.Details {
			out = append(out, d.Field)
		}
		return out
	}

	got := freeze(domain.ResumeSelection{SummaryVariantID: variantX, Sections: []domain.SectionSelection{
		{SectionID: work, Entries: []domain.EntrySelection{
			{EntryID: unknown, HighlightIDs: []string{hlOfA}},
			{EntryID: entryA, HighlightIDs: []string{hlOfA, hlOfB}},
			{EntryID: skill},
		}},
		{SectionID: unknown, Entries: []domain.EntrySelection{{EntryID: analyst, HighlightIDs: []string{hlOfA}}}},
	}})
	wantFields := []string{
		"content.summary_variant_id",
		"content.sections[0].entries[0].entry_id",
		"content.sections[1].section_id",
		"content.sections[0].entries[1].highlight_ids[1]",
		"content.sections[1].entries[0].highlight_ids[0]",
	}
	if got.Code != "not_found" || !slices.Equal(fields(got), wantFields) {
		t.Errorf("not found = %s %v, want %v", got.Code, fields(got), wantFields)
	}
	if got.Details[1].Message != unknown+" not found" {
		t.Errorf("message = %q", got.Details[1].Message)
	}

	got = freeze(domain.ResumeSelection{Sections: []domain.SectionSelection{
		{SectionID: skills, Entries: []domain.EntrySelection{{EntryID: analyst}, {EntryID: skill, HighlightIDs: []string{}}}},
	}})
	if got.Code != "invalid_input" || len(got.Details) != 1 || got.Details[0].Message != "is not in this section" {
		t.Errorf("wrong section = %+v", got)
	}
	got = freeze(domain.ResumeSelection{Sections: []domain.SectionSelection{
		{SectionID: skills, Entries: []domain.EntrySelection{{EntryID: skill, HighlightIDs: []string{}}}},
	}})
	if got.Code != "invalid_input" || !strings.HasSuffix(got.Details[0].Field, "highlight_ids") || got.Details[0].Message != "is not allowed for this entry type" {
		t.Errorf("highlights on a skill = %+v", got)
	}

	upper := domain.ResumeSelection{Sections: []domain.SectionSelection{
		{SectionID: strings.ToUpper(work), Entries: []domain.EntrySelection{{EntryID: strings.ToUpper(analyst), HighlightIDs: []string{strings.ToUpper(hlOfB)}}}},
	}}
	content, err := domain.FreezeResume(fixtureProfile(t), upper, domain.ContentDocument{Title: "T"})
	if err != nil {
		t.Fatalf("upper case IDs: %v", err)
	}
	if content.Sections[0].Entries[0].EntryID != analyst {
		t.Errorf("stored entry ID = %s, want the profile's", content.Sections[0].Entries[0].EntryID)
	}
}

func TestMergeTheme(t *testing.T) {
	base := string(fixture(t, "template-data.v1/theme.json"))
	same, err := domain.MergeThemeWithFonts(base, `{}`, domain.BundledFontFamilies, true)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := domain.CanonicalTheme([]byte(base))
	if err != nil || same != canonical {
		t.Fatalf("empty overrides = %s, %v", same, err)
	}
	merged, err := domain.MergeThemeWithFonts(base, `{"page":{"margins_mm":{"top":20}},"colors":{"accent":"#000000"}}`, domain.BundledFontFamilies, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"top":20`, `"accent":"#000000"`, `"paper":`} {
		if !strings.Contains(merged, want) {
			t.Errorf("merged = %s, missing %s", merged, want)
		}
	}
	if _, err := domain.MergeThemeWithFonts(base, `{"page":{"bogus":1}}`, domain.BundledFontFamilies, true); err == nil {
		t.Error("an override key the default lacks was accepted")
	}
}

func TestFreezeResumeSelectsAHiddenSection(t *testing.T) {
	profile := fixtureProfile(t)
	profile.Sections[0].IsHidden = true
	content, err := domain.FreezeResume(profile, domain.ResumeSelection{Sections: []domain.SectionSelection{
		{SectionID: profile.Sections[0].ID},
	}}, domain.ContentDocument{Title: "T"})
	if err != nil || len(content.Sections) != 1 {
		t.Errorf("hidden section = %+v, %v", content.Sections, err)
	}
}

func TestFreezeResumeLeavesOutADeletedSection(t *testing.T) {
	profile := fixtureProfile(t)
	deleted := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	section := profile.Sections[0]
	profile.Sections[0].DeletedAt = &deleted

	got, err := domain.FreezeResume(profile, domain.ResumeSelection{Sections: []domain.SectionSelection{{SectionID: section.ID}}}, domain.ContentDocument{Title: "T"})
	var de *domain.Error
	if !errors.Is(err, domain.ErrNotFound) || !errors.As(err, &de) || len(got.Sections) != 0 {
		t.Fatalf("FreezeResume = %+v, %v; want not found", got, err)
	}
	if len(de.Details) != 1 || de.Details[0].Field != "content.sections[0].section_id" {
		t.Errorf("details = %+v", de.Details)
	}
}

func TestFreezeResumeTreatsBadStoredDataAsAServerFault(t *testing.T) {
	for label, data := range map[string]map[string]any{
		"no data":          nil,
		"only empty data":  {"name": ""},
		"missing position": {"name": "A", "startDate": "2020"},
	} {
		profile := domain.Profile{Sections: []domain.ProfileSection{{
			ID: sectionA, Slug: "work", Title: "Work", EntryType: domain.EntryTypeWork,
			Entries: []domain.ProfileEntry{{ID: entryA, SectionID: sectionA, EntryType: domain.EntryTypeWork, Data: data}},
		}}}
		selection := domain.ResumeSelection{Sections: []domain.SectionSelection{{
			SectionID: sectionA, Entries: []domain.EntrySelection{{EntryID: entryA}},
		}}}

		got, err := domain.FreezeResume(profile, selection, domain.ContentDocument{Title: "T"})
		if err == nil || len(got.Sections) != 0 {
			t.Fatalf("%s: FreezeResume = %+v, %v; want a failure", label, got, err)
		}
		if errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: a stored-data fault reads as the caller's invalid input: %v", label, err)
		}
	}
}

func TestCanonicalJSONRefusesContentThatJSONCannotHold(t *testing.T) {
	content := domain.ResumeContent{Basics: domain.ContentBasics{Custom: map[string]any{"n": math.NaN()}}}
	if got, err := content.CanonicalJSON(); err == nil || got != nil {
		t.Errorf("CanonicalJSON = %q, %v; want a failure", got, err)
	}
}
