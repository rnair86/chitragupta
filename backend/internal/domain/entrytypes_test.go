package domain

import (
	"reflect"
	"testing"
)

func TestDecodeTypedViewWork(t *testing.T) {
	data, err := ValidateEntryData(EntryTypeWork, decodeData(t, `{
		"name": "Example Robotics", "position": "Data Engineer", "startDate": "2022-03",
		"highlights": [{"id": "01960a3e-a000-7c00-8000-000000000301", "text": "Cut batch time."}]
	}`))
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	got, err := DecodeTypedView(EntryTypeWork, data)
	if err != nil {
		t.Fatalf("DecodeTypedView: %v", err)
	}
	want := WorkEntry{
		Name: "Example Robotics", Position: "Data Engineer", StartDate: "2022-03",
		Highlights: []Highlight{{ID: "01960a3e-a000-7c00-8000-000000000301", Text: "Cut batch time."}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DecodeTypedView = %#v, want %#v", got, want)
	}
}

func TestDecodeTypedViewEachHandWrittenType(t *testing.T) {
	cases := []struct {
		typ  EntryType
		data string
		want any
	}{
		{EntryTypeEducation, `{"institution":"State U","courses":["Databases"]}`, EducationEntry{Institution: "State U", Courses: []string{"Databases"}}},
		{EntryTypeProject, `{"name":"Atlas","status":"active","keywords":["Go"]}`, ProjectEntry{Name: "Atlas", Status: "active", Keywords: []string{"Go"}}},
		{EntryTypeSkill, `{"name":"Data","keywords":["SQL"]}`, SkillEntry{Name: "Data", Keywords: []string{"SQL"}}},
	}
	for _, tc := range cases {
		data, err := ValidateEntryData(tc.typ, decodeData(t, tc.data))
		if err != nil {
			t.Fatalf("%s: ValidateEntryData: %v", tc.typ, err)
		}
		got, err := DecodeTypedView(tc.typ, data)
		if err != nil {
			t.Fatalf("%s: DecodeTypedView: %v", tc.typ, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: DecodeTypedView = %#v, want %#v", tc.typ, got, tc.want)
		}
	}
}

func TestDecodeTypedViewRejectsDataOutsideTheType(t *testing.T) {
	if _, err := DecodeTypedView(EntryTypeSkill, map[string]any{"name": "Data", "keywords": "SQL"}); err == nil {
		t.Error("a string keywords value decoded into SkillEntry")
	}
	if _, err := DecodeTypedView(EntryTypeSkill, map[string]any{"name": "Data", "level_of": "x"}); err == nil {
		t.Error("an unknown key decoded into SkillEntry")
	}
	if _, err := DecodeTypedView(EntryTypeWork, map[string]any{"position": "B", "startDate": "2020"}); err == nil {
		t.Error("work data without a name decoded")
	}
}

func TestDecodeTypedViewSkipsDefinitionOnlyTypes(t *testing.T) {
	got, err := DecodeTypedView(EntryTypeAward, map[string]any{"title": "Prize"})
	if err != nil || got != nil {
		t.Errorf("DecodeTypedView(award) = %#v, %v; want nil, nil", got, err)
	}
}
