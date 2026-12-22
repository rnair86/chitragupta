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

// ProfileWriteSchemaVersion is the profile write input version this server accepts (profile-write.v1 section 1).
const ProfileWriteSchemaVersion = 1

// EntryWriteRequest is an add_or_update_profile_entry call that passed every check that needs no
// stored data. IdempotencyKey and RequestHash are "" when the caller sent no key. SectionID is set on
// a create; EntryID, ExpectedVersion, RemoveHighlightIDs and SentHighlights on an update.
// DisplayStyle is "" and IsFeatured nil when the caller left them out.
type EntryWriteRequest struct {
	IdempotencyKey     string
	RequestHash        string
	SectionID          string
	EntryID            string
	ExpectedVersion    int
	Data               map[string]any
	RemoveHighlightIDs []string
	SentHighlights     []SentHighlight
	DisplayStyle       string
	IsFeatured         *bool
}

var profileEntryKeys = []string{
	"schema_version", "idempotency_key", "section_id", "entry_id", "expected_version", "data",
	"remove_highlight_ids", "display_style", "is_featured",
}

// ParseEntryWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 and reports the
// first failure.
func ParseEntryWrite(raw []byte) (EntryWriteRequest, error) {
	var req EntryWriteRequest
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return req, invalidArguments()
	}
	if err := checkSchemaVersion(args, ProfileWriteSchemaVersion); err != nil {
		return req, err
	}
	for _, key := range slices.Sorted(maps.Keys(args)) {
		if !slices.Contains(profileEntryKeys, key) {
			// An empty name would leave the error's field empty, so it is shown quoted.
			return req, InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	var err error
	if req.IdempotencyKey, err = idempotencyKey(args); err != nil {
		return req, err
	}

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
		if err := req.checkDuplicateHighlights(); err != nil {
			return req, err
		}
	}
	if req.IdempotencyKey == "" {
		return req, nil
	}
	// data is the one value no rule has read yet, so only it can hold a number RFC 8785 cannot write.
	if req.RequestHash, err = requestHash(AddOrUpdateProfileEntryTool, args); err != nil {
		return req, InvalidField("data", nil, "holds a number that is too large")
	}
	return req, nil
}

func (req *EntryWriteRequest) parseCreateTarget(args map[string]any) error {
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

func (req *EntryWriteRequest) parseUpdateTarget(args map[string]any) error {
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

func (req *EntryWriteRequest) checkDuplicateHighlights() error {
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
func (req *EntryWriteRequest) parseSentHighlights() error {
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

// EntryResult names a written entry. It carries no profile text.
type EntryResult struct {
	EntryID      string   `json:"entry_id"`
	SectionID    string   `json:"section_id"`
	Version      int      `json:"version"`
	Outcome      string   `json:"outcome"`
	HighlightIDs []string `json:"highlight_ids"`
}
