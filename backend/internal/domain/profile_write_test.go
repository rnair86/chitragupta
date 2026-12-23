package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const entrySectionID = "01960a3e-8000-7a00-8000-000000000101"

func TestParseEntryWrite(t *testing.T) {
	got, err := ParseEntryWrite([]byte(`{"schema_version":1,"section_id":"01960A3E-8000-7A00-8000-000000000101",` +
		`"data":{"name":"A","custom":{"n":1.50}},"display_style":"compact","is_featured":false}`))
	if err != nil {
		t.Fatal(err)
	}
	featured := false
	want := EntryWriteRequest{
		SectionID:    entrySectionID,
		Data:         map[string]any{"name": "A", "custom": map[string]any{"n": json.Number("1.50")}},
		DisplayStyle: "compact",
		IsFeatured:   &featured,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v, want %+v", got, want)
	}

	got, err = ParseEntryWrite([]byte(`{"schema_version":1,"section_id":"` + entrySectionID + `","data":{}}`))
	if err != nil || got.DisplayStyle != "" || got.IsFeatured != nil {
		t.Errorf("omitted flags = %+v, %v", got, err)
	}
}

func TestParseEntryWriteFailures(t *testing.T) {
	const tail = `"section_id":"` + entrySectionID + `","data":{}`
	with := func(extra string) string { return `{"schema_version":1,` + tail + `,` + extra + `}` }
	tests := []struct {
		name, input, code, field, message string
	}{
		{"not an object", `[]`, "invalid_input", "", ""},
		{"null", `null`, "invalid_input", "", ""},
		{"not JSON", `{`, "invalid_input", "", ""},
		{"trailing data", `{"schema_version":1} {}`, "invalid_input", "", ""},
		{"duplicate key", with(`"schema_version":1`), "invalid_input", "", ""},
		{"duplicate nested key", `{"schema_version":1,"section_id":"` + entrySectionID + `","data":{"a":1,"a":2}}`, "invalid_input", "", ""},
		{"no schema version", `{` + tail + `}`, "invalid_input", "schema_version", "is required"},
		{"string schema version", `{"schema_version":"1"}`, "invalid_input", "schema_version", "must be an integer"},
		{"later schema version wins over everything", `{"schema_version":2,"nope":1}`, "unsupported_schema_version", "schema_version", "Supported versions: 1"},
		{"unknown keys in byte order", with(`"zeta":1,"alpha":1`), "invalid_input", "alpha", "Unknown field"},
		{"empty key", with(`"":1`), "invalid_input", `""`, "Unknown field"},
		{"unknown before update", with(`"entry_id":"x","nope":1`), "invalid_input", "nope", "Unknown field"},
		{"empty key value", with(`"idempotency_key":""`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -"},
		{"key with a space", with(`"idempotency_key":"a b"`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -"},
		{"key too long", with(`"idempotency_key":"` + strings.Repeat("k", 129) + `"`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -"},
		{"key not text", with(`"idempotency_key":1`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -"},
		{"null key", with(`"idempotency_key":null`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -"},
		{"expected version", with(`"expected_version":1`), "invalid_input", "expected_version", "is not allowed when creating an entry"},
		{"section ref is for batches", with(`"section_ref":"a"`), "invalid_input", "section_ref", "Unknown field"},
		{"removed highlights", with(`"remove_highlight_ids":[]`), "invalid_input", "remove_highlight_ids", "is not allowed when creating an entry"},
		{"no section", `{"schema_version":1,"data":{}}`, "invalid_input", "section_id", "is required"},
		{"section not a uuid", `{"schema_version":1,"section_id":"work","data":{}}`, "invalid_input", "section_id", "must be a UUID"},
		{"no data", `{"schema_version":1,"section_id":"` + entrySectionID + `"}`, "invalid_input", "data", "is required"},
		{"null data", `{"schema_version":1,"section_id":"` + entrySectionID + `","data":null}`, "invalid_input", "data", "must be a JSON object"},
		{"display style not text", with(`"display_style":1`), "invalid_input", "display_style", "must be one of full, compact"},
		{"unknown display style", with(`"display_style":""`), "invalid_input", "display_style", "must be one of full, compact"},
		{"featured not a boolean", with(`"is_featured":null`), "invalid_input", "is_featured", "must be true or false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseEntryWrite([]byte(tt.input))
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != tt.code {
				t.Fatalf("error = %v, want %s", err, tt.code)
			}
			if tt.field == "" {
				return
			}
			want := []Detail{{Field: tt.field, Message: tt.message}}
			if !reflect.DeepEqual(coded.Details, want) {
				t.Errorf("details = %+v, want %+v", coded.Details, want)
			}
		})
	}
}

func TestParseEntryWriteIdempotencyKey(t *testing.T) {
	parse := func(input string) EntryWriteRequest {
		t.Helper()
		req, err := ParseEntryWrite([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	key := "Az09._:-" + strings.Repeat("k", 120)
	first := parse(`{"schema_version":1,"idempotency_key":"` + key + `","section_id":"` + entrySectionID + `","data":{"name":"A","n":1}}`)
	// SHA-256 of the tool name, a line feed and the canonical input without the key.
	sum := sha256.Sum256([]byte("add_or_update_profile_entry\n" +
		`{"data":{"n":1,"name":"A"},"schema_version":1,"section_id":"` + entrySectionID + `"}`))
	if first.IdempotencyKey != key || first.RequestHash != hex.EncodeToString(sum[:]) {
		t.Errorf("key = %q, hash = %s, want %x", first.IdempotencyKey, first.RequestHash, sum)
	}
}

// A number RFC 8785 cannot write is an entry data error, which data validation reports after the token,
// key, ID and version checks. The empty hash matches no stored record until then.
func TestParseEntryWriteLeavesAnUnhashableNumberToDataValidation(t *testing.T) {
	req, err := ParseEntryWrite([]byte(`{"schema_version":1,"idempotency_key":"k","section_id":"` + entrySectionID +
		`","data":{"custom":{"n":1e400}}}`))
	if err != nil || req.IdempotencyKey != "k" || req.RequestHash != "" {
		t.Errorf("request = %+v, %v", req, err)
	}
}

const (
	entryID  = "01960a3e-9000-7b00-8000-000000000201"
	bulletID = "01960a3e-a000-7c00-8000-000000000301"
	otherID  = "01960a3e-a000-7c00-8000-000000000302"
)

func TestParseEntryWriteUpdate(t *testing.T) {
	got, err := ParseEntryWrite([]byte(`{"schema_version":1,"entry_id":"` + strings.ToUpper(entryID) + `","expected_version":7,` +
		`"data":{},"remove_highlight_ids":["` + strings.ToUpper(bulletID) + `"],"is_featured":true}`))
	if err != nil {
		t.Fatal(err)
	}
	featured := true
	want := EntryWriteRequest{
		EntryID: entryID, ExpectedVersion: 7, Data: map[string]any{},
		RemoveHighlightIDs: []string{bulletID}, IsFeatured: &featured,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v, want %+v", got, want)
	}
}

func TestParseEntryWriteUpdateFailures(t *testing.T) {
	update := func(extra string) string {
		return `{"schema_version":1,"entry_id":"` + entryID + `","expected_version":1,` + extra + `}`
	}
	removing := func(ids ...string) string {
		return update(`"data":{},"remove_highlight_ids":["` + strings.Join(ids, `","`) + `"]`)
	}
	highlights := func(extra string, ids ...string) string {
		items := []string{}
		for _, id := range ids {
			items = append(items, `{"id":"`+id+`","text":"x"}`)
		}
		return update(`"data":{"highlights":[` + strings.Join(items, ",") + `]}` + extra)
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = NewID()
	}
	index := func(i int) *int { return &i }
	for name, tc := range map[string]struct {
		input, field, message string
		index                 *int
	}{
		"section_id": {
			input: update(`"data":{},"section_id":"` + entrySectionID + `"`), field: "section_id",
			message: "is not allowed when updating an entry",
		},
		"entry_id not a uuid": {
			input: `{"schema_version":1,"entry_id":null,"expected_version":1,"data":{}}`, field: "entry_id", message: "must be a UUID",
		},
		"no expected_version": {
			input: `{"schema_version":1,"entry_id":"` + entryID + `","data":{}}`, field: "expected_version", message: "is required",
		},
		"version zero": {
			input: `{"schema_version":1,"entry_id":"` + entryID + `","expected_version":0,"data":{}}`,
			field: "expected_version", message: "must be a whole number of 1 or more",
		},
		"no data":          {input: `{"schema_version":1,"entry_id":"` + entryID + `","expected_version":1}`, field: "data", message: "is required"},
		"removals no list": {input: update(`"data":{},"remove_highlight_ids":null`), field: "remove_highlight_ids", message: "must be a list"},
		"removal no uuid":  {input: removing(bulletID, "x"), field: "remove_highlight_ids", message: "must be a UUID", index: index(1)},
		"101 removals":     {input: removing(many...), field: "remove_highlight_ids", message: "must have at most 100 items"},
		"removed twice": {
			input: removing(bulletID, strings.ToUpper(bulletID)), field: "remove_highlight_ids",
			message: "repeats an earlier highlight", index: index(1),
		},
		"sent twice": {
			input: highlights("", bulletID, otherID, strings.ToUpper(bulletID)), field: "data.highlights.id",
			message: "repeats an earlier highlight", index: index(2),
		},
		"sent and removed": {
			input: highlights(`,"remove_highlight_ids":["`+bulletID+`"]`, otherID, bulletID), field: "data.highlights.id",
			message: "is also in remove_highlight_ids", index: index(1),
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseEntryWrite([]byte(tc.input))
			var coded *Error
			want := []Detail{{Field: tc.field, Message: tc.message, Index: tc.index}}
			if !errors.As(err, &coded) || coded.Code != "invalid_input" || !reflect.DeepEqual(coded.Details, want) {
				t.Errorf("error = %v, details = %+v, want %+v", err, coded, want)
			}
		})
	}
}

// Ids are not allowed on a create at all, so the update-only checks leave a create to the later
// step that says so, after its section is resolved.
func TestParseEntryWriteLeavesCreateHighlightsToLaterSteps(t *testing.T) {
	items := strings.Repeat(`,{"id":"`+bulletID+`","text":"x"}`, 101)[1:]
	_, err := ParseEntryWrite([]byte(`{"schema_version":1,"section_id":"` + entrySectionID + `","data":{"highlights":[` +
		items + `]}}`))
	if err != nil {
		t.Errorf("error = %v", err)
	}
}

func TestParseEntryWriteUpdateHighlights(t *testing.T) {
	parse := func(highlights, extra string) (EntryWriteRequest, error) {
		return ParseEntryWrite([]byte(`{"schema_version":1,"entry_id":"` + entryID + `","expected_version":1,` +
			`"data":{"highlights":[` + highlights + `]}` + extra + `}`))
	}
	got, err := parse(`{"text":"a"},{"id":null,"text":"b"},{"id":"  ","text":"c"},{"id":" `+strings.ToUpper(bulletID)+` ","text":"d"}`, "")
	if err != nil || !reflect.DeepEqual(got.SentHighlights, []SentHighlight{{Index: 3, ID: bulletID}}) {
		t.Errorf("sent = %+v, %v", got.SentHighlights, err)
	}

	removals := make([]string, 100)
	for i := range removals {
		removals[i] = NewID()
	}
	if _, err := parse(strings.Repeat(`,{"text":"x"}`, 100)[1:], `,"remove_highlight_ids":["`+strings.Join(removals, `","`)+`"]`); err != nil {
		t.Errorf("100 highlights and 100 removals = %v", err)
	}

	index := 1
	compact := strings.ReplaceAll(bulletID, "-", "")
	for name, tc := range map[string]struct {
		highlights string
		want       Detail
	}{
		// The cap comes before the duplicate check and the id check.
		"101 items": {
			highlights: strings.Repeat(`,{"id":"`+bulletID+`","text":"x"}`, 101)[1:],
			want:       Detail{Field: "data.highlights", Message: "must have at most 100 items"},
		},
		"compact id": {highlights: `{"text":"a"},{"id":"` + compact + `","text":"x"}`},
		"braced id":  {highlights: `{"text":"a"},{"id":"{` + bulletID + `}","text":"x"}`},
		"urn id":     {highlights: `{"text":"a"},{"id":"urn:uuid:` + bulletID + `","text":"x"}`},
		"not an id":  {highlights: `{"text":"a"},{"id":"x","text":"x"}`},
		"number id":  {highlights: `{"text":"a"},{"id":5,"text":"x"}`},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.want.Field == "" {
				tc.want = Detail{Field: "data.highlights.id", Index: &index, Message: "must be a UUID"}
			}
			_, err := parse(tc.highlights, "")
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != "invalid_input" || !reflect.DeepEqual(coded.Details, []Detail{tc.want}) {
				t.Errorf("error = %v, details = %+v, want %+v", err, coded, tc.want)
			}
		})
	}
}

// Each tool passes its own version, so raising one tool's version leaves the others alone.
func TestCheckSchemaVersionUsesTheCallersVersion(t *testing.T) {
	if err := checkSchemaVersion(map[string]any{"schema_version": json.Number("2")}, 2); err != nil {
		t.Errorf("version 2 for a tool at 2 = %v", err)
	}
	var coded *Error
	err := checkSchemaVersion(map[string]any{"schema_version": json.Number("1")}, 2)
	if !errors.As(err, &coded) || coded.Code != "unsupported_schema_version" || coded.Details[0].Message != "Supported versions: 2" {
		t.Errorf("version 1 for a tool at 2 = %v", err)
	}
}

func batchOf(items ...string) []byte {
	return []byte(`{"schema_version":1,"entries":[` + strings.Join(items, ",") + `]}`)
}

const (
	batchCreate = `{"section_id":"` + entrySectionID + `","data":{}}`
	batchUpdate = `{"entry_id":"` + entryID + `","expected_version":1,"data":{}}`
)

func TestParseBatchWrite(t *testing.T) {
	got, err := ParseBatchWrite(batchOf(
		`{"section_id":"`+strings.ToUpper(entrySectionID)+`","data":{"name":"A"},"display_style":"compact"}`,
		`{"entry_id":"`+strings.ToUpper(entryID)+`","expected_version":7,"data":{"highlights":[{"id":"`+bulletID+`","text":"x"}]},`+
			`"remove_highlight_ids":["`+strings.ToUpper(otherID)+`"],"is_featured":false}`,
		// Entries may share a section.
		batchCreate,
	), nil)
	if err != nil {
		t.Fatal(err)
	}
	featured := false
	want := BatchWriteRequest{Entries: []EntryWrite{
		{SectionID: entrySectionID, Data: map[string]any{"name": "A"}, DisplayStyle: "compact"},
		{
			EntryID: entryID, ExpectedVersion: 7, IsFeatured: &featured,
			Data:               map[string]any{"highlights": []any{map[string]any{"id": bulletID, "text": "x"}}},
			RemoveHighlightIDs: []string{otherID},
			SentHighlights:     []SentHighlight{{Index: 0, ID: bulletID}},
		},
		{SectionID: entrySectionID, Data: map[string]any{}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v, want %+v", got, want)
	}
}

func TestParseBatchWriteCapsEntriesAt200(t *testing.T) {
	items := make([]string, 201)
	for i := range items {
		items[i] = batchCreate
	}
	got, err := ParseBatchWrite(batchOf(items[:200]...), nil)
	if err != nil || len(got.Entries) != 200 {
		t.Errorf("200 entries = %d, %v", len(got.Entries), err)
	}
	_, err = ParseBatchWrite(batchOf(items...), nil)
	var coded *Error
	want := []Detail{{Field: "entries", Message: "must have at most 200 items"}}
	if !errors.As(err, &coded) || !reflect.DeepEqual(coded.Details, want) {
		t.Errorf("201 entries = %v", err)
	}
}

func TestParseBatchWriteFailures(t *testing.T) {
	const empty = "Send basics, sections or entries"
	index := func(i int) *int { return &i }
	removing := func(ids string) string {
		return `{"entry_id":"` + entryID + `","expected_version":1,"data":{},"remove_highlight_ids":[` + ids + `]}`
	}
	for name, tc := range map[string]struct {
		input          []byte
		code           string
		field, message string
		index          *int
	}{
		"not an object":       {[]byte(`[]`), "invalid_input", "", "", nil},
		"later schema":        {[]byte(`{"schema_version":2}`), "unsupported_schema_version", "schema_version", "Supported versions: 1", nil},
		"basics":              {[]byte(`{"schema_version":1,"basics":{}}`), "invalid_input", "basics.expected_version", "is required", nil},
		"a single-entry key":  {[]byte(`{"schema_version":1,"section_id":"x"}`), "invalid_input", "section_id", "Unknown field", nil},
		"bad key":             {[]byte(`{"schema_version":1,"idempotency_key":"a b"}`), "invalid_input", "idempotency_key", "must be 1 to 128 characters from A-Z a-z 0-9 . _ : -", nil},
		"no entries":          {[]byte(`{"schema_version":1}`), "invalid_input", "entries", empty, nil},
		"empty entries":       {batchOf(), "invalid_input", "entries", empty, nil},
		"null entries":        {[]byte(`{"schema_version":1,"entries":null}`), "invalid_input", "entries", "must be a list", nil},
		"entries object":      {[]byte(`{"schema_version":1,"entries":{}}`), "invalid_input", "entries", "must be a list", nil},
		"item not an object":  {batchOf(batchCreate, `null`), "invalid_input", "entries", "must be an object", index(1)},
		"envelope key inside": {batchOf(`{"schema_version":1,"data":{}}`), "invalid_input", "entries.schema_version", "Unknown field", index(0)},
		"empty item key":      {batchOf(`{"":1}`), "invalid_input", `entries.""`, "Unknown field", index(0)},
		"create with version": {
			batchOf(`{"section_id":"` + entrySectionID + `","expected_version":1,"data":{}}`),
			"invalid_input", "entries.expected_version", "is not allowed when creating an entry", index(0),
		},
		"update with section": {
			batchOf(batchCreate, `{"entry_id":"`+entryID+`","expected_version":1,"section_id":"`+entrySectionID+`","data":{}}`),
			"invalid_input", "entries.section_id", "is not allowed when updating an entry", index(1),
		},
		"no data": {batchOf(`{"section_id":"` + entrySectionID + `"}`), "invalid_input", "entries.data", "is required", index(0)},
		"removal not a uuid": {
			batchOf(batchCreate, removing(`"`+bulletID+`","x"`)),
			"invalid_input", "entries.remove_highlight_ids[1]", "must be a UUID", index(1),
		},
		"highlight id not a uuid": {
			batchOf(`{"entry_id":"` + entryID + `","expected_version":1,"data":{"highlights":[{"text":"a"},{"id":"x","text":"b"}]}}`),
			"invalid_input", "entries.data.highlights[1].id", "must be a UUID", index(0),
		},
		"first bad item only": {
			batchOf(`{"data":{}}`, `7`), "invalid_input", "entries.section_id", "is required", index(0),
		},
		"same entry twice": {
			batchOf(batchUpdate, batchCreate, strings.Replace(batchUpdate, entryID, strings.ToUpper(entryID), 1)),
			"invalid_input", "entries.entry_id", "repeats an earlier entry", index(2),
		},
		"highlight removed twice": {
			batchOf(batchCreate, removing(`"`+bulletID+`","`+bulletID+`"`)),
			"invalid_input", "entries.remove_highlight_ids[1]", "repeats an earlier highlight", index(1),
		},
		// Every item's shape is checked before any duplicate.
		"shape before duplicates": {
			batchOf(batchUpdate, batchUpdate, `{"data":{}}`), "invalid_input", "entries.section_id", "is required", index(2),
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBatchWrite(tc.input, nil)
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != tc.code {
				t.Fatalf("error = %v, want %s", err, tc.code)
			}
			if tc.field == "" {
				return
			}
			want := []Detail{{Field: tc.field, Message: tc.message, Index: tc.index}}
			if !reflect.DeepEqual(coded.Details, want) {
				t.Errorf("details = %+v, want %+v", coded.Details, want)
			}
		})
	}
}

func TestParseBatchWriteIdempotencyKey(t *testing.T) {
	got, err := ParseBatchWrite([]byte(`{"schema_version":1,"idempotency_key":"import-1","entries":[{"section_id":"`+
		entrySectionID+`","data":{"name":"A"}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	// SHA-256 of the tool name, a line feed and the canonical input without the key.
	sum := sha256.Sum256([]byte("batch_upsert_profile_entries\n" +
		`{"entries":[{"data":{"name":"A"},"section_id":"` + entrySectionID + `"}],"schema_version":1}`))
	if got.IdempotencyKey != "import-1" || got.RequestHash != hex.EncodeToString(sum[:]) {
		t.Errorf("key = %q, hash = %s, want %x", got.IdempotencyKey, got.RequestHash, sum)
	}

	unkeyed, err := ParseBatchWrite(batchOf(batchCreate), nil)
	if err != nil || unkeyed.RequestHash != "" {
		t.Errorf("unkeyed = %+v, %v", unkeyed, err)
	}

	// As for one entry, a number that cannot be hashed is left to data validation.
	huge, err := ParseBatchWrite([]byte(`{"schema_version":1,"idempotency_key":"k","entries":[{"section_id":"`+
		entrySectionID+`","data":{"custom":{"n":1e400}}}]}`), nil)
	if err != nil || huge.RequestHash != "" {
		t.Errorf("unhashable = %+v, %v", huge, err)
	}
}

func TestParseBatchWriteSections(t *testing.T) {
	got, err := ParseBatchWrite([]byte(`{"schema_version":1,"sections":[`+
		`{"section_id":"`+strings.ToUpper(entrySectionID)+`","expected_version":2,"title":"  Experience "},`+
		`{"ref":"talks.v1:a_B-2","title":"Talks"}],`+
		`"entries":[{"section_ref":"talks.v1:a_B-2","data":{}},{"section_ref":"talks.v1:a_B-2","data":{}},`+batchCreate+`]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := BatchWriteRequest{
		Sections: []SectionWrite{
			{SectionID: entrySectionID, ExpectedVersion: 2, Title: "Experience"},
			{Ref: "talks.v1:a_B-2", Title: "Talks"},
		},
		Entries: []EntryWrite{
			{SectionRef: "talks.v1:a_B-2", Data: map[string]any{}},
			{SectionRef: "talks.v1:a_B-2", Data: map[string]any{}},
			{SectionID: entrySectionID, Data: map[string]any{}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v, want %+v", got, want)
	}

	// Either list alone is enough, and an empty one is allowed beside a filled one.
	for _, input := range []string{
		`{"schema_version":1,"sections":[{"ref":"a","title":"A"}]}`,
		`{"schema_version":1,"sections":[{"ref":"a","title":"A"}],"entries":[]}`,
		`{"schema_version":1,"sections":[],"entries":[` + batchCreate + `]}`,
	} {
		if _, err := ParseBatchWrite([]byte(input), nil); err != nil {
			t.Errorf("%s = %v", input, err)
		}
	}
}

func TestParseBatchWriteSectionFailures(t *testing.T) {
	const (
		refPattern = "must be 1 to 64 characters from A-Z a-z 0-9 . _ : -"
		rename     = `{"section_id":"` + entrySectionID + `","expected_version":1,"title":"A"}`
		create     = `{"ref":"a","title":"A"}`
		byRef      = `{"section_ref":"a","data":{}}`
	)
	sections := func(items ...string) string {
		return `{"schema_version":1,"sections":[` + strings.Join(items, ",") + `]}`
	}
	both := func(sectionItems, entryItems string) string {
		return `{"schema_version":1,"sections":[` + sectionItems + `],"entries":[` + entryItems + `]}`
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = `{"ref":"r` + strconv.Itoa(i) + `","title":"A"}`
	}
	if got, err := ParseBatchWrite([]byte(sections(many[:50]...)), nil); err != nil || len(got.Sections) != 50 {
		t.Errorf("50 sections = %d, %v", len(got.Sections), err)
	}
	index := func(i int) *int { return &i }
	for name, tc := range map[string]struct {
		input, field, message string
		index                 *int
	}{
		"both lists empty":   {`{"schema_version":1,"sections":[],"entries":[]}`, "entries", "Send basics, sections or entries", nil},
		"null sections":      {`{"schema_version":1,"sections":null}`, "sections", "must be a list", nil},
		"sections object":    {`{"schema_version":1,"sections":{}}`, "sections", "must be a list", nil},
		"51 sections":        {sections(many...), "sections", "must have at most 50 items", nil},
		"item not an object": {sections(create, `7`), "sections", "must be an object", index(1)},
		"unknown key":        {sections(`{"ref":"a","title":"A","is_hidden":true}`), "sections.is_hidden", "Unknown field", index(0)},
		"both ids": {
			sections(`{"section_id":"` + entrySectionID + `","ref":"a","expected_version":1,"title":"A"}`),
			"sections.ref", "is not allowed together with section_id", index(0),
		},
		"neither id":          {sections(`{"title":"A"}`), "sections.section_id", "Send section_id to rename or ref to create", index(0)},
		"create with version": {sections(`{"ref":"a","title":"A","expected_version":1}`), "sections.expected_version", "is not allowed when creating a section", index(0)},
		"section id not uuid": {sections(`{"section_id":"x","expected_version":1,"title":"A"}`), "sections.section_id", "must be a UUID", index(0)},
		"rename no version":   {sections(`{"section_id":"` + entrySectionID + `","title":"A"}`), "sections.expected_version", "is required", index(0)},
		"version zero":        {sections(`{"section_id":"` + entrySectionID + `","expected_version":0,"title":"A"}`), "sections.expected_version", "must be a whole number of 1 or more", index(0)},
		"no title":            {sections(`{"ref":"a"}`), "sections.title", "is required", index(0)},
		"blank title":         {sections(`{"ref":"a","title":"  "}`), "sections.title", "is required", index(0)},
		"title not text":      {sections(`{"ref":"a","title":1}`), "sections.title", "must be text", index(0)},
		"two line title":      {sections(`{"ref":"a","title":"a\nb"}`), "sections.title", "must be a single line", index(0)},
		"long title":          {sections(`{"ref":"a","title":"` + strings.Repeat("a", 201) + `"}`), "sections.title", "must be at most 200 characters", index(0)},
		"empty ref":           {sections(`{"ref":"","title":"A"}`), "sections.ref", refPattern, index(0)},
		"long ref":            {sections(`{"ref":"` + strings.Repeat("a", 65) + `","title":"A"}`), "sections.ref", refPattern, index(0)},
		"spaced ref":          {sections(`{"ref":"a b","title":"A"}`), "sections.ref", refPattern, index(0)},
		"ref not text":        {sections(`{"ref":1,"title":"A"}`), "sections.ref", refPattern, index(0)},
		"both targets": {
			both(create, `{"section_id":"`+entrySectionID+`","section_ref":"a","data":{}}`),
			"entries.section_ref", "is not allowed together with section_id", index(0),
		},
		"update with ref": {
			both(create, `{"entry_id":"`+entryID+`","expected_version":1,"section_ref":"a","data":{}}`),
			"entries.section_ref", "is not allowed when updating an entry", index(0),
		},
		"bad section_ref": {both(create, `{"section_ref":"a b","data":{}}`), "entries.section_ref", refPattern, index(0)},
		"same ref twice":  {sections(create, rename, create), "sections.ref", "repeats an earlier section", index(2)},
		"same section twice": {
			sections(rename, strings.Replace(rename, entrySectionID, strings.ToUpper(entrySectionID), 1)),
			"sections.section_id", "repeats an earlier section", index(1),
		},
		"undeclared ref":     {both(create, byRef+`,{"section_ref":"A","data":{}}`), "entries.section_ref", "names no section created in this request", index(1)},
		"ref with no create": {`{"schema_version":1,"entries":[` + byRef + `]}`, "entries.section_ref", "names no section created in this request", index(0)},
		// Every item's shape is checked before any duplicate, entries included.
		"shape before duplicates": {both(create+","+create, `{"data":{}}`), "entries.section_id", "is required", index(0)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBatchWrite([]byte(tc.input), nil)
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != "invalid_input" {
				t.Fatalf("error = %v, want invalid_input", err)
			}
			want := []Detail{{Field: tc.field, Message: tc.message, Index: tc.index}}
			if !reflect.DeepEqual(coded.Details, want) {
				t.Errorf("details = %+v, want %+v", coded.Details, want)
			}
		})
	}
}

// profile-write.v1 sections 5 and 8.1: the result's keys, and an empty sections list rather than null.
func TestBatchWriteResultJSON(t *testing.T) {
	raw, err := json.Marshal(BatchWriteResult{
		Sections: []SectionResult{},
		Entries: []BatchEntryResult{{Index: 0, EntryResult: EntryResult{
			EntryID: entryID, SectionID: entrySectionID, Version: 1, Outcome: "created", HighlightIDs: []string{},
		}}},
	})
	want := `{"revision":null,"sections":[],"entries":[{"index":0,"entry_id":"` + entryID + `","section_id":"` +
		entrySectionID + `","version":1,"outcome":"created","highlight_ids":[]}]}`
	if err != nil || string(raw) != want {
		t.Errorf("result = %s, %v, want %s", raw, err, want)
	}
}

func TestSectionResultJSON(t *testing.T) {
	raw, err := json.Marshal([]SectionResult{
		{Index: 0, Ref: "talks", SectionID: entrySectionID, Slug: "talks", Version: 1, Outcome: "created"},
		{Index: 1, SectionID: entrySectionID, Slug: "work", Version: 2, Outcome: "updated"},
	})
	want := `[{"index":0,"ref":"talks","section_id":"` + entrySectionID + `","slug":"talks","version":1,"outcome":"created"},` +
		`{"index":1,"section_id":"` + entrySectionID + `","slug":"work","version":2,"outcome":"updated"}]`
	if err != nil || string(raw) != want {
		t.Errorf("sections = %s, %v, want %s", raw, err, want)
	}
}

const basicsBody = `{"expected_version":2,"name":"N","title":"T","email":"e@example.com","phone":"1",` +
	`"location":{"address":"A","postalCode":"P","city":"C","region":"R","countryCode":"us"},` +
	`"links":[{"label":"L","url":"https://example.com"}],"summary_variants":[` +
	`{"name":"new","summary":"S"},{"id":"01960A3E-B000-7D00-8000-000000000401","name":"old","headline":"H","summary":"S"}],` +
	`"custom":{"n":1}}`

func basicsOf(body string) []byte {
	return []byte(`{"schema_version":1,"basics":` + body + `}`)
}

func TestParseBatchWriteBasics(t *testing.T) {
	var checked BasicsWrite
	got, err := ParseBatchWrite(basicsOf(basicsBody), func(b BasicsWrite) error { checked = b; return nil })
	if err != nil {
		t.Fatal(err)
	}
	want := BasicsWrite{
		ExpectedVersion: 2, Name: "N", Title: "T", Email: "e@example.com", Phone: "1",
		Location: Location{Address: "A", PostalCode: "P", City: "C", Region: "R", CountryCode: "us"},
		Links:    []Link{{Label: "L", URL: "https://example.com"}},
		SummaryVariants: []SummaryVariant{
			{Name: "new", Summary: "S"},
			{ID: "01960A3E-B000-7D00-8000-000000000401", Name: "old", Headline: "H", Summary: "S"},
		},
		// The first has no id, so only the second is looked up.
		SentVariants: []SentVariant{{Index: 1, ID: "01960a3e-b000-7d00-8000-000000000401"}},
		Custom:       map[string]any{"n": json.Number("1")},
	}
	if !reflect.DeepEqual(checked, want) || got.Basics == nil || !reflect.DeepEqual(*got.Basics, want) {
		t.Errorf("basics = %+v", checked)
	}

	refused := InvalidField("basics.email", nil, "no")
	if _, err := ParseBatchWrite(basicsOf(basicsBody), func(BasicsWrite) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("refused value = %v", err)
	}
}

func TestParseBatchWriteBasicsShapeFailures(t *testing.T) {
	replace := func(old, new string) string { return strings.Replace(basicsBody, old, new, 1) }
	for name, tc := range map[string]struct{ body, field string }{
		"not an object":      {`7`, "basics"},
		"null":               {`null`, "basics"},
		"unknown key":        {replace(`"name":"N"`, `"nope":1`), "basics.nope"},
		"no version":         {replace(`"expected_version":2,`, ``), "basics.expected_version"},
		"negative version":   {replace(`"expected_version":2`, `"expected_version":-1`), "basics.expected_version"},
		"fraction version":   {replace(`"expected_version":2`, `"expected_version":1.5`), "basics.expected_version"},
		"no name":            {replace(`"name":"N",`, ``), "basics.name"},
		"name type":          {replace(`"name":"N"`, `"name":null`), "basics.name"},
		"no location":        {replace(`"location":{"address":"A","postalCode":"P","city":"C","region":"R","countryCode":"us"},`, ``), "basics.location"},
		"location key":       {replace(`"city":"C"`, `"town":"C"`), "basics.location.town"},
		"location value":     {replace(`"city":"C"`, `"city":1`), "basics.location.city"},
		"links type":         {replace(`[{"label":"L","url":"https://example.com"}]`, `{}`), "basics.links"},
		"link type":          {replace(`{"label":"L","url":"https://example.com"}`, `1`), "basics.links[0]"},
		"link without url":   {replace(`,"url":"https://example.com"`, ``), "basics.links[0].url"},
		"no variants":        {`{"expected_version":0,"name":"","title":"","email":"","phone":"","location":{},"links":[],"custom":{}}`, "basics.summary_variants"},
		"variant type":       {replace(`{"name":"new","summary":"S"}`, `1`), "basics.summary_variants[0]"},
		"variant key":        {replace(`"headline":"H"`, `"tag":"H"`), "basics.summary_variants[1].tag"},
		"variant no summary": {replace(`{"name":"new","summary":"S"}`, `{"name":"new"}`), "basics.summary_variants[0].summary"},
		"variant id type":    {replace(`"name":"new",`, `"name":"new","id":1,`), "basics.summary_variants[0].id"},
		"variant id form":    {replace(`"name":"new",`, `"name":"new","id":"urn:x",`), "basics.summary_variants[0].id"},
		"variant id blank":   {replace(`"name":"new",`, `"name":"new","id":"",`), "basics.summary_variants[0].id"},
		"variant id spaces":  {replace(`"name":"new",`, `"name":"new","id":"   ",`), "basics.summary_variants[0].id"},
		"variant id padded":  {replace(`"id":"01960A3E-B000-7D00-8000-000000000401"`, `"id":" 01960A3E-B000-7D00-8000-000000000401 "`), "basics.summary_variants[1].id"},
		"no custom":          {replace(`,"custom":{"n":1}`, ``), "basics.custom"},
		"custom type":        {replace(`{"n":1}`, `[]`), "basics.custom"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseBatchWrite(basicsOf(tc.body), func(BasicsWrite) error {
				t.Error("values checked before the shape passed")
				return nil
			})
			var coded *Error
			if !errors.As(err, &coded) || coded.Code != "invalid_input" || coded.Details[0].Field != tc.field || coded.Details[0].Index != nil {
				t.Errorf("err = %v %+v, want invalid_input on %s", err, coded, tc.field)
			}
		})
	}
}

func TestParseBatchWriteBasicsNamesALeftOutObject(t *testing.T) {
	body := strings.Replace(basicsBody, `"location":{"address":"A","postalCode":"P","city":"C","region":"R","countryCode":"us"},`, ``, 1)
	_, err := ParseBatchWrite(basicsOf(body), nil)
	var coded *Error
	if !errors.As(err, &coded) || coded.Details[0].Message != "is required" {
		t.Errorf("err = %v %+v, want is required", err, coded)
	}
}

func TestAtBasics(t *testing.T) {
	index := 1
	for field, tc := range map[string]struct {
		index *int
		want  string
	}{
		"name":             {nil, "basics.name"},
		"links.url":        {&index, "basics.links[1].url"},
		"summary_variants": {&index, "basics.summary_variants[1]"},
	} {
		var coded *Error
		if err := AtBasics(InvalidField(field, tc.index, "x")); !errors.As(err, &coded) || coded.Details[0].Field != tc.want || coded.Details[0].Index != nil {
			t.Errorf("%s = %v, want %s", field, err, tc.want)
		}
	}
	plain := errors.New("disk")
	if AtBasics(plain) != plain {
		t.Error("an uncoded error changed")
	}
}
