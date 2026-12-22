package domain

import (
	"reflect"
	"testing"
)

func highlightList(idText ...string) []any {
	out := []any{}
	for i := 0; i < len(idText); i += 2 {
		out = append(out, map[string]any{"id": idText[i], "text": idText[i+1]})
	}
	return out
}

// The first five cases are the profile-write.v1 section 3.4 example table.
func TestMergeHighlights(t *testing.T) {
	stored := highlightList("A", "a", "B", "b", "C", "c")
	for name, tc := range map[string]struct {
		sent    []any
		removed []string
		want    []any
	}{
		"text update":          {sent: highlightList("B", "new text"), want: highlightList("A", "a", "B", "new text", "C", "c")},
		"partial list and new": {sent: highlightList("B", "b", "", "d"), want: highlightList("A", "a", "B", "b", "C", "c", "", "d")},
		"full list reorders":   {sent: highlightList("C", "c", "A", "a", "B", "b"), want: highlightList("C", "c", "A", "a", "B", "b")},
		"full list of survivors places new": {
			sent: highlightList("C", "c", "", "d", "A", "a"), removed: []string{"B"},
			want: highlightList("C", "c", "", "d", "A", "a"),
		},
		"removal only": {removed: []string{"B"}, want: highlightList("A", "a", "C", "c")},
		"nothing sent": {want: stored},
		"partial list never reorders": {
			sent: highlightList("C", "c2", "A", "a2"), want: highlightList("A", "a2", "B", "b", "C", "c2"),
		},
		"removal with a partial list": {
			sent: highlightList("B", "b2"), removed: []string{"C"}, want: highlightList("A", "a", "B", "b2"),
		},
		"removal with a partial list never reorders": {
			sent: highlightList("C", "c", "", "d"), removed: []string{"B"}, want: highlightList("A", "a", "C", "c", "", "d"),
		},
		"new ones keep request order": {
			sent: highlightList("", "d", "A", "a", "", "e"), want: highlightList("A", "a", "B", "b", "C", "c", "", "d", "", "e"),
		},
		"every highlight removed": {removed: []string{"A", "B", "C"}, want: highlightList()},
		"all removed and replaced": {
			sent: highlightList("", "d"), removed: []string{"A", "B", "C"}, want: highlightList("", "d"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := MergeHighlights(stored, tc.sent, tc.removed); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("merged = %v, want %v", got, tc.want)
			}
		})
	}
	if !reflect.DeepEqual(stored, highlightList("A", "a", "B", "b", "C", "c")) {
		t.Errorf("the stored list was changed: %v", stored)
	}
}
