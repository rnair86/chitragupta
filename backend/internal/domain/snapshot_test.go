package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// Vectors are copied verbatim from docs/contracts/profile-snapshot.v1.md section 5.
const (
	vector51Bytes = `{"basics":{"email":"jordan@example.com","links":[{"label":"Portfolio","url":"https://example.com/jordan"}],"location":{"city":"Springfield","countryCode":"US"},"name":"Jordan Example","summary_variants":[{"id":"01960a3e-b000-7d00-8000-000000000401","name":"Default","summary":"Builds reliable data pipelines for small teams."}],"title":"Data Engineer"},"sections":[{"entries":[{"data":{"employment_type":"full_time","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"name":"Example Robotics","position":"Data Engineer","startDate":"2022-03"},"display_style":"full","id":"01960a3e-9000-7b00-8000-000000000201","is_featured":false,"sort_order":0}],"entry_type":"work","id":"01960a3e-8000-7a00-8000-000000000101","is_custom":false,"is_hidden":false,"slug":"work","sort_order":0,"title":"Work"},{"entries":[],"entry_type":"education","id":"01960a3e-8000-7a00-8000-000000000102","is_custom":false,"is_hidden":true,"slug":"education","sort_order":1,"title":"Education"}],"snapshot_schema_version":1}`
	vector51Hash  = "5e48db9b83c6dbba4fbf3b38177c560db083030a91ced33dc0edbd01d1b6c9ab"
	vector53Hash  = "fcc453adeba1ccecdf3883e5f49d72c99ff6c85af54a925607f0d1d36502a16a"
)

func vector51Profile() Profile {
	deleted := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return Profile{
		Basics: ProfileBasics{
			UserID:   "01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60",
			Name:     "Jordan Example",
			Title:    "Data Engineer",
			Email:    "jordan@example.com",
			Phone:    "",
			Location: Location{City: "Springfield", CountryCode: "US"},
			Links:    []Link{{Label: "Portfolio", URL: "https://example.com/jordan"}},
			SummaryVariants: []SummaryVariant{{
				ID:      "01960a3e-b000-7d00-8000-000000000401",
				Name:    "Default",
				Summary: "Builds reliable data pipelines for small teams.",
			}},
			Custom:  map[string]any{},
			Version: 4,
		},
		Sections: []ProfileSection{
			{
				ID: "01960a3e-8000-7a00-8000-000000000102", Slug: "education", Title: "Education",
				EntryType: EntryTypeEducation, SortOrder: 1, IsHidden: true, Entries: []ProfileEntry{},
			},
			{
				ID: "01960a3e-8000-7a00-8000-000000000101", Slug: "work", Title: "Work",
				EntryType: EntryTypeWork, SortOrder: 0,
				Entries: []ProfileEntry{
					{
						ID: "01960a3e-9000-7b00-8000-000000000202", EntryType: EntryTypeWork,
						Data: map[string]any{
							"name": "Sample Logistics", "position": "Analyst",
							"startDate": "2019-06", "endDate": "2022-02",
						},
						DisplayStyle: "full", SortOrder: 1, Version: 2, DeletedAt: &deleted,
					},
					{
						ID: "01960a3e-9000-7b00-8000-000000000201", EntryType: EntryTypeWork,
						Data: map[string]any{
							"position":        "Data Engineer",
							"name":            "Example Robotics",
							"startDate":       "2022-03",
							"endDate":         "",
							"employment_type": "full_time",
							"custom":          map[string]any{},
							"highlights": []any{
								map[string]any{"text": "Cut nightly batch time from 4 hours to 50 minutes.", "id": "01960a3e-a000-7c00-8000-000000000301"},
								map[string]any{"text": "Mentored two junior engineers.", "id": "01960a3e-a000-7c00-8000-000000000302"},
							},
						},
						DisplayStyle: "full", SortOrder: 0, Version: 7,
						UpdatedAt: time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC),
					},
				},
			},
		},
	}
}

func TestSnapshotMatchesContractVector51(t *testing.T) {
	got, err := NewProfileSnapshot(vector51Profile())
	if err != nil {
		t.Fatal(err)
	}
	if string(got.JSON) != vector51Bytes {
		t.Errorf("bytes differ\n got: %s\nwant: %s", got.JSON, vector51Bytes)
	}
	if len(got.JSON) != 1150 {
		t.Errorf("len = %d, want 1150", len(got.JSON))
	}
	if got.ContentHash != vector51Hash {
		t.Errorf("hash = %s, want %s", got.ContentHash, vector51Hash)
	}
	if got.SchemaVersion != 1 {
		t.Errorf("schema version = %d, want 1", got.SchemaVersion)
	}
}

func TestSnapshotReorderedHighlightsChangeTheHash(t *testing.T) {
	p := vector51Profile()
	data := p.Sections[1].Entries[1].Data
	hl := data["highlights"].([]any)
	data["highlights"] = []any{hl[1], hl[0]}

	got, err := NewProfileSnapshot(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentHash != vector53Hash {
		t.Errorf("hash = %s, want %s", got.ContentHash, vector53Hash)
	}
}

// Contract 5.2: the same entry decoded from inputs with different key order and whitespace.
func TestSnapshotIgnoresInputKeyOrder(t *testing.T) {
	const inputA = `{
  "id": "01960a3e-9000-7b00-8000-000000000201", "sort_order": 0, "is_featured": false, "display_style": "full",
  "data": { "position": "Data Engineer", "name": "Example Robotics", "startDate": "2022-03", "employment_type": "full_time",
    "highlights": [
      { "text": "Cut nightly batch time from 4 hours to 50 minutes.", "id": "01960a3e-a000-7c00-8000-000000000301" },
      { "text": "Mentored two junior engineers.", "id": "01960a3e-a000-7c00-8000-000000000302" }
    ] } }`
	const inputB = `{"data":{"highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"employment_type":"full_time","startDate":"2022-03","name":"Example Robotics","position":"Data Engineer"},
 "display_style":"full", "is_featured":false, "sort_order":0,
 "id":"01960a3e-9000-7b00-8000-000000000201"}`
	const wantEntry = `{"data":{"employment_type":"full_time","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"name":"Example Robotics","position":"Data Engineer","startDate":"2022-03"},"display_style":"full","id":"01960a3e-9000-7b00-8000-000000000201","is_featured":false,"sort_order":0}`

	snap := func(raw string) string {
		t.Helper()
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var in struct {
			ID           string         `json:"id"`
			SortOrder    int            `json:"sort_order"`
			IsFeatured   bool           `json:"is_featured"`
			DisplayStyle string         `json:"display_style"`
			Data         map[string]any `json:"data"`
		}
		if err := dec.Decode(&in); err != nil {
			t.Fatal(err)
		}
		got, err := NewProfileSnapshot(Profile{Sections: []ProfileSection{{
			ID: "01960a3e-8000-7a00-8000-000000000101", Slug: "work", Title: "Work", EntryType: EntryTypeWork,
			Entries: []ProfileEntry{{ID: in.ID, SortOrder: in.SortOrder, IsFeatured: in.IsFeatured, DisplayStyle: in.DisplayStyle, Data: in.Data}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(got.JSON)
	}
	a, b := snap(inputA), snap(inputB)
	if a != b {
		t.Fatalf("key order changed the bytes\nA: %s\nB: %s", a, b)
	}
	if !strings.Contains(a, `"entries":[`+wantEntry+`]`) {
		t.Errorf("entry bytes differ from contract 5.2\n got: %s\nwant entry: %s", a, wantEntry)
	}
	sum := sha256.Sum256([]byte(wantEntry))
	if hex.EncodeToString(sum[:]) != "f348a761ba0ffa30520a1ba13ccbee437029c110de67f95b216e7e834a973995" {
		t.Error("contract 5.2 entry bytes were copied wrong into this test")
	}
}

func basicsOnlySnapshot(t *testing.T, b ProfileBasics) string {
	t.Helper()
	got, err := NewProfileSnapshot(Profile{Basics: b})
	if err != nil {
		t.Fatal(err)
	}
	return string(got.JSON)
}

func TestSnapshotExcludesMetadataAndTreatsClearedAsNeverSet(t *testing.T) {
	a := vector51Profile()
	b := vector51Profile()
	b.Basics.UserID = "someone-else"
	b.Basics.Version = 99
	b.Basics.Custom = nil
	b.Basics.Location.Region = ""
	b.Sections[1].Entries[1].Version = 50
	b.Sections[0].Version = 93
	b.Sections[1].Version = 17
	b.Sections[1].Entries[1].UpdatedAt = time.Now()
	b.Sections[1].Entries[1].Data["summary"] = nil
	b.Sections[1].Entries[1].Data["keywords"] = []any{}
	b.Sections[1].Entries[1].Data["location"] = map[string]any{"city": ""}
	// Read order of sections and entries never matters.
	b.Sections[0], b.Sections[1] = b.Sections[1], b.Sections[0]

	sa, _ := NewProfileSnapshot(a)
	sb, err := NewProfileSnapshot(b)
	if err != nil {
		t.Fatal(err)
	}
	if sa.ContentHash != sb.ContentHash {
		t.Errorf("metadata, cleared values or read order changed the snapshot\nA: %s\nB: %s", sa.JSON, sb.JSON)
	}
}

func TestSnapshotEmptyProfile(t *testing.T) {
	got := basicsOnlySnapshot(t, EmptyProfileBasics("u1"))
	if want := `{"basics":{},"sections":[],"snapshot_schema_version":1}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestSnapshotCanonicalStringsKeysAndNumbers(t *testing.T) {
	const (
		lineSep = "\u2028"
		paraSep = "\u2029"
		private = "\ue000"
		emoji   = "\U0001F600"
	)
	got := basicsOnlySnapshot(t, ProfileBasics{
		Name: "A \"q\" \\ <b>&" + lineSep + paraSep + "\t\n\x01\x1f \u00e9 " + emoji,
		Custom: map[string]any{
			// In UTF-8 bytes U+E000 (EE ..) sorts before U+1F600 (F0 ..);
			// in UTF-16 code units the surrogate D83D sorts before E000.
			private: 2, emoji: 1,
			"n": []any{json.Number("1.0"), json.Number("1e0"), json.Number("-0"), json.Number("1e21"), json.Number("1e-7"),
				json.Number("0.000001"), json.Number("123456789012345678901"), json.Number("1.5"), json.Number("1e-400"), math.Copysign(0, -1)},
			"keep": map[string]any{"empty": "", "nil": nil, "list": []any{}},
		},
	})
	want := `{"basics":{"custom":{"keep":{"empty":"","list":[],"nil":null},` +
		`"n":[1,1,0,1e+21,1e-7,0.000001,123456789012345680000,1.5,0,0],` +
		`"` + emoji + `":1,"` + private + `":2},` +
		`"name":"A \"q\" \\ <b>&` + lineSep + paraSep + `\t\n\u0001\u001f ` + "\u00e9 " + emoji + `"},` +
		`"sections":[],"snapshot_schema_version":1}`
	if got != want {
		t.Errorf("\n got: %q\nwant: %q", got, want)
	}
}

func TestDecodeProfileSnapshotReadsVector(t *testing.T) {
	got, err := DecodeProfileSnapshot([]byte(vector51Bytes), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || got.Basics.Name != "Jordan Example" || got.Basics.Location.City != "Springfield" {
		t.Errorf("basics = %+v", got.Basics)
	}
	if len(got.Basics.Links) != 1 || len(got.Basics.SummaryVariants) != 1 {
		t.Errorf("links/variants = %+v", got.Basics)
	}
	if got.Basics.Custom == nil || len(got.Basics.Custom) != 0 {
		t.Errorf("custom = %#v, want empty non-nil", got.Basics.Custom)
	}
	if len(got.Sections) != 2 || len(got.Sections[0].Entries) != 1 || got.Sections[1].Entries == nil || len(got.Sections[1].Entries) != 0 {
		t.Fatalf("sections = %+v", got.Sections)
	}
	if hs, _ := got.Sections[0].Entries[0].Data["highlights"].([]any); len(hs) != 2 {
		t.Errorf("highlights = %#v", got.Sections[0].Entries[0].Data["highlights"])
	}
}

func TestDecodeProfileSnapshotFillsAbsentKeys(t *testing.T) {
	got, err := DecodeProfileSnapshot([]byte(`{"basics":{},"sections":[{"id":"s","entries":[{"id":"e"}]}],"snapshot_schema_version":1}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	b := got.Basics
	if b.Links == nil || b.SummaryVariants == nil || b.Custom == nil {
		t.Errorf("basics not normalized: %#v", b)
	}
	if got.Sections[0].Entries[0].Data == nil {
		t.Error("entry data is nil")
	}
	empty, err := DecodeProfileSnapshot([]byte(`{"basics":{},"sections":[],"snapshot_schema_version":1}`), 1)
	if err != nil || empty.Sections == nil {
		t.Errorf("sections = %#v, err = %v, want empty non-nil", empty.Sections, err)
	}
}

func TestDecodeProfileSnapshotKeepsNumberTokens(t *testing.T) {
	got, err := DecodeProfileSnapshot([]byte(`{"basics":{"custom":{"big":9007199254740993,"f":1.50}},"sections":[],"snapshot_schema_version":1}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := got.Basics.Custom["big"].(json.Number); !ok || n.String() != "9007199254740993" {
		t.Errorf("big = %#v", got.Basics.Custom["big"])
	}
	if n, ok := got.Basics.Custom["f"].(json.Number); !ok || n.String() != "1.50" {
		t.Errorf("f = %#v", got.Basics.Custom["f"])
	}
}

func TestDecodeProfileSnapshotRejectsBadRows(t *testing.T) {
	cases := map[string]struct {
		raw      string
		expected int
		cause    string
	}{
		"column disagrees with json": {`{"basics":{},"sections":[],"snapshot_schema_version":1}`, 2, "differs from the stored column"},
		"json field disagrees":       {`{"basics":{},"sections":[],"snapshot_schema_version":2}`, 1, "differs from the stored column"},
		"unknown version both":       {`{"basics":{},"sections":[],"snapshot_schema_version":2}`, 2, "unknown schema version"},
		"missing version":            {`{"basics":{},"sections":[]}`, 1, "schema version missing"},
		"not json":                   {`not json`, 1, "malformed json"},
		"trailing data":              {`{"basics":{},"sections":[],"snapshot_schema_version":1} {}`, 1, "trailing data"},
		"wrong shape":                {`{"basics":[],"sections":[],"snapshot_schema_version":1}`, 1, "malformed json"},
		"basics missing":             {`{"sections":[],"snapshot_schema_version":1}`, 1, "basics missing"},
		"basics null":                {`{"basics":null,"sections":[],"snapshot_schema_version":1}`, 1, "basics missing"},
		"sections missing":           {`{"basics":{},"snapshot_schema_version":1}`, 1, "sections missing"},
		"sections null":              {`{"basics":{},"sections":null,"snapshot_schema_version":1}`, 1, "sections missing"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeProfileSnapshot([]byte(tc.raw), tc.expected)
			var de *Error
			if !errors.As(err, &de) || de.Code != "internal_error" {
				t.Fatalf("err = %v, want internal_error", err)
			}
			if de.Message != "An unexpected error occurred" {
				t.Errorf("public message = %q, want the generic one", de.Message)
			}
			if !strings.Contains(err.Error(), tc.cause) {
				t.Errorf("err = %q, want cause %q for the logs", err, tc.cause)
			}
			if strings.Contains(err.Error(), tc.raw) {
				t.Errorf("err = %q carries the snapshot bytes", err)
			}
		})
	}
}

// RFC 8785 orders names by UTF-16 code units. The oracle encodes both names; compareUTF16 must agree
// without allocating, because a write hashes objects whose size the caller picks.
func TestCompareUTF16(t *testing.T) {
	names := []string{
		"", "a", "ab", "b", "A", "0", "\u007f", "\u00e9", "e\u0301", "\ud7ff", "\ue000", "\ufffd", "\uffff",
		"\U00010000", "\U0001f600", "\U0001f601", "\U000103ff", "\U00010400", "\U0010ffff", "a\U0001f600", "a\ue000", "\U0001f600a",
	}
	for _, a := range names {
		for _, b := range names {
			want := slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
			if got := compareUTF16(a, b); got != want {
				t.Errorf("compareUTF16(%+q, %+q) = %d, want %d", a, b, got, want)
			}
		}
	}
	a, b := "same prefix \U0001f600 a", "same prefix \U0001f600 b"
	if n := testing.AllocsPerRun(100, func() { compareUTF16(a, b) }); n != 0 {
		t.Errorf("compareUTF16 allocates %v times per call", n)
	}
}

func TestCanonicalEntryContentJSONWritesTheSnapshotForm(t *testing.T) {
	got, err := CanonicalEntryContentJSON(map[string]any{
		"text":   "a\bb\fc",
		"list":   []any{"", "x"},
		"flag":   true,
		"blank":  "",
		"empty":  []any{},
		"nested": map[string]any{"gone": nil},
		"custom": map[string]any{
			"negative": -1.5,
			"large":    json.Number("1.5e21"),
			"small":    json.Number("2.5e-7"),
			"zero":     json.Number("-0"),
			"kept":     "",
		},
	}, "full", true)
	if err != nil {
		t.Fatal(err)
	}
	// Absent values are dropped, array elements and custom values are kept as sent (profile-snapshot.v1
	// section 2.3), and numbers are written as ECMAScript writes them (RFC 8785).
	const want = `{"data":{"custom":{"kept":"","large":1.5e+21,"negative":-1.5,"small":2.5e-7,"zero":0},"flag":true,"list":["","x"],"text":"a\bb\fc"},"display_style":"full","is_featured":true}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestCanonicalContentOfNothingIsAnEmptyObject(t *testing.T) {
	entry, err := CanonicalEntryContentJSON(nil, "compact", false)
	if err != nil || entry != `{"data":{},"display_style":"compact","is_featured":false}` {
		t.Errorf("entry = %q, %v", entry, err)
	}
	basics, err := CanonicalBasicsJSON(ProfileBasics{UserID: "user-1", Version: 3})
	if err != nil || basics != `{}` {
		t.Errorf("basics = %q, %v", basics, err)
	}
}

func TestSnapshotRefusesValuesThatJSONCannotHold(t *testing.T) {
	for label, value := range map[string]any{
		"not a number":          math.NaN(),
		"infinity":              math.Inf(1),
		"infinity in a list":    []any{math.Inf(-1)},
		"not a number token":    json.Number("NaN"),
		"unreadable number":     json.Number("abc"),
		"unsupported Go value":  int64(1),
		"unsupported in object": map[string]any{"deep": int64(1)},
	} {
		custom := map[string]any{"value": value}
		if got, err := NewProfileSnapshot(Profile{Basics: ProfileBasics{Custom: custom}}); err == nil || got.JSON != nil || got.ContentHash != "" {
			t.Errorf("%s: snapshot = %q, %v; want a refusal", label, got.JSON, err)
		}
		if got, err := CanonicalBasicsJSON(ProfileBasics{Custom: custom}); err == nil || got != "" {
			t.Errorf("%s: basics = %q, %v; want a refusal", label, got, err)
		}
		if got, err := CanonicalEntryContentJSON(map[string]any{"custom": custom}, "full", false); err == nil || got != "" {
			t.Errorf("%s: entry = %q, %v; want a refusal", label, got, err)
		}
	}
}

func TestSnapshotOrdersTiesByIDAndKeepsAnEntryWithoutData(t *testing.T) {
	section := func(id string, entries ...ProfileEntry) ProfileSection {
		return ProfileSection{ID: id, Slug: id, Title: id, EntryType: EntryTypeWork, Entries: entries}
	}
	got, err := NewProfileSnapshot(Profile{Sections: []ProfileSection{
		section("b"),
		section("a", ProfileEntry{ID: "e", Data: map[string]any{"name": ""}, DisplayStyle: "full"}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeProfileSnapshot(got.JSON, SnapshotSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Sections) != 2 || decoded.Sections[0].ID != "a" || decoded.Sections[1].ID != "b" {
		t.Fatalf("sections = %+v", decoded.Sections)
	}
	if entries := decoded.Sections[0].Entries; len(entries) != 1 || entries[0].Data == nil || len(entries[0].Data) != 0 {
		t.Errorf("entries = %+v", entries)
	}
}

func TestDecodeProfileSnapshotGivesASectionWithoutEntriesAnEmptyList(t *testing.T) {
	got, err := DecodeProfileSnapshot([]byte(`{"snapshot_schema_version":1,"basics":{},"sections":[{"id":"a"}]}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sections[0].Entries == nil || len(got.Sections[0].Entries) != 0 {
		t.Errorf("entries = %#v, want empty and not nil", got.Sections[0].Entries)
	}
}

func TestSameContentIgnoresOwnerAndVersionOnly(t *testing.T) {
	base := ProfileBasics{UserID: "u1", Version: 1, Name: "Jordan", Custom: map[string]any{"n": json.Number("1")}}
	same := base
	same.UserID, same.Version = "u2", 9
	if !base.SameContent(same) {
		t.Error("basics differing in owner and version only are not the same content")
	}
	renamed := base
	renamed.Name = "Alex"
	rewritten := base
	rewritten.Custom = map[string]any{"n": json.Number("1.0")}
	if base.SameContent(renamed) || base.SameContent(rewritten) {
		t.Error("changed basics compare as the same content")
	}
}

func TestSnapshotOrdersEntriesWithOneSortOrderByID(t *testing.T) {
	got, err := NewProfileSnapshot(Profile{Sections: []ProfileSection{{
		ID: "s", Slug: "work", Title: "Work", EntryType: EntryTypeWork,
		Entries: []ProfileEntry{{ID: "b", DisplayStyle: "full"}, {ID: "a", DisplayStyle: "full"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeProfileSnapshot(got.JSON, SnapshotSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if entries := decoded.Sections[0].Entries; len(entries) != 2 || entries[0].ID != "a" || entries[1].ID != "b" {
		t.Errorf("entries = %+v", entries)
	}
}
