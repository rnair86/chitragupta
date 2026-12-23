package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestSectionTitle(t *testing.T) {
	long := strings.Repeat("é", 200)
	for _, c := range []struct{ name, in, want string }{
		{"trimmed", "  Conference Talks \t", "Conference Talks"},
		{"one character", "a", "a"},
		{"200 characters, not bytes", long, long},
		{"outer newline is trimmed", "Talks\n", "Talks"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := SectionTitle("title", nil, c.in)
			if err != nil || got != c.want {
				t.Fatalf("SectionTitle(%q) = %q, %v, want %q", c.in, got, err, c.want)
			}
		})
	}
	for name, in := range map[string]string{
		"empty": "", "blank": "   ", "two lines": "a\nb", "carriage return": "a\rb", "201 characters": long + "a",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := SectionTitle("title", nil, in)
			var coded *Error
			if !errors.Is(err, ErrInvalidInput) || !errors.As(err, &coded) || coded.Details[0].Field != "title" {
				t.Fatalf("SectionTitle(%q) error = %v, want invalid_input on title", in, err)
			}
		})
	}
}

func TestSectionSlug(t *testing.T) {
	fifty := strings.Repeat("a", 50)
	for _, c := range []struct {
		name, title, want string
		used              []string
	}{
		{"words", "Conference Talks", "conference-talks", nil},
		{"runs collapse and edges trim", "  --R&D /  Labs!-- ", "r-d-labs", nil},
		{"digits stay", "Web 2.0", "web-2-0", nil},
		{"non-ASCII is outside a-z0-9", "Caf\u00e9 \u00dcber", "caf-ber", nil},
		// The Kelvin sign lowercases to "k" under Unicode rules; only ASCII letters are lowercased.
		{"only ASCII letters lowercase", "\u212Aelvin", "elvin", nil},
		{"nothing usable", "\u65e5\u672c\u8a9e", "section", nil},
		{"cut to 50", fifty + "bcd", fifty, nil},
		{"trim again after the cut", strings.Repeat("a", 49) + " b", strings.Repeat("a", 49), nil},
		{"used slug", "Work", "work-2", []string{"work"}},
		{"next free suffix", "Work", "work-4", []string{"work", "work-2", "work-3"}},
		{"gap is filled", "Work", "work-2", []string{"work", "work-3"}},
		{"empty title slug suffixes", "!!", "section-2", []string{"section"}},
		{"suffix follows the 50 cut", fifty, fifty + "-2", []string{fifty}},
	} {
		t.Run(c.name, func(t *testing.T) {
			used := map[string]bool{}
			for _, s := range c.used {
				used[s] = true
			}
			if got := SectionSlug(c.title, used); got != c.want {
				t.Errorf("SectionSlug(%q, %v) = %q, want %q", c.title, c.used, got, c.want)
			}
		})
	}
}
