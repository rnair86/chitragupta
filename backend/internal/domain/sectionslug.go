package domain

import (
	"strconv"
	"strings"
)

// Section rules from profile-write.v1 section 3.2, shared by the browser and MCP writes.
const (
	maxSectionTitleLen = 200
	maxSectionSlugLen  = 50
	// MaxLiveSections is checked only when a section is created; restore can leave more.
	MaxLiveSections = 50
)

// SectionTitle trims a section title and checks that it is one line of 1 to 200 characters.
// field and index name the input in the error.
func SectionTitle(field string, index *int, value string) (string, error) {
	title, err := entryString(field, index, value, maxSectionTitleLen, true)
	if err != nil {
		return "", err
	}
	if title == nil {
		return "", InvalidField(field, index, "is required")
	}
	return title.(string), nil
}

// SectionSlug derives a section's slug from its title and suffixes it until it is not in used.
// used holds every slug the member has had, on live and deleted sections.
func SectionSlug(title string, used map[string]bool) string {
	var b strings.Builder
	gap := false
	for _, r := range title {
		// ASCII only: Unicode lowercasing would turn characters such as the Kelvin sign into letters.
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		b.WriteRune(r)
	}
	base := b.String()
	base = strings.TrimRight(base[:min(len(base), maxSectionSlugLen)], "-")
	if base == "" {
		base = "section"
	}
	slug := base
	for n := 2; used[slug]; n++ {
		slug = base + "-" + strconv.Itoa(n)
	}
	return slug
}
