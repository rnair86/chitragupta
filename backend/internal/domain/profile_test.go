package domain

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDefaultSectionsOrderAndTypes(t *testing.T) {
	got := DefaultSections()
	want := []struct {
		slug      string
		title     string
		entryType EntryType
	}{
		{"work", "Work", EntryTypeWork},
		{"education", "Education", EntryTypeEducation},
		{"projects", "Projects", EntryTypeProject},
		{"skills", "Skills", EntryTypeSkill},
		{"certificates", "Certificates", EntryTypeCertificate},
		{"awards", "Awards", EntryTypeAward},
		{"publications", "Publications", EntryTypePublication},
		{"volunteer", "Volunteer", EntryTypeVolunteer},
		{"languages", "Languages", EntryTypeLanguage},
		{"interests", "Interests", EntryTypeInterest},
	}
	if len(got) != len(want) {
		t.Fatalf("DefaultSections() len = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		s := got[i]
		if s.Slug != w.slug || s.Title != w.title || s.EntryType != w.entryType || s.SortOrder != i {
			t.Errorf("DefaultSections()[%d] = %+v, want slug=%q title=%q entryType=%q sortOrder=%d",
				i, s, w.slug, w.title, w.entryType, i)
		}
		if s.IsCustom || s.IsHidden {
			t.Errorf("DefaultSections()[%d] should be standard and visible: %+v", i, s)
		}
	}
}

func TestFieldDefinitionsCoverAllElevenEntryTypes(t *testing.T) {
	defs := FieldDefinitions()
	wantTypes := []EntryType{
		EntryTypeWork,
		EntryTypeEducation,
		EntryTypeProject,
		EntryTypeSkill,
		EntryTypeCertificate,
		EntryTypeAward,
		EntryTypePublication,
		EntryTypeVolunteer,
		EntryTypeLanguage,
		EntryTypeInterest,
		EntryTypeGeneric,
	}
	if len(defs) != len(wantTypes) {
		t.Fatalf("FieldDefinitions() len = %d, want %d", len(defs), len(wantTypes))
	}
	for _, et := range wantTypes {
		def, ok := FieldDefinitionFor(et)
		if !ok {
			t.Fatalf("missing field definition for %q", et)
		}
		if def.EntryType != et {
			t.Errorf("definition entry_type = %q, want %q", def.EntryType, et)
		}
		if len(def.Fields) == 0 {
			t.Errorf("definition for %q has no fields", et)
		}
	}

	// Generic is reserved for custom sections and not in DefaultSections.
	for _, s := range DefaultSections() {
		if s.EntryType == EntryTypeGeneric {
			t.Errorf("generic entry type must not appear in DefaultSections")
		}
	}
}

func TestHandWrittenEntryStructsMatchFieldDefinitions(t *testing.T) {
	cases := []struct {
		entryType EntryType
		sample    any
	}{
		{EntryTypeWork, WorkEntry{}},
		{EntryTypeEducation, EducationEntry{}},
		{EntryTypeProject, ProjectEntry{}},
		{EntryTypeSkill, SkillEntry{}},
	}

	for _, tc := range cases {
		def, ok := FieldDefinitionFor(tc.entryType)
		if !ok {
			t.Fatalf("missing field definition for %q", tc.entryType)
		}
		var defKeys []string
		for _, f := range def.Fields {
			defKeys = append(defKeys, f.Key)
		}
		slices.Sort(defKeys)

		typ := reflect.TypeOf(tc.sample)
		var structKeys []string
		hasCustom := false
		for i := range typ.NumField() {
			tag := typ.Field(i).Tag.Get("json")
			key, _, _ := strings.Cut(tag, ",")
			if key == "" || key == "-" {
				continue
			}
			if key == "custom" {
				hasCustom = true
				continue
			}
			structKeys = append(structKeys, key)
		}
		slices.Sort(structKeys)

		if !hasCustom {
			t.Errorf("%s struct is missing json:\"custom\" field", tc.entryType)
		}
		if !slices.Equal(structKeys, defKeys) {
			t.Errorf("%s struct keys %v != definition keys %v", tc.entryType, structKeys, defKeys)
		}
	}
}

func TestNewDefaultSectionsForUserOwnsTenFreshSections(t *testing.T) {
	first, second := NewDefaultSectionsForUser("user-1"), NewDefaultSectionsForUser("user-1")
	if len(first) != 10 || first[0].Slug != "work" || first[9].Slug != "interests" {
		t.Fatalf("sections = %+v", first)
	}
	ids := map[string]bool{}
	for i, s := range append(first, second...) {
		if s.UserID != "user-1" || s.ID == "" || ids[s.ID] || s.SortOrder != i%10 || s.IsCustom || s.IsHidden {
			t.Errorf("section %d = %+v", i, s)
		}
		ids[s.ID] = true
	}
}

func TestDefaultSectionsReturnsACopy(t *testing.T) {
	DefaultSections()[0].Slug = "changed"
	if got := DefaultSections()[0].Slug; got != "work" {
		t.Errorf("first default slug = %q after a caller changed its copy", got)
	}
}
