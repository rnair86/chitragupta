package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"uuid"
)

func TestDetailKeepsZeroValues(t *testing.T) {
	zero := 0
	cases := map[string]struct {
		detail Detail
		want   string
	}{
		"first item":  {Detail{Index: &zero, Field: "name"}, `{"index":0,"field":"name"}`},
		"retry now":   {Detail{RetryAfterS: &zero}, `{"retry_after_s":0}`},
		"all omitted": {Detail{}, `{}`},
	}
	for name, tc := range cases {
		got, err := json.Marshal(tc.detail)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s = %s (%v), want %s", name, got, err, tc.want)
		}
	}
}

func TestCodedErrorSurvivesWrapping(t *testing.T) {
	err := fmt.Errorf("exporting: %w", &Error{Code: "busy", Message: "try again"})
	var coded *Error
	if !errors.As(err, &coded) || coded.Code != "busy" || coded.Error() != "busy: try again" {
		t.Errorf("got %v", err)
	}
}

func TestSentinelsAreDistinct(t *testing.T) {
	sentinels := []error{ErrNotFound, ErrConflict, ErrInvalidInput, ErrForbidden, ErrUnauthorized}
	for i, a := range sentinels {
		for j, b := range sentinels {
			if errors.Is(a, b) != (i == j) {
				t.Errorf("errors.Is(%v, %v) = %v", a, b, i != j)
			}
		}
	}
}

func TestNewIDIsSortableUUIDv7(t *testing.T) {
	first, second := NewID(), NewID()
	for _, id := range []string{first, second} {
		parsed, err := uuid.Parse(id)
		if err != nil || parsed.String() != id || id[14] != '7' {
			t.Errorf("%q is not a canonical UUIDv7: %v", id, err)
		}
	}
	if first >= second {
		t.Errorf("IDs do not sort in creation order: %s, %s", first, second)
	}
}

func TestBracketIndexes(t *testing.T) {
	index := 2
	for field, want := range map[string]string{
		"remove_highlight_ids": "remove_highlight_ids[2]",
		"data.keywords":        "data.keywords[2]",
		"data.highlights":      "data.highlights[2]",
		"data.highlights.id":   "data.highlights[2].id",
		"data.highlights.text": "data.highlights[2].text",
	} {
		err := &Error{Details: []Detail{{Field: field, Index: &index, Message: "m"}, {Field: "data.name"}}}
		err.BracketIndexes()
		if got := []Detail{{Field: want, Message: "m"}, {Field: "data.name"}}; !reflect.DeepEqual(err.Details, got) {
			t.Errorf("%s = %+v, want %+v", field, err.Details, got)
		}
	}
}

// profile-write.v1 section 6: index names the batch item and nested positions are bracketed.
func TestAtBatchIndex(t *testing.T) {
	nested := 1
	coded := &Error{Code: "invalid_input", Details: []Detail{
		{Field: "data.startDate"},
		{Field: "data.highlights.text", Index: &nested},
	}}
	wrapped := fmt.Errorf("validating: %w %w", ErrInvalidInput, coded)

	err := AtBatchIndex(wrapped, "entries", 3)

	// The same error comes back, so its sentinel still matches.
	if err != wrapped || !errors.Is(err, ErrInvalidInput) {
		t.Errorf("error = %v", err)
	}
	item := 3
	want := []Detail{
		{Field: "entries.data.startDate", Index: &item},
		{Field: "entries.data.highlights[1].text", Index: &item},
	}
	if !reflect.DeepEqual(coded.Details, want) {
		t.Errorf("details = %+v, want %+v", coded.Details, want)
	}
}

func TestAtBatchIndexLeavesOtherErrorsAlone(t *testing.T) {
	for _, err := range []error{nil, errors.New("disk full"), ErrNotFound} {
		if got := AtBatchIndex(err, "entries", 0); got != err {
			t.Errorf("AtBatchIndex(%v) = %v", err, got)
		}
	}
}
