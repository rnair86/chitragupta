package domain

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// BrowserOperation is one kind of browser document write (rest-routes.md section 10.5).
type BrowserOperation string

const (
	BrowserCreate BrowserOperation = "create"
	BrowserCopy   BrowserOperation = "copy"
	BrowserAppend BrowserOperation = "append"
	// BrowserRestore is parsed by ParseBrowserRestore.
	BrowserRestore BrowserOperation = "restore"
)

// BrowserWrite is a validated browser document write. DocumentID is "" on create. BaseVersion is
// the revision the write reads from, 0 on create. ExpectedVersion is set on append and restore only.
// JDText is nil when the request left it out. ThemeOverrides is nil when left out, and otherwise
// replaces the stored overrides whole. TemplateVersion is 0 when left out. A restore carries no
// title, company, role, theme or content.
type BrowserWrite struct {
	Operation       BrowserOperation
	DocumentID      string
	RequestKey      string
	RequestHash     string
	BaseVersion     int
	ExpectedVersion int
	Title           string
	Company         string
	Role            string
	JDText          *string
	ThemeOverrides  *string
	TemplateVersion int
	Content         BrowserDraftContent
}

// Stale reports an append that was edited from an older revision than the one it replaces.
func (w BrowserWrite) Stale() bool {
	return w.Operation == BrowserAppend && w.BaseVersion < w.ExpectedVersion
}

// ParseBrowserWrite validates the body of a browser write on documentID ("" for create) and
// reports the first failure. The request hash covers the body as sent, before any trimming.
func ParseBrowserWrite(op BrowserOperation, documentID string, raw []byte) (BrowserWrite, error) {
	w := BrowserWrite{Operation: op, DocumentID: strings.ToLower(documentID)}
	args, err := browserBody(raw)
	if err != nil {
		return w, err
	}

	allowed := []string{"request_key", "title", "company", "role", "jd_text", "content", "theme_overrides"}
	if op != BrowserCreate {
		allowed = append(allowed, "base_version", "template_version")
	}
	if op == BrowserAppend {
		allowed = append(allowed, "expected_version")
	}
	if w.RequestKey, err = browserRequestKey(args, allowed); err != nil {
		return w, err
	}
	if op != BrowserCreate {
		if w.BaseVersion, err = positiveInt("base_version", args["base_version"]); err != nil {
			return w, err
		}
	}
	if op == BrowserAppend {
		if w.ExpectedVersion, err = positiveInt("expected_version", args["expected_version"]); err != nil {
			return w, err
		}
	}

	if w.Title, w.Company, w.Role, err = documentLines(args); err != nil {
		return w, err
	}
	if w.JDText, err = jdText(args); err != nil {
		return w, err
	}
	if w.Stale() && w.JDText != nil {
		return w, InvalidField("jd_text", nil, "must be left out when saving over a newer version")
	}

	if value, present := args["template_version"]; present {
		if w.TemplateVersion, err = positiveInt("template_version", value); err != nil {
			return w, err
		}
	}
	if w.ThemeOverrides, w.Content, err = themeAndContent(raw, args); err != nil {
		return w, err
	}

	w.RequestHash, err = browserRequestHash(op, w.DocumentID, args)
	return w, err
}

// BrowserPreview is a validated preview request (rest-routes.md section 11.1). DocumentID is ""
// and BaseVersion 0 for a new resume. ThemeOverrides and TemplateVersion are as in BrowserWrite.
type BrowserPreview struct {
	DraftID         string
	DocumentID      string
	BaseVersion     int
	Title           string
	Company         string
	Role            string
	ThemeOverrides  *string
	TemplateVersion int
	Content         BrowserDraftContent
}

// ParseBrowserPreview validates the body of a preview and reports the first failure.
func ParseBrowserPreview(raw []byte) (BrowserPreview, error) {
	var p BrowserPreview
	args, err := browserBody(raw)
	if err != nil {
		return p, err
	}
	err = refuseUnknownFields(args, []string{"draft_id", "document_id", "base_version", "title", "company",
		"role", "template_version", "theme_overrides", "content"})
	if err != nil {
		return p, err
	}
	var ok bool
	if p.DraftID, ok = args["draft_id"].(string); !ok || !idempotencyKeyPattern.MatchString(p.DraftID) {
		return p, InvalidField("draft_id", nil, "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -")
	}

	documentID, hasDocument := args["document_id"]
	baseVersion, hasBase := args["base_version"]
	switch {
	case hasDocument && !hasBase:
		return p, InvalidField("base_version", nil, "is required with document_id")
	case hasBase && !hasDocument:
		return p, InvalidField("document_id", nil, "is required with base_version")
	case hasDocument:
		id, err := uuidValue("document_id", documentID)
		if err != nil {
			return p, err
		}
		p.DocumentID = strings.ToLower(id)
		if p.BaseVersion, err = positiveInt("base_version", baseVersion); err != nil {
			return p, err
		}
	}

	if p.Title, p.Company, p.Role, err = documentLines(args); err != nil {
		return p, err
	}
	if value, present := args["template_version"]; present {
		if !hasDocument {
			return p, InvalidField("template_version", nil, "needs document_id")
		}
		if p.TemplateVersion, err = positiveInt("template_version", value); err != nil {
			return p, err
		}
	}
	p.ThemeOverrides, p.Content, err = themeAndContent(raw, args)
	return p, err
}

// documentLines reads the title, which is required, and the optional company and role.
func documentLines(args map[string]any) (title, company, role string, err error) {
	for _, line := range []struct {
		field string
		into  *string
	}{{"title", &title}, {"company", &company}, {"role", &role}} {
		value, err := documentLine(args, line.field)
		if err != nil {
			return "", "", "", err
		}
		if value != nil {
			*line.into = *value
		}
	}
	if title == "" {
		return "", "", "", InvalidField("title", nil, "is required")
	}
	return title, company, role, nil
}

// themeAndContent reads the optional theme overrides and the required draft content from the
// body as sent.
func themeAndContent(raw []byte, args map[string]any) (*string, BrowserDraftContent, error) {
	var none BrowserDraftContent
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, none, fmt.Errorf("reading the request fields: %w", err)
	}
	var theme *string
	if value, present := fields["theme_overrides"]; present {
		overrides, err := ValidatePartialTheme(value)
		if err != nil {
			return nil, none, err
		}
		theme = &overrides
	}
	if _, present := args["content"]; !present {
		return nil, none, InvalidField("content", nil, "is required")
	}
	content, err := ParseBrowserDraft(fields["content"])
	if err != nil {
		return nil, none, err
	}
	return theme, content, nil
}

// ParseBrowserRestore validates the body of a restore of revision version of documentID. A version
// that is not a positive whole number parses as 0, which names no revision, so it is reported
// missing in the order of rest-routes.md section 10.2.
func ParseBrowserRestore(documentID, version string, raw []byte) (BrowserWrite, error) {
	w := BrowserWrite{Operation: BrowserRestore, DocumentID: strings.ToLower(documentID)}
	if n, err := strconv.Atoi(version); err == nil && n > 0 {
		w.BaseVersion = n
	}
	args, err := browserBody(raw)
	if err != nil {
		return w, err
	}
	if w.RequestKey, err = browserRequestKey(args, []string{"request_key", "expected_version"}); err != nil {
		return w, err
	}
	if w.ExpectedVersion, err = positiveInt("expected_version", args["expected_version"]); err != nil {
		return w, err
	}
	w.RequestHash, err = browserRequestHash(w.Operation, w.DocumentID+":"+strconv.Itoa(w.BaseVersion), args)
	return w, err
}

// browserBody decodes a browser write body, which must be a JSON object.
func browserBody(raw []byte) (map[string]any, error) {
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return nil, fmt.Errorf("decoding the request: %w %w", ErrInvalidInput,
			&Error{Code: "invalid_input", Message: "The request body must be a JSON object"})
	}
	return args, nil
}

// refuseUnknownFields reports the first field, in name order, outside allowed.
func refuseUnknownFields(args map[string]any, allowed []string) error {
	for _, key := range slices.Sorted(maps.Keys(args)) {
		if !slices.Contains(allowed, key) {
			return InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	return nil
}

// browserRequestKey refuses fields outside allowed and returns the retry key.
func browserRequestKey(args map[string]any, allowed []string) (string, error) {
	if err := refuseUnknownFields(args, allowed); err != nil {
		return "", err
	}
	key, ok := args["request_key"].(string)
	if !ok || !idempotencyKeyPattern.MatchString(key) {
		return "", InvalidField("request_key", nil, "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -")
	}
	return key, nil
}

// browserRequestHash is rest-routes.md section 10.2: the operation, the target and the canonical
// body without its retry key.
func browserRequestHash(op BrowserOperation, target string, args map[string]any) (string, error) {
	hashed := maps.Clone(args)
	delete(hashed, "request_key")
	var b strings.Builder
	b.WriteString(string(op) + "\n" + target + "\n")
	if err := writeCanonical(&b, hashed); err != nil {
		return "", fmt.Errorf("hashing the request: %w", err)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}
