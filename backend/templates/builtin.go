// Package templates holds the built-in Typst templates. It is data: the composition root hands
// the bundle to the application, which versions it at startup (design §7.2).
package templates

import (
	_ "embed"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var (
	//go:embed resume-classic/main.typ
	classicSource []byte
	//go:embed resume-classic/theme.json
	classicTheme []byte
	//go:embed cover-letter-classic/main.typ
	coverLetterClassicSource []byte
	//go:embed cover-letter-classic/theme.json
	coverLetterClassicTheme []byte
)

// Builtins returns the templates this binary ships, keyed by their stable builtin_key.
func Builtins() []domain.BuiltinTemplate {
	return []domain.BuiltinTemplate{
		{
			Key:          domain.BuiltinResumeKey,
			Kind:         domain.DocumentResume,
			Name:         "Classic",
			Source:       classicSource,
			DefaultTheme: classicTheme,
		},
		{
			Key:          domain.BuiltinCoverLetterKey,
			Kind:         domain.DocumentCoverLetter,
			Name:         "Classic",
			Source:       coverLetterClassicSource,
			DefaultTheme: coverLetterClassicTheme,
		},
	}
}
