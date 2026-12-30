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
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// SaveResumeSchemaVersion is the save_resume input version this server accepts (save_resume.v1 section 2.5).
const SaveResumeSchemaVersion = 1

// SaveResumeTool is the tool name stored with idempotency keys and hashed into request hashes.
const SaveResumeTool = "save_resume"

const (
	maxDocumentLineLen = 200
	maxJDTextBytes     = 65_536
	maxResumeSections  = 50
	maxResumeEntries   = 200
)

var (
	idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	uuidPattern           = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// ResumeSelection is what to print, in print order. IDs are kept as the caller wrote them.
// A nil HeadlineOverride or SummaryOverride was left out; an empty one blanks the value.
type ResumeSelection struct {
	SummaryVariantID string
	HeadlineOverride *string
	SummaryOverride  *string
	Sections         []SectionSelection
}

// SectionSelection selects one section and its entries. TitleOverride is "" when left out.
type SectionSelection struct {
	SectionID     string
	TitleOverride string
	Entries       []EntrySelection
}

// EntrySelection selects one entry. A nil HighlightIDs selects every highlight and an empty one none.
// DisplayStyle is "" and IsFeatured nil when left out. FieldOverrides holds the values as sent,
// because checking them needs the entry type. A nil HighlightOverrides was left out.
type EntrySelection struct {
	EntryID            string
	HighlightIDs       []string
	DisplayStyle       string
	IsFeatured         *bool
	FieldOverrides     map[string]string
	HighlightOverrides []HighlightOverride
}

// HighlightOverride replaces the text of one selected highlight.
type HighlightOverride struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// SaveResumeRequest is a save_resume input that passed every check that needs no stored data.
// Title, Company, Role, JDText and ThemeOverrides are nil when the caller left them out.
type SaveResumeRequest struct {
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
	Content         ResumeSelection
}

// Key orders of save_resume.v1 sections 2.1 and 2.3. A later-phase key maps to true.
type contractKey struct {
	name  string
	later bool
}

var (
	resumeTopKeys = []contractKey{
		{name: "schema_version"}, {name: "idempotency_key"}, {name: "document_id"}, {name: "expected_version"},
		{name: "base_document_id"}, {name: "title"}, {name: "company"}, {name: "role"}, {name: "jd_text"},
		{name: "content"}, {name: "theme_overrides"},
	}
	resumeContentKeys = []contractKey{
		{name: "summary_variant_id"}, {name: "headline_override"}, {name: "summary_override"}, {name: "sections"},
	}
	resumeSectionKeys = []contractKey{{name: "section_id"}, {name: "title_override"}, {name: "entries"}}
	resumeEntryKeys   = []contractKey{
		{name: "entry_id"}, {name: "highlight_ids"}, {name: "display_style"},
		{name: "is_featured"}, {name: "field_overrides"}, {name: "highlight_overrides"},
	}
	resumeHighlightKeys = []contractKey{{name: "id"}, {name: "text"}}
)

// ParseSaveResume runs steps 3 to 5 of save_resume.v1 section 2.7 and reports the first failure.
func ParseSaveResume(raw []byte) (SaveResumeRequest, error) {
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return SaveResumeRequest{}, invalidArguments()
	}
	if err := checkSchemaVersion(args, SaveResumeSchemaVersion); err != nil {
		return SaveResumeRequest{}, err
	}
	if err := checkResumeKeys(args); err != nil {
		return SaveResumeRequest{}, err
	}
	req, err := parseResumeValues(args, raw)
	if err != nil {
		return SaveResumeRequest{}, err
	}
	if req.RequestHash, err = requestHash(SaveResumeTool, args); err != nil {
		return SaveResumeRequest{}, err
	}
	return req, nil
}

func invalidArguments() error {
	return fmt.Errorf("decoding arguments: %w %w", ErrInvalidInput, &Error{Code: "invalid_input", Message: "Arguments must be a JSON object"})
}

// checkSchemaVersion requires args to carry supported, the schema version of the calling tool's input.
func checkSchemaVersion(args map[string]any, supported int) error {
	v, present := args["schema_version"]
	if !present {
		return InvalidField("schema_version", nil, "is required")
	}
	f, ok := WholeNumber(v)
	if !ok {
		return InvalidField("schema_version", nil, "must be an integer")
	}
	if f != float64(supported) {
		return &Error{
			Code:    "unsupported_schema_version",
			Message: "This schema version is not supported",
			Details: []Detail{{Field: "schema_version", Message: "Supported versions: " + strconv.Itoa(supported)}},
		}
	}
	return nil
}

// WholeNumber reads a JSON integer, returning ±Inf beyond float64. It judges the literal itself,
// because float64 rounds a fraction such as 1.0000000000000001 to a whole number, and in linear time,
// because the literal is untrusted and can be as long as the request.
func WholeNumber(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	mantissa, exponent, _ := strings.Cut(strings.ToLower(n.String()), "e")
	integer, fraction, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
	digits := strings.TrimRight(integer+fraction, "0")
	// The value is digits times ten to the power exp+shift. An exponent beyond int64 is clamped.
	shift := len(integer) - len(digits)
	exp, _ := strconv.ParseInt(exponent, 10, 64)
	f, _ := n.Float64()
	return f, digits == "" || exp >= int64(-shift)
}

// checkResumeKeys reports the first unknown key, else the first later-phase key, walking the input
// in the contract's order so the answer never depends on map iteration.
func checkResumeKeys(args map[string]any) error {
	var unknown, later string
	foundUnknown := false // "" is itself a possible key
	visit := func(obj map[string]any, prefix string, keys []contractKey) {
		for _, name := range slices.Sorted(maps.Keys(obj)) {
			if !foundUnknown && !slices.ContainsFunc(keys, func(k contractKey) bool { return k.name == name }) {
				// An empty name would leave the error's field empty, so it is shown quoted.
				unknown, foundUnknown = prefix+cmp.Or(name, `""`), true
			}
		}
		for _, k := range keys {
			if _, present := obj[k.name]; present && k.later && later == "" {
				later = prefix + k.name
			}
		}
	}

	visit(args, "", resumeTopKeys)
	if content, ok := args["content"].(map[string]any); ok {
		visit(content, "content.", resumeContentKeys)
		sections, _ := content["sections"].([]any)
		for i, s := range sections {
			section, ok := s.(map[string]any)
			if !ok {
				continue
			}
			sectionPath := fmt.Sprintf("content.sections[%d].", i)
			visit(section, sectionPath, resumeSectionKeys)
			entries, _ := section["entries"].([]any)
			for j, e := range entries {
				entry, ok := e.(map[string]any)
				if !ok {
					continue
				}
				entryPath := fmt.Sprintf("%sentries[%d].", sectionPath, j)
				visit(entry, entryPath, resumeEntryKeys)
				highlights, _ := entry["highlight_overrides"].([]any)
				for k, h := range highlights {
					if highlight, ok := h.(map[string]any); ok {
						visit(highlight, fmt.Sprintf("%shighlight_overrides[%d].", entryPath, k), resumeHighlightKeys)
					}
				}
			}
		}
	}

	if foundUnknown {
		return InvalidField(unknown, nil, "Unknown field")
	}
	if later != "" {
		return &Error{
			Code:    "unsupported_field",
			Message: "Some fields are not supported yet",
			Details: []Detail{{Field: later, Message: "This field is not supported yet"}},
		}
	}
	return nil
}

func parseResumeValues(args map[string]any, raw []byte) (SaveResumeRequest, error) {
	var req SaveResumeRequest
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
	if req.Content, err = parseSelection(args); err != nil {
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
	return req, nil
}

// jdText reads the job description with CRLF stored as LF, nil when the key is left out.
func jdText(args map[string]any) (*string, error) {
	v, present := args["jd_text"]
	if !present {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, InvalidField("jd_text", nil, "must be text")
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if len(s) > maxJDTextBytes {
		return nil, InvalidField("jd_text", nil, "must be at most %d bytes", maxJDTextBytes)
	}
	return &s, nil
}

func documentLine(args map[string]any, field string) (*string, error) {
	return optionalText(args, field, field, maxDocumentLineLen, true)
}

// optionalText reads the trimmed string at obj[key], nil when the key is left out. Text that may
// span lines has its CRLF line ends stored as LF.
func optionalText(obj map[string]any, key, path string, maxLen int, singleLine bool) (*string, error) {
	v, present := obj[key]
	if !present {
		return nil, nil
	}
	if s, ok := v.(string); ok && !singleLine {
		v = strings.ReplaceAll(s, "\r\n", "\n")
	}
	trimmed, err := entryString(path, nil, v, maxLen, singleLine)
	if err != nil {
		return nil, err
	}
	s, _ := trimmed.(string)
	return &s, nil
}

// IsUUID reports whether s has the hyphenated UUID form the tool schemas require.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

func uuidValue(path string, v any) (string, error) {
	s, ok := v.(string)
	if !ok || !uuidPattern.MatchString(s) {
		return "", InvalidField(path, nil, "must be a UUID")
	}
	return s, nil
}

func positiveInt(path string, v any) (int, error) {
	if f, ok := WholeNumber(v); ok && f >= 1 && f <= maxSafeInteger {
		return int(f), nil
	}
	return 0, InvalidField(path, nil, "must be a whole number of 1 or more")
}

// requiredList returns the array at obj[key], which must be present and hold at most limit items.
func requiredList(obj map[string]any, key, path string, limit int) ([]any, error) {
	v, present := obj[key]
	if !present {
		return nil, InvalidField(path, nil, "is required")
	}
	list, ok := v.([]any)
	if !ok {
		return nil, InvalidField(path, nil, "must be a list")
	}
	if len(list) > limit {
		return nil, InvalidField(path, nil, "must have at most %d items", limit)
	}
	return list, nil
}

// uniqueID reads a required ID that must not repeat one already in seen.
func uniqueID(path string, v any, seen map[string]bool) (string, error) {
	if v == nil {
		return "", InvalidField(path, nil, "is required")
	}
	id, err := uuidValue(path, v)
	if err != nil {
		return "", err
	}
	key := strings.ToLower(id)
	if seen[key] {
		return "", InvalidField(path, nil, "repeats an earlier ID")
	}
	seen[key] = true
	return id, nil
}

func parseSelection(args map[string]any) (ResumeSelection, error) {
	var sel ResumeSelection
	v, present := args["content"]
	if !present {
		return sel, InvalidField("content", nil, "is required")
	}
	content, ok := v.(map[string]any)
	if !ok {
		return sel, InvalidField("content", nil, "must be an object")
	}
	var err error
	if v, present := content["summary_variant_id"]; present {
		if sel.SummaryVariantID, err = uuidValue("content.summary_variant_id", v); err != nil {
			return sel, err
		}
	}
	if sel.HeadlineOverride, err = optionalText(content, "headline_override", "content.headline_override", maxDocumentLineLen, true); err != nil {
		return sel, err
	}
	if sel.SummaryOverride, err = optionalText(content, "summary_override", "content.summary_override", maxEntryLongTextLen, false); err != nil {
		return sel, err
	}
	sections, err := requiredList(content, "sections", "content.sections", maxResumeSections)
	if err != nil {
		return sel, err
	}
	sel.Sections = make([]SectionSelection, 0, len(sections))
	seenSections, seenEntries := map[string]bool{}, map[string]bool{}
	for i, s := range sections {
		path := fmt.Sprintf("content.sections[%d]", i)
		obj, ok := s.(map[string]any)
		if !ok {
			return sel, InvalidField(path, nil, "must be an object")
		}
		var section SectionSelection
		if section.SectionID, err = uniqueID(path+".section_id", obj["section_id"], seenSections); err != nil {
			return sel, err
		}
		if section.TitleOverride, err = titleOverride(obj, path); err != nil {
			return sel, err
		}
		entries, err := requiredList(obj, "entries", path+".entries", maxResumeEntries)
		if err != nil {
			return sel, err
		}
		section.Entries = make([]EntrySelection, 0, len(entries))
		for j, e := range entries {
			entry, err := parseEntrySelection(fmt.Sprintf("%s.entries[%d]", path, j), e, seenEntries)
			if err != nil {
				return sel, err
			}
			section.Entries = append(section.Entries, entry)
		}
		sel.Sections = append(sel.Sections, section)
	}
	return sel, nil
}

// titleOverride reads a section's optional title_override, "" when left out.
func titleOverride(obj map[string]any, sectionPath string) (string, error) {
	path := sectionPath + ".title_override"
	title, err := optionalText(obj, "title_override", path, maxDocumentLineLen, true)
	if err != nil || title == nil {
		return "", err
	}
	if *title == "" {
		return "", InvalidField(path, nil, "must not be empty")
	}
	return *title, nil
}

func parseEntrySelection(path string, v any, seenEntries map[string]bool) (EntrySelection, error) {
	var entry EntrySelection
	obj, ok := v.(map[string]any)
	if !ok {
		return entry, InvalidField(path, nil, "must be an object")
	}
	var err error
	if entry.EntryID, err = uniqueID(path+".entry_id", obj["entry_id"], seenEntries); err != nil {
		return entry, err
	}
	if entry.HighlightIDs, err = parseHighlightIDs(path, obj); err != nil {
		return entry, err
	}
	if v, present := obj["display_style"]; present {
		if entry.DisplayStyle, ok = v.(string); !ok || (entry.DisplayStyle != "full" && entry.DisplayStyle != "compact") {
			return entry, InvalidField(path+".display_style", nil, "must be one of full, compact")
		}
	}
	if v, present := obj["is_featured"]; present {
		featured, ok := v.(bool)
		if !ok {
			return entry, InvalidField(path+".is_featured", nil, "must be true or false")
		}
		entry.IsFeatured = &featured
	}
	if entry.FieldOverrides, err = parseFieldOverrides(path, obj); err != nil {
		return entry, err
	}
	entry.HighlightOverrides, err = parseHighlightOverrides(path, obj)
	return entry, err
}

func parseHighlightIDs(path string, obj map[string]any) ([]string, error) {
	if _, present := obj["highlight_ids"]; !present {
		return nil, nil
	}
	list, err := requiredList(obj, "highlight_ids", path+".highlight_ids", maxHighlights)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(list))
	seen := map[string]bool{}
	for k, raw := range list {
		id, err := uniqueID(fmt.Sprintf("%s.highlight_ids[%d]", path, k), raw, seen)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func parseFieldOverrides(path string, obj map[string]any) (map[string]string, error) {
	v, present := obj["field_overrides"]
	if !present {
		return nil, nil
	}
	fields, ok := v.(map[string]any)
	if !ok {
		return nil, InvalidField(path+".field_overrides", nil, "must be an object")
	}
	out := make(map[string]string, len(fields))
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		s, ok := fields[key].(string)
		if !ok {
			return nil, InvalidField(fieldOverridePath(path, key), nil, "must be text")
		}
		out[key] = s
	}
	return out, nil
}

// fieldOverridePath names one field_overrides key, quoting an empty one so the path still ends in it.
func fieldOverridePath(entryPath, key string) string {
	return entryPath + ".field_overrides." + cmp.Or(key, `""`)
}

func parseHighlightOverrides(path string, obj map[string]any) ([]HighlightOverride, error) {
	if _, present := obj["highlight_overrides"]; !present {
		return nil, nil
	}
	list, err := requiredList(obj, "highlight_overrides", path+".highlight_overrides", maxHighlights)
	if err != nil {
		return nil, err
	}
	out := make([]HighlightOverride, 0, len(list))
	seen := map[string]bool{}
	for k, raw := range list {
		itemPath := fmt.Sprintf("%s.highlight_overrides[%d]", path, k)
		item, ok := raw.(map[string]any)
		if !ok {
			return nil, InvalidField(itemPath, nil, "must be an object")
		}
		id, err := uniqueID(itemPath+".id", item["id"], seen)
		if err != nil {
			return nil, err
		}
		text, err := optionalText(item, "text", itemPath+".text", maxHighlightLen, true)
		if err != nil {
			return nil, err
		}
		if text == nil || *text == "" {
			return nil, InvalidField(itemPath+".text", nil, "is required")
		}
		out = append(out, HighlightOverride{ID: id, Text: *text})
	}
	return out, nil
}

// idempotencyKey reads the optional key of a write tool, "" when the caller sent none.
func idempotencyKey(args map[string]any) (string, error) {
	v, present := args["idempotency_key"]
	if !present {
		return "", nil
	}
	s, ok := v.(string)
	if !ok || !idempotencyKeyPattern.MatchString(s) {
		return "", InvalidField("idempotency_key", nil, "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -")
	}
	return s, nil
}

// requestHash is SHA-256 over the tool name, a line feed and the RFC 8785 form of the arguments
// without idempotency_key, taken from the values as sent (save_resume.v1 section 2.6).
func requestHash(tool string, args map[string]any) (string, error) {
	hashed := maps.Clone(args)
	delete(hashed, "idempotency_key")
	var b strings.Builder
	b.WriteString(tool)
	b.WriteByte('\n')
	if err := writeCanonical(&b, hashed); err != nil {
		return "", fmt.Errorf("hashing the request: %w", err)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}
