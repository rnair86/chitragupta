package domain

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxCheckpointNameRunes is the longest checkpoint name, counted in Unicode code points after trimming.
	MaxCheckpointNameRunes = 100
	// MaxCheckpointsPerRevision bounds the rows one revision can carry, so history reads stay bounded.
	MaxCheckpointsPerRevision = 50
)

// ValidateCheckpointName trims first, so the length and character rules apply to what is stored. A name is
// one line: control characters, line and paragraph separators and bidirectional overrides are refused,
// the same set a token name refuses.
func ValidateCheckpointName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxCheckpointNameRunes ||
		strings.IndexFunc(name, isDisallowedTokenNameRune) >= 0 {
		return "", &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "name", Message: "Use 1 to 100 characters on one line"}},
		}
	}
	return name, nil
}

// CheckpointLimitError is the 409 returned when a revision already holds MaxCheckpointsPerRevision.
func CheckpointLimitError() error {
	return fmt.Errorf("revision checkpoint limit: %w %w", ErrConflict, &Error{
		Code:    "conflict",
		Message: fmt.Sprintf("A revision can have at most %d checkpoints", MaxCheckpointsPerRevision),
		Details: []Detail{{Field: "name", Message: "Checkpoint limit reached for this revision"}},
	})
}
