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
	"strings"
)

// BrowserOperation is one kind of browser document write (rest-routes.md section 10.5).
type BrowserOperation string

const (
	BrowserCreate BrowserOperation = "create"
	BrowserCopy   BrowserOperation = "copy"
	BrowserAppend BrowserOperation = "append"
)

// BrowserWrite is a validated browser create, copy or append. DocumentID is "" on create,
// BaseVersion is 0 on create and ExpectedVersion is set on append only. JDText is nil when
// the request left it out.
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
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return w, fmt.Errorf("decoding the request: %w %w", ErrInvalidInput,
			&Error{Code: "invalid_input", Message: "The request body must be a JSON object"})
	}

	allowed := []string{"request_key", "title", "company", "role", "jd_text", "content"}
	if op != BrowserCreate {
		allowed = append(allowed, "base_version")
	}
	if op == BrowserAppend {
		allowed = append(allowed, "expected_version")
	}
	for _, key := range slices.Sorted(maps.Keys(args)) {
		if !slices.Contains(allowed, key) {
			return w, InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}

	var ok bool
	if w.RequestKey, ok = args["request_key"].(string); !ok || !idempotencyKeyPattern.MatchString(w.RequestKey) {
		return w, InvalidField("request_key", nil, "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -")
	}
	var err error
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

	for _, line := range []struct {
		field string
		into  *string
	}{{"title", &w.Title}, {"company", &w.Company}, {"role", &w.Role}} {
		value, err := documentLine(args, line.field)
		if err != nil {
			return w, err
		}
		if value != nil {
			*line.into = *value
		}
	}
	if w.Title == "" {
		return w, InvalidField("title", nil, "is required")
	}
	if w.JDText, err = jdText(args); err != nil {
		return w, err
	}
	if w.Stale() && w.JDText != nil {
		return w, InvalidField("jd_text", nil, "must be left out when saving over a newer version")
	}

	if _, present := args["content"]; !present {
		return w, InvalidField("content", nil, "is required")
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return w, fmt.Errorf("reading the request content: %w", err)
	}
	if w.Content, err = ParseBrowserDraft(fields["content"]); err != nil {
		return w, err
	}

	w.RequestHash, err = browserRequestHash(op, w.DocumentID, args)
	return w, err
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
