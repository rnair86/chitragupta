package domain

import (
	"errors"
	"testing"
)

func TestDisplayFlagsCheck(t *testing.T) {
	str := func(s string) *string { return &s }
	yes, no := true, false
	cases := []struct {
		name  string
		flags DisplayFlags
		typ   EntryType
		field string // "" when the flags are accepted
	}{
		{"nothing sent", DisplayFlags{}, EntryTypeEducation, ""},
		{"compact work", DisplayFlags{DisplayStyle: str("compact")}, EntryTypeWork, ""},
		{"full volunteer", DisplayFlags{DisplayStyle: str("full")}, EntryTypeVolunteer, ""},
		{"featured skill", DisplayFlags{IsFeatured: &yes}, EntryTypeSkill, ""},
		{"style on a skill", DisplayFlags{DisplayStyle: str("full")}, EntryTypeSkill, "display_style"},
		{"featured false on work", DisplayFlags{IsFeatured: &no}, EntryTypeWork, "is_featured"},
		{"unknown style", DisplayFlags{DisplayStyle: str("short")}, EntryTypeWork, "display_style"},
		{"empty style", DisplayFlags{DisplayStyle: str("")}, EntryTypeWork, "display_style"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.flags.Check(tc.typ)
			if tc.field == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			var de *Error
			if !errors.As(err, &de) || de.Code != "invalid_input" || de.Details[0].Field != tc.field {
				t.Fatalf("err = %v, want invalid_input on %s", err, tc.field)
			}
		})
	}
}

func TestDisplayFlagsApplyKeepsWhatWasLeftOut(t *testing.T) {
	stored := ProfileEntry{DisplayStyle: "compact", IsFeatured: true}
	if got := (DisplayFlags{}).Apply(stored); got.DisplayStyle != "compact" || !got.IsFeatured {
		t.Errorf("no flags changed the entry: %+v", got)
	}
	full, no := "full", false
	if got := (DisplayFlags{DisplayStyle: &full, IsFeatured: &no}).Apply(stored); got.DisplayStyle != "full" || got.IsFeatured {
		t.Errorf("sent flags not applied: %+v", got)
	}
}
