package domain

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
)

// DocumentWrite holds the targeting and metadata fields shared by the MCP document write tools
// (save_resume.v1 and save_cover_letter.v1 section 2.1). Title, Company, Role, JDText and
// ThemeOverrides are nil when the caller left them out.
type DocumentWrite struct {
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
}

// parseDocumentWrite parses the targeting and metadata fields shared by save_resume and
// save_cover_letter, in their contract order.
func parseDocumentWrite(args map[string]any) (DocumentWrite, error) {
	var w DocumentWrite
	var err error
	if w.IdempotencyKey, err = idempotencyKey(args); err != nil {
		return w, err
	}
	// The targeting table (section 2.2) refuses two targets before looking at any of their values.
	_, hasDocument := args["document_id"]
	if _, hasBase := args["base_document_id"]; hasDocument && hasBase {
		return w, InvalidField("base_document_id", nil, "Use document_id or base_document_id, not both")
	}
	if v, present := args["document_id"]; present {
		if w.DocumentID, err = uuidValue("document_id", v); err != nil {
			return w, err
		}
	}
	if v, present := args["expected_version"]; present {
		if w.ExpectedVersion, err = positiveInt("expected_version", v); err != nil {
			return w, err
		}
	}
	if v, present := args["base_document_id"]; present {
		if w.BaseDocumentID, err = uuidValue("base_document_id", v); err != nil {
			return w, err
		}
	}
	switch {
	case w.DocumentID != "" && w.ExpectedVersion == 0:
		return w, InvalidField("expected_version", nil, "is required with document_id")
	case w.DocumentID == "" && w.ExpectedVersion != 0:
		return w, InvalidField("expected_version", nil, "is only allowed with document_id")
	}

	if w.Title, err = documentLine(args, "title"); err != nil {
		return w, err
	}
	switch {
	case w.Title == nil && w.DocumentID == "":
		return w, InvalidField("title", nil, "is required")
	case w.Title != nil && *w.Title == "":
		return w, InvalidField("title", nil, "is required")
	}
	if w.Company, err = documentLine(args, "company"); err != nil {
		return w, err
	}
	if w.Role, err = documentLine(args, "role"); err != nil {
		return w, err
	}
	if w.JDText, err = jdText(args); err != nil {
		return w, err
	}
	return w, nil
}

// parseThemeOverrides reads the optional theme_overrides against template-data.v1, nil when left out.
func parseThemeOverrides(args map[string]any, raw []byte) (*string, error) {
	if _, present := args["theme_overrides"]; !present {
		return nil, nil
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("reading the request fields: %w", err)
	}
	overrides, err := ValidatePartialTheme(fields["theme_overrides"])
	if err != nil {
		return nil, err
	}
	return &overrides, nil
}
