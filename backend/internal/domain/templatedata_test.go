package domain_test

import (
	"encoding/json"
	"math"
	"os"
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

func TestCoverLetterTemplateDataMatchesContractFixture(t *testing.T) {
	inRaw, err := os.ReadFile("../../../docs/contracts/fixtures/cover-letter-content.v1/create.json")
	if err != nil {
		t.Fatal(err)
	}
	var content domain.CoverLetterContent
	if err := json.Unmarshal(inRaw, &content); err != nil {
		t.Fatal(err)
	}
	gotRaw, err := domain.CoverLetterTemplateData(content)
	if err != nil {
		t.Fatal(err)
	}
	wantRaw, err := os.ReadFile("../../../docs/contracts/fixtures/template-data.v1/cover-letter-data.json")
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(gotRaw, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wantRaw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CoverLetterTemplateData mismatch:\ngot:  %s\nwant: %s", gotRaw, wantRaw)
	}
	if _, ok := got["markdown"]; ok {
		t.Error("CoverLetterTemplateData must omit markdown")
	}
	if _, ok := got["jd_text"]; ok {
		t.Error("CoverLetterTemplateData must omit jd_text")
	}
	doc := got["document"].(map[string]any)
	if _, ok := doc["jd_text"]; ok {
		t.Error("CoverLetterTemplateData document must omit jd_text")
	}
	again, err := domain.CoverLetterTemplateData(content)
	if err != nil || string(again) != string(gotRaw) {
		t.Errorf("CoverLetterTemplateData is not stable: %v", err)
	}
}

func TestCoverLetterTemplateDataMinimalAndSignatureFallback(t *testing.T) {
	inRaw, err := os.ReadFile("../../../docs/contracts/fixtures/cover-letter-content.v1/minimal.json")
	if err != nil {
		t.Fatal(err)
	}
	var content domain.CoverLetterContent
	if err := json.Unmarshal(inRaw, &content); err != nil {
		t.Fatal(err)
	}
	raw, err := domain.CoverLetterTemplateData(content)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantDoc := map[string]any{"title": "Acme Corp - Brief Note", "company": "Acme Corp", "role": nil}
	if !reflect.DeepEqual(got["document"], wantDoc) {
		t.Errorf("document = %v, want %v", got["document"], wantDoc)
	}
	wantSender := map[string]any{"name": nil, "email": nil, "phone": nil, "address": nil, "monogram": nil}
	if !reflect.DeepEqual(got["sender"], wantSender) {
		t.Errorf("sender = %v, want %v", got["sender"], wantSender)
	}
	wantLetter := map[string]any{
		"date": nil, "recipient_name": nil, "recipient_title": nil, "recipient_org": nil,
		"recipient_address": nil, "subject": nil, "salutation": nil, "closing": nil, "signature": nil,
	}
	if !reflect.DeepEqual(got["letter"], wantLetter) {
		t.Errorf("letter = %v, want %v", got["letter"], wantLetter)
	}

	t.Run("signature falls back to sender_name", func(t *testing.T) {
		c := content
		c.FrontMatter.SenderName = "Jordan Example"
		c.FrontMatter.Signature = ""
		out, err := domain.CoverLetterTemplateData(c)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if sig := m["letter"].(map[string]any)["signature"]; sig != "Jordan Example" {
			t.Errorf("signature = %v, want Jordan Example", sig)
		}
	})

	t.Run("explicit signature overrides sender_name", func(t *testing.T) {
		c := content
		c.FrontMatter.SenderName = "Jordan Example"
		c.FrontMatter.Signature = "J. Example"
		out, err := domain.CoverLetterTemplateData(c)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if sig := m["letter"].(map[string]any)["signature"]; sig != "J. Example" {
			t.Errorf("signature = %v, want J. Example", sig)
		}
	})

	t.Run("nil blocks encodes as empty array", func(t *testing.T) {
		c := content
		c.Blocks = nil
		out, err := domain.CoverLetterTemplateData(c)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(m["blocks"], []any{}) {
			t.Errorf("blocks = %v, want []", m["blocks"])
		}
	})
}
