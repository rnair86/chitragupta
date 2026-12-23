package domain_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func projected(t *testing.T, content string) map[string]any {
	t.Helper()
	var c domain.ResumeContent
	if err := json.Unmarshal([]byte(content), &c); err != nil {
		t.Fatal(err)
	}
	raw, err := domain.TemplateData(c)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

const sampleContent = `{
  "content_schema_version": 1,
  "document": {"title": "Acme - Eng", "company": "", "role": "Eng"},
  "basics": {"name": "Jordan", "headline": "", "email": "j@example.com", "phone": "",
    "location": {"city": "Springfield"}, "links": [], "custom": {"monogram": "J"}},
  "sections": [
    {"section_id": "s1", "slug": "work", "title": "Work", "entry_type": "work", "entries": [
      {"entry_id": "e1", "entry_version": 1, "display_style": "full", "is_featured": true,
       "data": {"name": "Robotics", "position": "Engineer", "startDate": "2022-03",
                "highlights": [{"id": "h1", "text": "First"}, {"id": "h2", "text": "Second"}],
                "custom": {"k": "v"}}}]},
    {"section_id": "s2", "slug": "skills", "title": "Skills", "entry_type": "skill", "entries": [
      {"entry_id": "e2", "entry_version": 1, "display_style": "compact", "is_featured": false,
       "data": {"name": "Data"}}]}
  ]
}`

func TestTemplateDataIsATotalProjectionOfTheFrozenContent(t *testing.T) {
	got := projected(t, sampleContent)

	if got["template_data_version"] != float64(1) || got["kind"] != "resume" {
		t.Errorf("header = %v %v", got["template_data_version"], got["kind"])
	}
	wantDoc := map[string]any{"title": "Acme - Eng", "company": nil, "role": "Eng"}
	if !reflect.DeepEqual(got["document"], wantDoc) {
		t.Errorf("document = %v, want %v", got["document"], wantDoc)
	}
	basics := got["basics"].(map[string]any)
	if basics["headline"] != nil || basics["phone"] != nil || basics["summary"] != nil {
		t.Errorf("empty scalars must be null: %v", basics)
	}
	wantLocation := map[string]any{"address": nil, "postalCode": nil, "city": "Springfield", "region": nil, "countryCode": nil}
	if !reflect.DeepEqual(basics["location"], wantLocation) {
		t.Errorf("location = %v", basics["location"])
	}
	if !reflect.DeepEqual(basics["links"], []any{}) || !reflect.DeepEqual(basics["custom"], map[string]any{"monogram": "J"}) {
		t.Errorf("links/custom = %v / %v", basics["links"], basics["custom"])
	}

	sections := got["sections"].([]any)
	work := sections[0].(map[string]any)["entries"].([]any)[0].(map[string]any)
	wantFields := map[string]any{
		"name": "Robotics", "position": "Engineer", "employment_type": nil, "location": nil, "url": nil,
		"startDate": "2022-03", "endDate": nil, "summary": nil,
	}
	if !reflect.DeepEqual(work["fields"], wantFields) {
		t.Errorf("work fields = %v, want %v", work["fields"], wantFields)
	}
	if !reflect.DeepEqual(work["highlights"], []any{"First", "Second"}) || work["is_featured"] != true ||
		!reflect.DeepEqual(work["custom"], map[string]any{"k": "v"}) {
		t.Errorf("work entry = %v", work)
	}

	skill := sections[1].(map[string]any)["entries"].([]any)[0].(map[string]any)
	wantSkill := map[string]any{"name": "Data", "level": nil, "keywords": []any{}}
	if !reflect.DeepEqual(skill["fields"], wantSkill) || !reflect.DeepEqual(skill["highlights"], []any{}) ||
		!reflect.DeepEqual(skill["custom"], map[string]any{}) {
		t.Errorf("skill entry = %v", skill)
	}
}

func TestTemplateDataBytesAreStable(t *testing.T) {
	var c domain.ResumeContent
	if err := json.Unmarshal([]byte(sampleContent), &c); err != nil {
		t.Fatal(err)
	}
	a, err := domain.TemplateData(c)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := domain.TemplateData(c)
	if string(a) != string(b) {
		t.Error("two projections of one content differ")
	}
}

func TestTemplateDataRefusesAnUnknownEntryType(t *testing.T) {
	var c domain.ResumeContent
	if err := json.Unmarshal([]byte(sampleContent), &c); err != nil {
		t.Fatal(err)
	}
	c.Sections[0].EntryType = "mystery"
	if _, err := domain.TemplateData(c); err == nil {
		t.Error("TemplateData accepted an unknown entry type")
	}
}

func contentWith(entryType domain.EntryType, data map[string]any) domain.ResumeContent {
	return domain.ResumeContent{Sections: []domain.ContentSection{{
		Slug: "s", Title: "S", EntryType: entryType,
		Entries: []domain.ContentEntry{{EntryID: entryA, DisplayStyle: "full", Data: data}},
	}}}
}

func TestTemplateDataGivesAbsentCollectionsTheirEmptyForm(t *testing.T) {
	raw, err := domain.TemplateData(contentWith(domain.EntryTypeSkill, map[string]any{"name": "Data", "keywords": []any{"SQL", "Go"}}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	basics := got["basics"].(map[string]any)
	if !reflect.DeepEqual(basics["links"], []any{}) || !reflect.DeepEqual(basics["custom"], map[string]any{}) {
		t.Errorf("basics = %v", basics)
	}
	entry := got["sections"].([]any)[0].(map[string]any)["entries"].([]any)[0].(map[string]any)
	if fields := entry["fields"].(map[string]any); !reflect.DeepEqual(fields["keywords"], []any{"SQL", "Go"}) {
		t.Errorf("fields = %v", fields)
	}
}

func TestTemplateDataRefusesContentItWouldHaveToGuess(t *testing.T) {
	for label, content := range map[string]domain.ResumeContent{
		"highlight without text": contentWith(domain.EntryTypeWork, map[string]any{"highlights": []any{map[string]any{"id": "h"}}}),
		"list item not text":     contentWith(domain.EntryTypeSkill, map[string]any{"keywords": []any{1.0}}),
		"field not text":         contentWith(domain.EntryTypeWork, map[string]any{"position": 1.0}),
		"custom not encodable":   contentWith(domain.EntryTypeWork, map[string]any{"custom": map[string]any{"n": math.NaN()}}),
	} {
		if got, err := domain.TemplateData(content); err == nil || got != nil {
			t.Errorf("%s: TemplateData = %q, %v; want a failure", label, got, err)
		}
	}
}
