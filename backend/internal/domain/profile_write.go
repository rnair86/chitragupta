package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
)

// AddOrUpdateProfileEntryTool is the MCP tool name of the single entry write (profile-write.v1 section 2).
const AddOrUpdateProfileEntryTool = "add_or_update_profile_entry"

// BatchUpsertProfileEntriesTool is the MCP tool name of the batch write (profile-write.v1 section 3).
const BatchUpsertProfileEntriesTool = "batch_upsert_profile_entries"

// maxBatchEntries is the entries cap of one batch call (profile-write.v1 section 3).
const maxBatchEntries = 200

// ProfileWriteSchemaVersion is the profile write input version this server accepts (profile-write.v1 section 1).
const ProfileWriteSchemaVersion = 1

// EntryWrite is one entry to create or update that passed the shape checks. SectionID is set on a
// create; EntryID, ExpectedVersion, RemoveHighlightIDs and SentHighlights on an update. DisplayStyle
// is "" and IsFeatured nil when the caller left them out.
type EntryWrite struct {
	SectionID          string
	EntryID            string
	ExpectedVersion    int
	Data               map[string]any
	RemoveHighlightIDs []string
	SentHighlights     []SentHighlight
	DisplayStyle       string
	IsFeatured         *bool
}

// EntryWriteRequest is an add_or_update_profile_entry call that passed every check that needs no
// stored data. IdempotencyKey and RequestHash are "" when the caller sent no key.
type EntryWriteRequest struct {
	IdempotencyKey string
	RequestHash    string
	EntryWrite
}

// BatchWriteRequest is a batch_upsert_profile_entries call that passed every check that needs no
// stored data.
type BatchWriteRequest struct {
	IdempotencyKey string
	RequestHash    string
	Entries        []EntryWrite
}

var entryItemKeys = []string{
	"section_id", "entry_id", "expected_version", "data", "remove_highlight_ids", "display_style", "is_featured",
}

var (
	profileEntryKeys = append([]string{"schema_version", "idempotency_key"}, entryItemKeys...)
	batchKeys        = []string{"schema_version", "idempotency_key", "entries"}
)

// ParseEntryWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 and reports the
// first failure.
func ParseEntryWrite(raw []byte) (EntryWriteRequest, error) {
	var req EntryWriteRequest
	args, key, err := parseWriteArgs(raw, profileEntryKeys)
	if err != nil {
		return req, err
	}
	req.IdempotencyKey = key
	if req.EntryWrite, err = parseEntryItem(args); err != nil {
		return req, err
	}
	if err := req.checkDuplicateHighlights(); err != nil {
		return req, err
	}
	req.RequestHash = keyedHash(AddOrUpdateProfileEntryTool, key, args)
	return req, nil
}

// ParseBatchWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 over a batch and
// reports the first failure. Every item's shape is checked before any duplicate.
func ParseBatchWrite(raw []byte) (BatchWriteRequest, error) {
	var req BatchWriteRequest
	args, key, err := parseWriteArgs(raw, batchKeys)
	if err != nil {
		return req, err
	}
	req.IdempotencyKey = key

	const list = "entries"
	v, present := args[list]
	items, ok := v.([]any)
	if present && !ok {
		return req, InvalidField(list, nil, "must be a list")
	}
	if len(items) == 0 {
		return req, InvalidField(list, nil, "Send basics, sections or entries")
	}
	if len(items) > maxBatchEntries {
		return req, InvalidField(list, nil, "must have at most %d items", maxBatchEntries)
	}
	req.Entries = make([]EntryWrite, 0, len(items))
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return req, InvalidField(list, &i, "must be an object")
		}
		if err := checkKeys(obj, entryItemKeys); err != nil {
			return req, AtBatchIndex(err, list, i)
		}
		entry, err := parseEntryItem(obj)
		if err != nil {
			return req, AtBatchIndex(err, list, i)
		}
		req.Entries = append(req.Entries, entry)
	}

	seen := map[string]bool{}
	for i, entry := range req.Entries {
		if entry.EntryID != "" {
			if seen[entry.EntryID] {
				return req, AtBatchIndex(InvalidField("entry_id", nil, "repeats an earlier entry"), list, i)
			}
			seen[entry.EntryID] = true
		}
		if err := entry.checkDuplicateHighlights(); err != nil {
			return req, AtBatchIndex(err, list, i)
		}
	}
	req.RequestHash = keyedHash(BatchUpsertProfileEntriesTool, key, args)
	return req, nil
}

// parseWriteArgs decodes a profile write's arguments, checks its schema version and top-level keys
// and returns its idempotency key.
func parseWriteArgs(raw []byte, keys []string) (map[string]any, string, error) {
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return nil, "", invalidArguments()
	}
	if err := checkSchemaVersion(args, ProfileWriteSchemaVersion); err != nil {
		return nil, "", err
	}
	if err := checkKeys(args, keys); err != nil {
		return nil, "", err
	}
	key, err := idempotencyKey(args)
	return args, key, err
}

func checkKeys(obj map[string]any, allowed []string) error {
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		if !slices.Contains(allowed, key) {
			// An empty name would leave the error's field empty, so it is shown quoted.
			return InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	return nil
}

// keyedHash is the request hash of a keyed call. Hashing fails only on a number beyond float64 in
// data, which data validation refuses in its own later step. Until then the empty hash matches no
// stored record.
func keyedHash(tool, key string, args map[string]any) string {
	if key == "" {
		return ""
	}
	hash, _ := requestHash(tool, args)
	return hash
}

// parseEntryItem checks the shape of one entry's fields.
func parseEntryItem(args map[string]any) (EntryWrite, error) {
	var req EntryWrite
	if _, update := args["entry_id"]; update {
		if err := req.parseUpdateTarget(args); err != nil {
			return req, err
		}
	} else if err := req.parseCreateTarget(args); err != nil {
		return req, err
	}

	v, present := args["data"]
	if !present {
		return req, InvalidField("data", nil, "is required")
	}
	var ok bool
	if req.Data, ok = v.(map[string]any); !ok {
		return req, InvalidField("data", nil, "must be a JSON object")
	}

	if v, present := args["remove_highlight_ids"]; present {
		ids, err := parseRemovedHighlights(v)
		if err != nil {
			return req, err
		}
		req.RemoveHighlightIDs = ids
	}
	if v, present := args["display_style"]; present {
		if req.DisplayStyle, ok = v.(string); !ok || (req.DisplayStyle != "full" && req.DisplayStyle != "compact") {
			return req, InvalidField("display_style", nil, "must be one of full, compact")
		}
	}
	if v, present := args["is_featured"]; present {
		featured, ok := v.(bool)
		if !ok {
			return req, InvalidField("is_featured", nil, "must be true or false")
		}
		req.IsFeatured = &featured
	}
	if req.EntryID != "" {
		if err := req.parseSentHighlights(); err != nil {
			return req, err
		}
	}
	return req, nil
}

func (req *EntryWrite) parseCreateTarget(args map[string]any) error {
	for _, key := range []string{"expected_version", "remove_highlight_ids"} {
		if _, present := args[key]; present {
			return InvalidField(key, nil, "is not allowed when creating an entry")
		}
	}
	v, present := args["section_id"]
	if !present {
		return InvalidField("section_id", nil, "is required")
	}
	id, err := uuidValue("section_id", v)
	req.SectionID = strings.ToLower(id)
	return err
}

func (req *EntryWrite) parseUpdateTarget(args map[string]any) error {
	if _, present := args["section_id"]; present {
		return InvalidField("section_id", nil, "is not allowed when updating an entry")
	}
	id, err := uuidValue("entry_id", args["entry_id"])
	if err != nil {
		return err
	}
	req.EntryID = strings.ToLower(id)
	v, present := args["expected_version"]
	if !present {
		return InvalidField("expected_version", nil, "is required")
	}
	req.ExpectedVersion, err = positiveInt("expected_version", v)
	return err
}

func parseRemovedHighlights(v any) ([]string, error) {
	const field = "remove_highlight_ids"
	items, ok := v.([]any)
	if !ok {
		return nil, InvalidField(field, nil, "must be a list")
	}
	if len(items) > maxHighlights {
		return nil, InvalidField(field, nil, "must have at most %d items", maxHighlights)
	}
	ids := make([]string, 0, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok || !uuidPattern.MatchString(s) {
			return nil, InvalidField(field, &i, "must be a UUID")
		}
		ids = append(ids, strings.ToLower(s))
	}
	return ids, nil
}

func (req *EntryWrite) checkDuplicateHighlights() error {
	removed := map[string]bool{}
	for i, id := range req.RemoveHighlightIDs {
		if removed[id] {
			return InvalidField("remove_highlight_ids", &i, "repeats an earlier highlight")
		}
		removed[id] = true
	}
	sent := map[string]bool{}
	for _, h := range req.SentHighlights {
		if sent[h.ID] {
			return InvalidField("data.highlights.id", &h.Index, "repeats an earlier highlight")
		}
		if removed[h.ID] {
			return InvalidField("data.highlights.id", &h.Index, "is also in remove_highlight_ids")
		}
		sent[h.ID] = true
	}
	return nil
}

// SentHighlight is a highlight ID an update sent, at its position in data.highlights.
type SentHighlight struct {
	Index int
	ID    string
}

// parseSentHighlights caps data.highlights before anything looks its IDs up, and reads them in the
// form ValidateEntryData stores. A null or blank id marks a new highlight, as it does there. A list
// or item of the wrong shape is left for that validation to report.
func (req *EntryWrite) parseSentHighlights() error {
	items, _ := req.Data["highlights"].([]any)
	if err := CheckHighlightCount(items); err != nil {
		return err
	}
	for i, item := range items {
		h, _ := item.(map[string]any)
		if h["id"] == nil {
			continue
		}
		s, ok := h["id"].(string)
		s = strings.TrimSpace(s)
		if ok && s == "" {
			continue
		}
		if !ok || !uuidPattern.MatchString(s) {
			return InvalidField("data.highlights.id", &i, "must be a UUID")
		}
		req.SentHighlights = append(req.SentHighlights, SentHighlight{Index: i, ID: strings.ToLower(s)})
	}
	return nil
}

// EntryWriteResult is the structured content of add_or_update_profile_entry (profile-write.v1 section 5).
type EntryWriteResult struct {
	Revision *WrittenRevision `json:"revision"`
	Entry    EntryResult      `json:"entry"`
}

// WrittenRevision names the profile revision a write appended.
type WrittenRevision struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// BatchWriteResult is the structured content of batch_upsert_profile_entries (profile-write.v1
// section 5). Sections is always empty until the tool accepts sections.
type BatchWriteResult struct {
	Revision *WrittenRevision   `json:"revision"`
	Sections []struct{}         `json:"sections"`
	Entries  []BatchEntryResult `json:"entries"`
}

// BatchEntryResult is an entry result at its position in the request's entries.
type BatchEntryResult struct {
	Index int `json:"index"`
	EntryResult
}

// EntryResult names a written entry. It carries no profile text.
type EntryResult struct {
	EntryID      string   `json:"entry_id"`
	SectionID    string   `json:"section_id"`
	Version      int      `json:"version"`
	Outcome      string   `json:"outcome"`
	HighlightIDs []string `json:"highlight_ids"`
}
