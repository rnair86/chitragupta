package domain_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func withOverrides(content, section, entry string) []byte {
	return []byte(`{"schema_version":1,"title":"T","content":{` + content + `"sections":[{"section_id":"` + sectionA + `",` + section +
		`"entries":[{"entry_id":"` + entryA + `"` + entry + `}]}]}}`)
}

func TestParseSaveResumeReadsOverrides(t *testing.T) {
	req, err := domain.ParseSaveResume(withOverrides(
		`"headline_override":"  Lead  ","summary_override":" a\r\nb ",`,
		`"title_override":" Experience ",`,
		`,"display_style":"compact","is_featured":false,"field_overrides":{"position":" Staff "},`+
			`"highlight_overrides":[{"id":"`+hl1+`","text":"  Faster.  "}]`))
	if err != nil {
		t.Fatal(err)
	}
	c := req.Content
	section := c.Sections[0]
	entry := section.Entries[0]
	if c.HeadlineOverride == nil || *c.HeadlineOverride != "Lead" || c.SummaryOverride == nil || *c.SummaryOverride != "a\nb" {
		t.Errorf("basics overrides = %v %v", c.HeadlineOverride, c.SummaryOverride)
	}
	if section.TitleOverride != "Experience" || entry.DisplayStyle != "compact" || entry.IsFeatured == nil || *entry.IsFeatured {
		t.Errorf("section = %+v", section)
	}
	// Field values stay as sent until the entry type is known.
	if !reflect.DeepEqual(entry.FieldOverrides, map[string]string{"position": " Staff "}) {
		t.Errorf("field_overrides = %#v", entry.FieldOverrides)
	}
	if !reflect.DeepEqual(entry.HighlightOverrides, []domain.HighlightOverride{{ID: hl1, Text: "Faster."}}) {
		t.Errorf("highlight_overrides = %#v", entry.HighlightOverrides)
	}

	req, err = domain.ParseSaveResume(withOverrides(`"headline_override":"","summary_override":"  ",`, "", `,"highlight_overrides":[]`))
	if err != nil {
		t.Fatal(err)
	}
	c = req.Content
	if c.HeadlineOverride == nil || *c.HeadlineOverride != "" || c.SummaryOverride == nil || *c.SummaryOverride != "" {
		t.Errorf("empty overrides = %v %v", c.HeadlineOverride, c.SummaryOverride)
	}
	if got := c.Sections[0].Entries[0].HighlightOverrides; got == nil || len(got) != 0 {
		t.Errorf("highlight_overrides [] = %#v, want empty and not nil", got)
	}
}

func TestParseSaveResumeRejectsBadOverrides(t *testing.T) {
	const entryPath = "content.sections[0].entries[0]."
	long := func(n int) string { return `"` + strings.Repeat("x", n) + `"` }
	highlight := func(items string) []byte { return withOverrides("", "", `,"highlight_overrides":`+items) }
	item := `{"id":"` + hl1 + `","text":"a"}`
	tests := []struct {
		name           string
		input          []byte
		field, message string
	}{
		{"null headline", withOverrides(`"headline_override":null,`, "", ""), "content.headline_override", "must be text"},
		{"two line headline", withOverrides(`"headline_override":"a\nb",`, "", ""), "content.headline_override", "must be a single line"},
		{"long headline", withOverrides(`"headline_override":`+long(201)+`,`, "", ""), "content.headline_override", "must be at most 200 characters"},
		{"summary not text", withOverrides(`"summary_override":[],`, "", ""), "content.summary_override", "must be text"},
		{"long summary", withOverrides(`"summary_override":`+long(10_001)+`,`, "", ""), "content.summary_override", "must be at most 10000 characters"},
		{"blank title", withOverrides("", `"title_override":" ",`, ""), "content.sections[0].title_override", "must not be empty"},
		{"null title", withOverrides("", `"title_override":null,`, ""), "content.sections[0].title_override", "must be text"},
		{"long title", withOverrides("", `"title_override":`+long(201)+`,`, ""), "content.sections[0].title_override", "must be at most 200 characters"},
		{"unknown style", withOverrides("", "", `,"display_style":"short"`), entryPath + "display_style", "must be one of full, compact"},
		{"null style", withOverrides("", "", `,"display_style":null`), entryPath + "display_style", "must be one of full, compact"},
		{"featured not a bool", withOverrides("", "", `,"is_featured":"yes"`), entryPath + "is_featured", "must be true or false"},
		{"fields not an object", withOverrides("", "", `,"field_overrides":[]`), entryPath + "field_overrides", "must be an object"},
		{"field not text", withOverrides("", "", `,"field_overrides":{"position":1,"name":2}`), entryPath + "field_overrides.name", "must be text"},
		{"highlights not a list", highlight(`{}`), entryPath + "highlight_overrides", "must be a list"},
		{"too many highlights", highlight("[" + strings.TrimSuffix(strings.Repeat(item+",", 101), ",") + "]"), entryPath + "highlight_overrides", "must have at most 100 items"},
		{"highlight not an object", highlight(`["x"]`), entryPath + "highlight_overrides[0]", "must be an object"},
		{"highlight without id", highlight(`[{"text":"a"}]`), entryPath + "highlight_overrides[0].id", "is required"},
		{"highlight bad id", highlight(`[{"id":"x","text":"a"}]`), entryPath + "highlight_overrides[0].id", "must be a UUID"},
		{"highlight twice", highlight(`[` + item + `,{"id":"` + strings.ToUpper(hl1) + `","text":"b"}]`), entryPath + "highlight_overrides[1].id", "repeats an earlier ID"},
		{"highlight without text", highlight(`[{"id":"` + hl1 + `"}]`), entryPath + "highlight_overrides[0].text", "is required"},
		{"highlight blank text", highlight(`[{"id":"` + hl1 + `","text":" "}]`), entryPath + "highlight_overrides[0].text", "is required"},
		{"highlight text not text", highlight(`[{"id":"` + hl1 + `","text":1}]`), entryPath + "highlight_overrides[0].text", "must be text"},
		{"highlight two lines", highlight(`[{"id":"` + hl1 + `","text":"a\nb"}]`), entryPath + "highlight_overrides[0].text", "must be a single line"},
		{"highlight too long", highlight(`[{"id":"` + hl1 + `","text":` + long(2001) + `}]`), entryPath + "highlight_overrides[0].text", "must be at most 2000 characters"},
		{"highlight unknown key", highlight(`[{"id":"` + hl1 + `","text":"a","note":1}]`), entryPath + "highlight_overrides[0].note", "Unknown field"},
		{"unknown highlight key before theme", []byte(`{"schema_version":1,"theme_overrides":{},"content":{"sections":[{"entries":[{"highlight_overrides":[1,{"zz":1}]}]}]}}`), entryPath + "highlight_overrides[1].zz", "Unknown field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.ParseSaveResume(tt.input)
			de := domainError(t, err)
			if de.Code != "invalid_input" || len(de.Details) != 1 || de.Details[0].Field != tt.field || de.Details[0].Message != tt.message {
				t.Errorf("error = %s %+v, want %s %q", de.Code, de.Details, tt.field, tt.message)
			}
		})
	}
}
