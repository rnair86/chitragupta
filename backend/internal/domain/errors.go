// Package domain holds the entities, errors and ports every other layer depends on.
package domain

import (
	"errors"
	"strconv"
	"strings"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalidInput = errors.New("invalid input")
	ErrForbidden    = errors.New("forbidden")
	ErrUnauthorized = errors.New("unauthorized")
)

// Error carries the contract codes that have no sentinel (design 9.2).
type Error struct {
	Code    string
	Message string
	Details []Detail
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Detail uses pointers for numbers so that a real zero is not omitted.
type Detail struct {
	Index       *int   `json:"index,omitempty"`
	Field       string `json:"field,omitempty"`
	Message     string `json:"message,omitempty"`
	Category    string `json:"category,omitempty"`
	RetryAfterS *int   `json:"retry_after_s,omitempty"`
}

// BracketIndexes moves each detail's list position into its field path, as a single-item write
// reports it: data.highlights[1].text, with no index (profile-write.v1 section 6).
func (e *Error) BracketIndexes() {
	for i, detail := range e.Details {
		if detail.Index == nil {
			continue
		}
		at := "[" + strconv.Itoa(*detail.Index) + "]"
		if rest, ok := strings.CutPrefix(detail.Field, "data.highlights"); ok {
			e.Details[i].Field = "data.highlights" + at + rest
		} else {
			e.Details[i].Field = detail.Field + at
		}
		e.Details[i].Index = nil
	}
}

// AtBasics places err's details under the batch's basics object, which has no index: a list position
// is bracketed after the list's name, as in basics.links[1].url (profile-write.v1 section 6).
func AtBasics(err error) error {
	var coded *Error
	if !errors.As(err, &coded) {
		return err
	}
	for i, detail := range coded.Details {
		field := detail.Field
		if detail.Index != nil {
			list, rest, nested := strings.Cut(field, ".")
			field = list + "[" + strconv.Itoa(*detail.Index) + "]"
			if nested {
				field += "." + rest
			}
		}
		coded.Details[i].Field = "basics." + field
		coded.Details[i].Index = nil
	}
	return err
}

// AtBatchIndex places err's details at item index of the batch list: the field gains the list name
// and Index names the item. An error without a coded Error is returned as it is.
func AtBatchIndex(err error, list string, index int) error {
	var coded *Error
	if !errors.As(err, &coded) {
		return err
	}
	coded.BracketIndexes()
	for i := range coded.Details {
		coded.Details[i].Field = list + "." + coded.Details[i].Field
		coded.Details[i].Index = &index
	}
	return err
}
