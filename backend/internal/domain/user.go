package domain

import (
	"fmt"
	"time"
	"unicode/utf8"
)

// Role identifies whether a user is the system administrator or a regular member.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

const (
	MinUsernameLength = 3
	MaxUsernameLength = 32
	MinPasswordLength = 12
)

// User is an account in Chitragupta. PasswordHash holds an encoded verifier, never plaintext.
type User struct {
	ID                 string
	Username           string
	PasswordHash       string
	Role               Role
	MustChangePassword bool
	DisabledAt         *time.Time
	CanEditTemplates   bool
	CreatedAt          time.Time
}

// Session represents an authenticated browser session. TokenHash holds the SHA-256 digest of the token.
type Session struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// ValidateUsername checks that username matches [a-z0-9_.-]{3,32} without folding case.
func ValidateUsername(username string) error {
	if len(username) < MinUsernameLength || len(username) > MaxUsernameLength {
		return fmt.Errorf("username must be %d to %d characters from a-z, 0-9, _ . -: %w",
			MinUsernameLength, MaxUsernameLength, ErrInvalidInput)
	}
	for i := range len(username) {
		c := username[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '_' && c != '.' && c != '-' {
			return fmt.Errorf("username must be %d to %d characters from a-z, 0-9, _ . -: %w",
				MinUsernameLength, MaxUsernameLength, ErrInvalidInput)
		}
	}
	return nil
}

// ValidatePassword checks that password is valid UTF-8 and at least 12 characters long.
// Passwords are never trimmed.
func ValidatePassword(password string) error {
	if !utf8.ValidString(password) {
		return fmt.Errorf("password must be valid UTF-8: %w", ErrInvalidInput)
	}
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters: %w", MinPasswordLength, ErrInvalidInput)
	}
	return nil
}

// ValidateRole checks that role is admin or user.
func ValidateRole(role Role) error {
	if role != RoleAdmin && role != RoleUser {
		return fmt.Errorf("invalid role %q: %w", role, ErrInvalidInput)
	}
	return nil
}
