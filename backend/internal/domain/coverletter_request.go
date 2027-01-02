package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
)

// SaveCoverLetterSchemaVersion is the save_cover_letter input version this server accepts
// (save_cover_letter.v1 section 2.1).
const SaveCoverLetterSchemaVersion = 1

// SaveCoverLetterTool is the tool name stored with idempotency keys and hashed into request hashes.
const SaveCoverLetterTool = "save_cover_letter"

// SaveCoverLetterRequest is a save_cover_letter input that passed every check that needs no stored
// data. Title, Company, Role, JDText and ThemeOverrides are nil when the caller left them out.
// Content is the parsed cover letter; the app replaces Content.Document with the resolved head's
// metadata before saving, because an append may keep metadata the request left out.
type SaveCoverLetterRequest struct {
	IdempotencyKey  string
	RequestHash     string
	DocumentID      string
	ExpectedVersion int
	BaseDocumentID  string
	Title           *string
	Company         *string
	Role            *string
	JDText          *string
	ThemeOverrides  *string
	Content         CoverLetterContent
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
	if req.IdempotencyKey, err = idempotencyKey(args); err != nil {
		return req, err
	}
	// The targeting table (section 2.2) refuses two targets before looking at any of their values.
	_, hasDocument := args["document_id"]
	if _, hasBase := args["base_document_id"]; hasDocument && hasBase {
		return req, InvalidField("base_document_id", nil, "Use document_id or base_document_id, not both")
	}
	if v, present := args["document_id"]; present {
		if req.DocumentID, err = uuidValue("document_id", v); err != nil {
			return req, err
		}
	}
	if v, present := args["expected_version"]; present {
		if req.ExpectedVersion, err = positiveInt("expected_version", v); err != nil {
			return req, err
		}
	}
	if v, present := args["base_document_id"]; present {
		if req.BaseDocumentID, err = uuidValue("base_document_id", v); err != nil {
			return req, err
		}
	}
	switch {
	case req.DocumentID != "" && req.ExpectedVersion == 0:
		return req, InvalidField("expected_version", nil, "is required with document_id")
	case req.DocumentID == "" && req.ExpectedVersion != 0:
		return req, InvalidField("expected_version", nil, "is only allowed with document_id")
	}

	if req.Title, err = documentLine(args, "title"); err != nil {
		return req, err
	}
	switch {
	case req.Title == nil && req.DocumentID == "":
		return req, InvalidField("title", nil, "is required")
	case req.Title != nil && *req.Title == "":
		return req, InvalidField("title", nil, "is required")
	}
	if req.Company, err = documentLine(args, "company"); err != nil {
		return req, err
	}
	if req.Role, err = documentLine(args, "role"); err != nil {
		return req, err
	}
	if req.JDText, err = jdText(args); err != nil {
		return req, err
	}
	if _, present := args["theme_overrides"]; present {
		var fields map[string]jsontext.Value
		if err := json.Unmarshal(raw, &fields); err != nil {
			return req, fmt.Errorf("reading the request fields: %w", err)
		}
		overrides, err := ValidatePartialTheme(fields["theme_overrides"])
		if err != nil {
			return req, err
		}
		req.ThemeOverrides = &overrides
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
