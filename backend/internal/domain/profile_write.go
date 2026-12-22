package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"uuid"
)

// AddOrUpdateProfileEntryTool is the MCP tool name of the single entry write (profile-write.v1 section 2).
const AddOrUpdateProfileEntryTool = "add_or_update_profile_entry"

// ProfileWriteSchemaVersion is the profile write input version this server accepts (profile-write.v1 section 1).
const ProfileWriteSchemaVersion = 1

// EntryWriteRequest is an add_or_update_profile_entry call that passed every check that needs no
// stored data. EntryID is "" on a create and SectionID on an update. DisplayStyle is "" and
// IsFeatured nil when the caller left them out.
type EntryWriteRequest struct {
	SectionID          string
	EntryID            string
	ExpectedVersion    int
	Data               map[string]any
	RemoveHighlightIDs []string
	DisplayStyle       string
	IsFeatured         *bool
}

var profileEntryKeys = []string{
	"schema_version", "idempotency_key", "section_id", "entry_id", "expected_version", "data",
	"remove_highlight_ids", "display_style", "is_featured",
}

// ParseEntryWrite runs the shape and duplicate steps of profile-write.v1 section 4.1 and reports the
// first failure. Idempotency keys are refused until they ship, so one is never silently ignored.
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
	if _, present := args["idempotency_key"]; present {
		return req, &Error{
			Code:    "unsupported_field",
			Message: "Some fields are not supported yet",
			Details: []Detail{{Field: "idempotency_key", Message: "This field is not supported yet"}},
		}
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
	return req, req.checkDuplicateHighlights()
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
	for _, h := range SentHighlightIDs(req.Data) {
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

// SentHighlight is a highlight ID in a request, at its position in data.highlights.
type SentHighlight struct {
	Index int
	ID    string
}

// SentHighlightIDs lists the IDs in unvalidated data.highlights, in the form ValidateEntryData
// stores them. Items and IDs it cannot read are left for that validation to report.
func SentHighlightIDs(data map[string]any) []SentHighlight {
	var out []SentHighlight
	items, _ := data["highlights"].([]any)
	for i, item := range items {
		h, _ := item.(map[string]any)
		s, _ := h["id"].(string)
		if id, err := uuid.Parse(strings.TrimSpace(s)); err == nil {
			out = append(out, SentHighlight{Index: i, ID: id.String()})
		}
	}
	return out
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
