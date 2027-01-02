package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"slices"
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
	if err := checkCoverLetterKeys(args); err != nil {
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

// checkCoverLetterKeys reports the first unknown top-level key in UTF-8 byte order.
func checkCoverLetterKeys(args map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(args)) {
		if !slices.Contains(coverLetterTopKeys, name) {
			// An empty name would leave the error's field empty, so it is shown quoted.
			return InvalidField(cmp.Or(name, `""`), nil, "Unknown field")
		}
	}
	return nil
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
	var metadata ContentDocument
	if req.Title != nil {
		metadata.Title = *req.Title
	}
	if req.Company != nil {
		metadata.Company = *req.Company
	}
	if req.Role != nil {
		metadata.Role = *req.Role
	}
	if req.Content, err = ParseCoverLetter(markdown, metadata, "markdown"); err != nil {
		return req, err
	}
	return req, nil
}
