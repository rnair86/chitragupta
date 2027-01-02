package domain

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
)

// SaveCoverLetterSchemaVersion is the save_cover_letter input version this server accepts
// (save_cover_letter.v1 section 2.1).
const SaveCoverLetterSchemaVersion = 1

// SaveCoverLetterTool is the tool name stored with idempotency keys and hashed into request hashes.
const SaveCoverLetterTool = "save_cover_letter"

// SaveCoverLetterRequest is a save_cover_letter input that passed every check that needs no stored
// data. Content is the parsed cover letter; the app replaces Content.Document with the resolved
// head's metadata before saving, because an append may keep metadata the request left out.
type SaveCoverLetterRequest struct {
	DocumentWrite
	Content CoverLetterContent
}

// coverLetterTopKeys is save_cover_letter.v1 section 2.1 in contract order.
var coverLetterTopKeys = []string{
	"schema_version", "idempotency_key", "document_id", "expected_version", "base_document_id",
	"title", "company", "role", "jd_text", "theme_overrides", "markdown",
}

// ParseSaveCoverLetter runs steps 3 to 5 of save_cover_letter.v1 section 2.3 and reports the first
// failure.
func ParseSaveCoverLetter(raw []byte) (SaveCoverLetterRequest, error) {
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return SaveCoverLetterRequest{}, invalidArguments()
	}
	if err := checkSchemaVersion(args, SaveCoverLetterSchemaVersion); err != nil {
		return SaveCoverLetterRequest{}, err
	}
	if err := checkKeys(args, coverLetterTopKeys); err != nil {
		return SaveCoverLetterRequest{}, err
	}
	req, err := parseCoverLetterValues(args, raw)
	if err != nil {
		return SaveCoverLetterRequest{}, err
	}
	if req.RequestHash, err = requestHash(SaveCoverLetterTool, args); err != nil {
		return SaveCoverLetterRequest{}, err
	}
	return req, nil
}

func parseCoverLetterValues(args map[string]any, raw []byte) (SaveCoverLetterRequest, error) {
	var req SaveCoverLetterRequest
	var err error
	if req.DocumentWrite, err = parseDocumentWrite(args); err != nil {
		return req, err
	}
	if req.ThemeOverrides, err = parseThemeOverrides(args, raw); err != nil {
		return req, err
	}
	v, present := args["markdown"]
	if !present {
		return req, InvalidField("markdown", nil, "is required")
	}
	markdown, ok := v.(string)
	if !ok {
		return req, InvalidField("markdown", nil, "must be text")
	}
	// The document metadata is filled from the resolved head when saving, because an append may
	// keep title, company or role that this request left out.
	if req.Content, err = ParseCoverLetter(markdown, ContentDocument{}, "markdown"); err != nil {
		return req, err
	}
	return req, nil
}
