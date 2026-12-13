package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateUsername(t *testing.T) {
	valid := []string{
		"abc",
		"admin",
		"user_1.2-3",
		strings.Repeat("a", 32),
		"012",
		"...",
		"---",
		"___",
	}
	for _, u := range valid {
		if err := ValidateUsername(u); err != nil {
			t.Errorf("ValidateUsername(%q) = %v, want nil", u, err)
		}
	}

	invalid := []string{
		"",
		"ab",
		strings.Repeat("a", 33),
		"Admin",
		"ADMIN",
		"user name",
		"user@host",
		"user/name",
		"üser",
	}
	for _, u := range invalid {
		err := ValidateUsername(u)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidateUsername(%q) = %v, want ErrInvalidInput", u, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	valid := []string{
		"123456789012",
		"correct horse battery",
		"            ", // spaces are not trimmed
		strings.Repeat("é", 12),
	}
	for _, p := range valid {
		if err := ValidatePassword(p); err != nil {
			t.Errorf("ValidatePassword(%q) = %v, want nil", p, err)
		}
	}

	invalid := []string{
		"",
		"short",
		"12345678901",
		strings.Repeat("é", 11),
		string([]byte{0xff, 0xfe, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l'}),
	}
	for _, p := range invalid {
		err := ValidatePassword(p)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidatePassword(%q) = %v, want ErrInvalidInput", p, err)
		}
	}
}

func TestValidateRole(t *testing.T) {
	for _, r := range []Role{RoleAdmin, RoleUser} {
		if err := ValidateRole(r); err != nil {
			t.Errorf("ValidateRole(%q) = %v, want nil", r, err)
		}
	}
	for _, r := range []Role{"", "superadmin", "ADMIN"} {
		if err := ValidateRole(r); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidateRole(%q) = %v, want ErrInvalidInput", r, err)
		}
	}
}
