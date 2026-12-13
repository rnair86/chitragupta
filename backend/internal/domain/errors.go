// Package domain holds the entities, errors and ports every other layer depends on.
package domain

import "errors"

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
