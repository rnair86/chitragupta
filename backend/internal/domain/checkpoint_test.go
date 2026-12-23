package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestValidateCheckpointNameTrimsAndAcceptsTheLongestName(t *testing.T) {
	longest := strings.Repeat("é", 100)
	for raw, want := range map[string]string{"  Before rewrite \t": "Before rewrite", " " + longest + " ": longest} {
		got, err := domain.ValidateCheckpointName(raw)
		if err != nil || got != want {
			t.Errorf("ValidateCheckpointName(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestValidateCheckpointNameRejects(t *testing.T) {
	for label, raw := range map[string]string{
		"empty":          "",
		"blank":          "   ",
		"too long":       strings.Repeat("é", 101),
		"two lines":      "a\nb",
		"bidi override":  "a\u202eb",
		"line separator": "a\u2028b",
		"invalid utf-8":  "a\xffb",
	} {
		got, err := domain.ValidateCheckpointName(raw)
		var de *domain.Error
		if !errors.As(err, &de) || got != "" {
			t.Errorf("%s: got %q, %v; want a refusal", label, got, err)
			continue
		}
		if de.Code != "invalid_input" || len(de.Details) != 1 || de.Details[0].Field != "name" {
			t.Errorf("%s: error = %+v", label, de)
		}
	}
}

func TestCheckpointLimitErrorIsAConflictNamingTheField(t *testing.T) {
	err := domain.CheckpointLimitError()
	var de *domain.Error
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &de) {
		t.Fatalf("error = %v, want a coded conflict", err)
	}
	if de.Code != "conflict" || de.Message != "A revision can have at most 50 checkpoints" || de.Details[0].Field != "name" {
		t.Errorf("error = %+v", de)
	}
}
