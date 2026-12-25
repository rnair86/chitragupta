package domain_test

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	sectionSkills = "01960a3e-8000-7a00-8000-000000000104"
	entrySkill    = "01960a3e-9000-7b00-8000-000000000205"
	hl2           = "01960a3e-a000-7c00-8000-000000000302"
	hl3           = "01960a3e-a000-7c00-8000-000000000303"
)

func freezeOne(profile domain.Profile, sectionID string, entry domain.EntrySelection) (domain.ResumeContent, error) {
	return domain.FreezeResume(profile, domain.ResumeSelection{Sections: []domain.SectionSelection{
		{SectionID: sectionID, Entries: []domain.EntrySelection{entry}},
	}}, domain.ContentDocument{Title: "T"})
}

func TestFreezeResumeMatchesTheOverrideFixtureByteForByte(t *testing.T) {
	meta := domain.ContentDocument{Title: "Acme Corp - Principal Data Engineer", Company: "Acme Corp", Role: "Principal Data Engineer"}
	content, err := domain.FreezeResume(fixtureProfile(t), selection(t, fixture(t, "save_resume/override.json")), meta)
	if err != nil {
		t.Fatal(err)
	}
	got, err := content.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := jsontext.Value(fixture(t, "resume-content.v1/override.json"))
	if err := want.Canonicalize(); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("content = %s\nwant %s", got, want)
	}
}

func TestFreezeResumeRejectsMisplacedOverrides(t *testing.T) {
	const (
		notAllowed  = "is not allowed for this entry type"
		notOverride = "is not a field that can be overridden"
		notSelected = "must be a selected highlight of this entry"
		path        = "content.sections[0].entries[0]."
	)
	yes := true
	fields := func(key, value string) domain.EntrySelection {
		return domain.EntrySelection{FieldOverrides: map[string]string{key: value}}
	}
	highlight := func(ids []string, id string) domain.EntrySelection {
		return domain.EntrySelection{HighlightIDs: ids, HighlightOverrides: []domain.HighlightOverride{{ID: id, Text: "x"}}}
	}
	tests := []struct {
		name           string
		skill          bool
		entry          domain.EntrySelection
		field, message string
	}{
		{"style on a skill", true, domain.EntrySelection{DisplayStyle: "full"}, "display_style", notAllowed},
		{"featured on work", false, domain.EntrySelection{IsFeatured: &yes}, "is_featured", notAllowed},
		{"highlight overrides on a skill, even empty", true, domain.EntrySelection{HighlightOverrides: []domain.HighlightOverride{}}, "highlight_overrides", notAllowed},
		{"unknown field", false, fields("nope", "a"), "field_overrides.nope", notOverride},
		{"empty key", false, fields("", "a"), `field_overrides.""`, notOverride},
		{"custom", false, fields("custom", "a"), "field_overrides.custom", notOverride},
		{"highlights", false, fields("highlights", "a"), "field_overrides.highlights", notOverride},
		{"list field", true, fields("keywords", "a"), "field_overrides.keywords", notOverride},
		{"empty required", false, fields("position", " "), "field_overrides.position", "is required"},
		{"bad date", false, fields("endDate", "June"), "field_overrides.endDate", "must be a date written YYYY, YYYY-MM or YYYY-MM-DD"},
		{"bad url", false, fields("url", "ftp://x"), "field_overrides.url", "must be an absolute http or https URL"},
		{"bad enum", false, fields("employment_type", "boss"), "field_overrides.employment_type", "must be one of full_time, part_time, contract, internship, freelance, career_break, other"},
		{"two line text", false, fields("name", "a\nb"), "field_overrides.name", "must be a single line"},
		{"highlight left off", false, highlight([]string{hl1}, hl2), "highlight_overrides[0].id", notSelected},
		{"highlight with none selected", false, highlight([]string{}, hl1), "highlight_overrides[0].id", notSelected},
		{"highlight of another entry", false, highlight(nil, "01960a3e-a000-7c00-8000-000000000304"), "highlight_overrides[0].id", notSelected},
		{"first rule wins", true, domain.EntrySelection{DisplayStyle: "full", FieldOverrides: map[string]string{"nope": "a"}}, "display_style", notAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sectionID, entry := sectionA, tt.entry
			entry.EntryID = entryA
			if tt.skill {
				sectionID, entry.EntryID = sectionSkills, entrySkill
			}
			_, err := freezeOne(fixtureProfile(t), sectionID, entry)
			de := domainError(t, err)
			if de.Code != "invalid_input" || len(de.Details) != 1 || de.Details[0].Field != path+tt.field || de.Details[0].Message != tt.message {
				t.Errorf("error = %s %+v, want %s %q", de.Code, de.Details, path+tt.field, tt.message)
			}
		})
	}
}

func TestFreezeResumeFieldAndHighlightOverrides(t *testing.T) {
	profile := fixtureProfile(t)
	content, err := freezeOne(profile, sectionA, domain.EntrySelection{
		EntryID:        entryA,
		FieldOverrides: map[string]string{"summary": " ", "endDate": "2026-01", "url": "", "location": " Remote "},
		// Omitted highlight_ids selects every highlight, so any current one can be overridden.
		HighlightOverrides: []domain.HighlightOverride{{ID: "01960A3E-A000-7C00-8000-000000000302", Text: "Rewritten."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	entry := content.Sections[0].Entries[0]
	if _, kept := entry.Data["summary"]; kept || entry.Data["endDate"] != "2026-01" || entry.Data["location"] != "Remote" {
		t.Errorf("data = %v", entry.Data)
	}
	if got := entry.Overrides.Fields; got["summary"] != "" || got["location"] != "Remote" || len(got) != 4 {
		t.Errorf("overrides.fields = %v", got)
	}
	want := map[string]string{"summary": "Led data platform reliability for telemetry pipelines.", "endDate": "", "url": "", "location": "Springfield, IL"}
	for key, value := range want {
		if got, present := entry.Source.Fields[key]; !present || got != value {
			t.Errorf("source.fields[%s] = %q %v, want %q", key, got, present, value)
		}
	}
	if len(entry.Source.Highlights) != 1 || entry.Source.Highlights[0].ID != hl2 || entry.Overrides.Highlights[0].ID != hl2 {
		t.Errorf("highlights = %+v / %+v", entry.Overrides.Highlights, entry.Source.Highlights)
	}
	texts := func(data map[string]any) []string {
		var out []string
		for _, h := range data["highlights"].([]any) {
			out = append(out, h.(map[string]any)["text"].(string))
		}
		return out
	}
	if !slices.Contains(texts(entry.Data), "Rewritten.") || slices.Contains(texts(profile.Sections[0].Entries[0].Data), "Rewritten.") {
		t.Errorf("frozen %v, profile %v", texts(entry.Data), texts(profile.Sections[0].Entries[0].Data))
	}
	if entry.Overrides.DisplayStyle != "" || entry.Overrides.IsFeatured != nil {
		t.Errorf("overrides = %+v", entry.Overrides)
	}
}

func TestFreezeResumeRecordsNoOverridesForEmptyContainers(t *testing.T) {
	content, err := freezeOne(fixtureProfile(t), sectionA, domain.EntrySelection{
		EntryID: entryA, FieldOverrides: map[string]string{}, HighlightOverrides: []domain.HighlightOverride{},
	})
	if err != nil {
		t.Fatal(err)
	}
	entry := content.Sections[0].Entries[0]
	section := content.Sections[0]
	if entry.Overrides != nil || entry.Source != nil || section.Overrides != nil || section.Source != nil ||
		content.Basics.Overrides != nil || content.Basics.Source != nil {
		t.Errorf("content = %+v", content)
	}
	if content.Basics.BasicsVersion == nil || *content.Basics.BasicsVersion != 3 || section.SectionVersion == nil || *section.SectionVersion != 1 {
		t.Errorf("versions = %v %v", content.Basics.BasicsVersion, section.SectionVersion)
	}
}

func TestFreezeResumeIsFeaturedOverrideAndBlankedBasics(t *testing.T) {
	blank, summary, no := "", "Mine.", false
	content, err := freezeOne(fixtureProfile(t), sectionSkills, domain.EntrySelection{EntryID: entrySkill, IsFeatured: &no})
	if err != nil {
		t.Fatal(err)
	}
	entry := content.Sections[0].Entries[0]
	if entry.IsFeatured || *entry.Overrides.IsFeatured || !*entry.Source.IsFeatured {
		t.Errorf("entry = %+v", entry)
	}

	content, err = domain.FreezeResume(domain.Profile{}, domain.ResumeSelection{HeadlineOverride: &blank, SummaryOverride: &summary}, domain.ContentDocument{Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := content.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"basics":{"basics_version":0,"custom":{},"email":"","headline":"","links":[],"location":{},"name":"",` +
		`"overrides":{"headline":"","summary":"Mine."},"phone":"","source":{"headline":"","summary":""},"summary":"Mine."},` +
		`"content_schema_version":1,"document":{"company":"","role":"","title":"T"},"sections":[]}`
	if string(raw) != want {
		t.Errorf("canonical = %s\nwant %s", raw, want)
	}
}
