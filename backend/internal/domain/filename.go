package domain

import "strings"

const maxFilenameBase = 80

// PDFFilename builds the download name from a revision's frozen title (render_document.v1
// section 5.2). It keeps ASCII letters, digits, '-' and '_' only, so it is safe in a header.
func PDFFilename(title string) string {
	var b strings.Builder
	space := false
	for i := range len(title) {
		c := title[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			space = true
			continue
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			continue
		}
		if space {
			b.WriteByte('-')
			space = false
		}
		b.WriteByte(c)
	}
	base := b.String()
	for strings.Contains(base, "--") {
		base = strings.ReplaceAll(base, "--", "-")
	}
	base = strings.Trim(base, "-_")
	if len(base) > maxFilenameBase {
		base = strings.TrimRight(base[:maxFilenameBase], "-_")
	}
	if base == "" {
		base = "resume"
	}
	return base + ".pdf"
}
