package domain

import (
	"encoding/json"
	"errors"
	"fmt"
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
