package domain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// AddOrUpdateProfileEntryTool is the MCP tool name of the single entry write (profile-write.v1 section 2).
const AddOrUpdateProfileEntryTool = "add_or_update_profile_entry"

// EntryCreateRequest is an add_or_update_profile_entry create that passed every check that needs no
// stored data. DisplayStyle is "" and IsFeatured nil when the caller left them out.
type EntryCreateRequest struct {
	SectionID    string
	Data         map[string]any
	DisplayStyle string
	IsFeatured   *bool
}

var profileEntryKeys = []string{
	"schema_version", "idempotency_key", "section_id", "entry_id", "expected_version", "data",
	"remove_highlight_ids", "display_style", "is_featured",
}

// ParseEntryCreate runs the shape step of profile-write.v1 section 4.1 and reports the first failure.
// Updates and idempotency keys are refused until they ship, so neither is ever silently ignored.
func ParseEntryCreate(raw []byte) (EntryCreateRequest, error) {
	var req EntryCreateRequest
	// IsValid also refuses duplicate names and invalid UTF-8, which decoding would paper over.
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !jsontext.Value(raw).IsValid() || dec.Decode(&args) != nil || args == nil {
		return req, invalidArguments()
	}
	if err := checkSchemaVersion(args); err != nil {
		return req, err
	}
	for _, key := range slices.Sorted(maps.Keys(args)) {
		if !slices.Contains(profileEntryKeys, key) {
			// An empty name would leave the error's field empty, so it is shown quoted.
			return req, InvalidField(cmp.Or(key, `""`), nil, "Unknown field")
		}
	}
	for _, key := range []string{"entry_id", "idempotency_key"} {
		if _, present := args[key]; present {
			return req, &Error{
				Code:    "unsupported_field",
				Message: "Some fields are not supported yet",
				Details: []Detail{{Field: key, Message: "This field is not supported yet"}},
			}
		}
	}
	for _, key := range []string{"expected_version", "remove_highlight_ids"} {
		if _, present := args[key]; present {
			return req, InvalidField(key, nil, "is not allowed when creating an entry")
		}
	}

	v, present := args["section_id"]
	if !present {
		return req, InvalidField("section_id", nil, "is required")
	}
	id, err := uuidValue("section_id", v)
	if err != nil {
		return req, err
	}
	req.SectionID = strings.ToLower(id)

	v, present = args["data"]
	if !present {
		return req, InvalidField("data", nil, "is required")
	}
	var ok bool
	if req.Data, ok = v.(map[string]any); !ok {
		return req, InvalidField("data", nil, "must be a JSON object")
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
	return req, nil
}

// BracketDetailIndexes rewrites a coded error's list positions into the field path, as a single-item
// write reports them: data.highlights[1].text, with no index (profile-write.v1 section 6).
func BracketDetailIndexes(err *Error) {
	for i, detail := range err.Details {
		if detail.Index == nil {
			continue
		}
		at := "[" + strconv.Itoa(*detail.Index) + "]"
		if rest, ok := strings.CutPrefix(detail.Field, "data.highlights"); ok {
			err.Details[i].Field = "data.highlights" + at + rest
		} else {
			err.Details[i].Field = detail.Field + at
		}
		err.Details[i].Index = nil
	}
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
