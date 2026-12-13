package domain

// DocumentKind is what a document, and a template that prints it, is for.
type DocumentKind string

const (
	DocumentResume      DocumentKind = "resume"
	DocumentCoverLetter DocumentKind = "cover_letter"
)
