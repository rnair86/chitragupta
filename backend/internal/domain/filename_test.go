package domain_test

import (
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestPDFFilename(t *testing.T) {
	cases := []struct{ title, want string }{
		{"Acme Corp - Senior Data Engineer", "Acme-Corp-Senior-Data-Engineer.pdf"},
		{"   / !? ", "resume.pdf"},
		{"", "resume.pdf"},
		{"../../etc/passwd", "etcpasswd.pdf"},
		{"a\r\nContent-Type: text/html", "a-Content-Type-texthtml.pdf"},
		{"Résumé 2026", "Rsum-2026.pdf"},
		{"__x__", "x.pdf"},
		{strings.Repeat("a", 79) + "-bbb", strings.Repeat("a", 79) + ".pdf"},
		{strings.Repeat("z", 200), strings.Repeat("z", 80) + ".pdf"},
	}
	for _, c := range cases {
		if got := domain.PDFFilename(c.title); got != c.want {
			t.Errorf("PDFFilename(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestPDFFilenameForKind(t *testing.T) {
	cases := []struct {
		kind  domain.DocumentKind
		title string
		want  string
	}{
		{domain.DocumentResume, "", "resume.pdf"},
		{domain.DocumentResume, "   / !? ", "resume.pdf"},
		{domain.DocumentResume, "日本語", "resume.pdf"},
		{domain.DocumentResume, "Acme Corp - Eng", "Acme-Corp-Eng.pdf"},
		{domain.DocumentCoverLetter, "", "cover-letter.pdf"},
		{domain.DocumentCoverLetter, "   / !? ", "cover-letter.pdf"},
		{domain.DocumentCoverLetter, "日本語", "cover-letter.pdf"},
		{domain.DocumentCoverLetter, "Acme Corp - Cover Letter", "Acme-Corp-Cover-Letter.pdf"},
	}
	for _, c := range cases {
		if got := domain.PDFFilenameForKind(c.kind, c.title); got != c.want {
			t.Errorf("PDFFilenameForKind(%q, %q) = %q, want %q", c.kind, c.title, got, c.want)
		}
	}
}
