package domain

import (
	"encoding/json"
	"time"
)

// DocumentKind is what a document, and a template that prints it, is for.
type DocumentKind string

const (
	DocumentResume      DocumentKind = "resume"
	DocumentCoverLetter DocumentKind = "cover_letter"
)

// BuiltinResumeKey is the built-in template new resumes use in 1.0 (design 7.1).
const BuiltinResumeKey = "resume-classic"

// BuiltinCoverLetterKey is the built-in template new cover letters use in 1.0 (design 7.1).
const BuiltinCoverLetterKey = "cover-letter-classic"

// CreatedByAgent marks revisions written through an API token, CreatedByUser those saved in the browser.
const (
	CreatedByAgent = "agent"
	CreatedByUser  = "user"
)

// Document is the head of a saved document. It changes only when a revision is appended.
type Document struct {
	ID                 string
	UserID             string
	Kind               DocumentKind
	Title              string
	Company            string
	Role               string
	JDText             string
	TemplateID         string
	TemplateVersion    int
	ThemeOverridesJSON string
	Version            int
	UpdatedAt          time.Time
}

// DocumentRevision is one immutable save of a document. APITokenID and
// SourceProfileRevisionID are "" when there is none. APITokenName is filled by reads only.
// RequestKey and RequestHash identify a browser save attempt and are "" for other revisions.
// ThemeOverridesJSON is "" on revisions saved before it was stored, which use the head's.
type DocumentRevision struct {
	ID                      string
	DocumentID              string
	Version                 int
	ContentJSON             string
	ContentSchemaVersion    int
	TemplateID              string
	TemplateVersion         int
	ThemeSnapshotJSON       string
	SourceProfileRevisionID string
	CreatedBy               string
	APITokenID              string
	APITokenName            string
	CreatedAt               time.Time
	RequestKey              string
	RequestHash             string
	ThemeOverridesJSON      string
}

// IdempotencyRecord is the stored answer to one write call, keyed by token and key.
type IdempotencyRecord struct {
	APITokenID  string
	Key         string
	Tool        string
	RequestHash string
	Response    []byte
	CreatedAt   time.Time
}

// SaveOutcome says which target a save ran (save_resume.v1 section 2.2).
type SaveOutcome string

const (
	OutcomeCreated  SaveOutcome = "created"
	OutcomeAppended SaveOutcome = "appended"
	OutcomeCopied   SaveOutcome = "copied"
	// OutcomeRestored is answered by browser restore only (rest-routes.md section 10.5).
	OutcomeRestored SaveOutcome = "restored"
)

// DocumentList is the list_documents answer (save_resume.v1 section 5).
type DocumentList struct {
	Documents []DocumentHead `json:"documents"`
}

// DocumentView is the get_document answer (save_resume.v1 section 6).
type DocumentView struct {
	Document  DocumentDetail `json:"document"`
	Revision  RevisionDetail `json:"revision"`
	Revisions []RevisionMeta `json:"revisions"`
}

// DocumentDetail is a head with its job description.
type DocumentDetail struct {
	DocumentHead
	JDText string `json:"jd_text"`
}

// RevisionDetail is a revision with its frozen content and theme, as stored.
type RevisionDetail struct {
	RevisionMeta
	Content json.RawMessage `json:"content"`
	Theme   json.RawMessage `json:"theme"`
}

// The REST reads add fields that the MCP reads and the save_resume result must not carry
// (rest-routes.md section 11.3), so they have their own shapes.

// TemplateRefWithLatest adds the newest version of the document's template on this server.
type TemplateRefWithLatest struct {
	TemplateRef
	LatestVersion int `json:"latest_version"`
}

// DocumentHeadWithLatest is a listed document. Its Template hides the embedded head's.
type DocumentHeadWithLatest struct {
	DocumentHead
	Template TemplateRefWithLatest `json:"template"`
}

// DocumentListWithLatest is the GET /documents answer.
type DocumentListWithLatest struct {
	Documents []DocumentHeadWithLatest `json:"documents"`
}

// DocumentDetailWithTheme is a head with its job description and theme overrides.
type DocumentDetailWithTheme struct {
	DocumentHeadWithLatest
	JDText         string          `json:"jd_text"`
	ThemeOverrides json.RawMessage `json:"theme_overrides"`
}

// RevisionDetailWithTheme adds what the theme panel and the older-toolchain notice read.
type RevisionDetailWithTheme struct {
	RevisionDetail
	ThemeOverrides       json.RawMessage `json:"theme_overrides"`
	TemplateDefaultTheme json.RawMessage `json:"template_default_theme"`
	ToolchainStale       bool            `json:"toolchain_stale"`
}

// DocumentViewWithTheme is the GET /documents/{document_id} answer.
type DocumentViewWithTheme struct {
	Document  DocumentDetailWithTheme `json:"document"`
	Revision  RevisionDetailWithTheme `json:"revision"`
	Revisions []RevisionMeta          `json:"revisions"`
}

// SaveResumeResult is the save_resume answer (save_resume.v1 section 4), the save_cover_letter
// answer (save_cover_letter.v1 section 3) and the browser document write result (rest-routes.md
// section 10.5).
type SaveResumeResult struct {
	Outcome  SaveOutcome  `json:"outcome"`
	Document DocumentHead `json:"document"`
	Revision RevisionMeta `json:"revision"`
}

// DocumentHead is the shared document shape (save_resume.v1 section 7.1).
type DocumentHead struct {
	ID        string       `json:"id"`
	Kind      DocumentKind `json:"kind"`
	Title     string       `json:"title"`
	Company   string       `json:"company"`
	Role      string       `json:"role"`
	Template  TemplateRef  `json:"template"`
	Version   int          `json:"version"`
	UpdatedAt string       `json:"updated_at"`
}

// TemplateRef names the template version a document is on. BuiltinKey is nil for custom templates.
type TemplateRef struct {
	ID         string  `json:"id"`
	BuiltinKey *string `json:"builtin_key"`
	Name       string  `json:"name"`
	Version    int     `json:"version"`
}

// RevisionMeta is the shared revision shape (save_resume.v1 section 7.2).
type RevisionMeta struct {
	ID                      string              `json:"id"`
	Version                 int                 `json:"version"`
	ContentSchemaVersion    int                 `json:"content_schema_version"`
	Template                RevisionTemplateRef `json:"template"`
	SourceProfileRevisionID *string             `json:"source_profile_revision_id"`
	CreatedBy               string              `json:"created_by"`
	APITokenID              *string             `json:"api_token_id"`
	APITokenName            *string             `json:"api_token_name"`
	CreatedAt               string              `json:"created_at"`
}

// RevisionTemplateRef is the template version a revision froze.
type RevisionTemplateRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}
