package domain

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// decodeData decodes a JSON object the way the app does, keeping number tokens.
func decodeData(t *testing.T, s string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decoding %s: %v", s, err)
	}
	return m
}

func wantFieldError(t *testing.T, err error, code, field string, index *int) {
	t.Helper()
	var de *Error
	if !errors.As(err, &de) {
		t.Fatalf("error = %v, want *domain.Error %s on %s", err, code, field)
	}
	if de.Code != code {
		t.Errorf("code = %q, want %q", de.Code, code)
	}
	if len(de.Details) != 1 {
		t.Fatalf("details = %+v, want one", de.Details)
	}
	d := de.Details[0]
	if d.Field != field {
		t.Errorf("field = %q, want %q (message %q)", d.Field, field, d.Message)
	}
	switch {
	case index == nil && d.Index != nil:
		t.Errorf("index = %d, want none", *d.Index)
	case index != nil && (d.Index == nil || *d.Index != *index):
		t.Errorf("index = %v, want %d", d.Index, *index)
	}
	if code == "invalid_input" && !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid_input error does not wrap ErrInvalidInput")
	}
}

func idx(i int) *int { return &i }

func TestValidateEntryDataNormalizesWork(t *testing.T) {
	raw := decodeData(t, `{
		"name": "  Example Robotics ",
		"position": "Data Engineer",
		"employment_type": "full_time",
		"location": "",
		"startDate": "2022-03",
		"endDate": null,
		"summary": "Line one\r\nLine two  ",
		"highlights": [
			{"text": " Cut batch time. "},
			{"id": "01960A3E-A000-7C00-8000-000000000301", "text": "Mentored two engineers."}
		],
		"custom": {"team_size": 4}
	}`)
	got, err := ValidateEntryData(EntryTypeWork, raw)
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	want := map[string]any{
		"name":            "Example Robotics",
		"position":        "Data Engineer",
		"employment_type": "full_time",
		"startDate":       "2022-03",
		"summary":         "Line one\nLine two",
		"highlights": []any{
			map[string]any{"id": "", "text": "Cut batch time."},
			map[string]any{"id": "01960a3e-a000-7c00-8000-000000000301", "text": "Mentored two engineers."},
		},
		"custom": map[string]any{"team_size": json.Number("4")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ValidateEntryData =\n%#v\nwant\n%#v", got, want)
	}
}

func TestValidateEntryDataKeepsListOrder(t *testing.T) {
	got, err := ValidateEntryData(EntryTypeProject, decodeData(t, `{"name":"Atlas","keywords":[" Go ","SQLite"],"keywords_extra":null}`))
	if err == nil {
		t.Fatalf("unknown key accepted: %#v", got)
	}
	got, err = ValidateEntryData(EntryTypeProject, decodeData(t, `{"name":"Atlas","keywords":[" Go ","SQLite"]}`))
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	if want := []any{"Go", "SQLite"}; !reflect.DeepEqual(got["keywords"], want) {
		t.Errorf("keywords = %#v, want %#v", got["keywords"], want)
	}
}

func TestValidateEntryDataDropsEmptyList(t *testing.T) {
	got, err := ValidateEntryData(EntryTypeSkill, decodeData(t, `{"name":"Data","keywords":[],"custom":{}}`))
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	if want := map[string]any{"name": "Data"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

// Contract 4.3: null, "" and [] all count as absent, whatever the field's kind.
func TestValidateEntryDataTreatsAnyEmptyValueAsAbsent(t *testing.T) {
	got, err := ValidateEntryData(EntryTypeWork, decodeData(t, `{
		"name":"Acme","position":"Engineer","startDate":"2020",
		"summary":[],"url":"  ","endDate":[],"employment_type":"",
		"highlights":" ","location":null}`))
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	want := map[string]any{"name": "Acme", "position": "Engineer", "startDate": "2020"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestValidateEntryDataTreatsBlankListAsAbsent(t *testing.T) {
	got, err := ValidateEntryData(EntryTypeSkill, decodeData(t, `{"name":"Data","keywords":"  "}`))
	if err != nil {
		t.Fatalf("ValidateEntryData: %v", err)
	}
	if want := map[string]any{"name": "Data"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestValidateEntryDataTreatsEmptyCustomAsAbsent(t *testing.T) {
	for _, custom := range []string{`""`, `[]`, `null`, `{}`} {
		got, err := ValidateEntryData(EntryTypeSkill, decodeData(t, `{"name":"Data","custom":`+custom+`}`))
		if err != nil {
			t.Fatalf("custom %s: %v", custom, err)
		}
		if want := map[string]any{"name": "Data"}; !reflect.DeepEqual(got, want) {
			t.Errorf("custom %s: got %#v, want %#v", custom, got, want)
		}
	}
}

func TestValidateEntryDataRequiresFieldSentEmptyInAnyShape(t *testing.T) {
	_, err := ValidateEntryData(EntryTypeWork, decodeData(t, `{"name":[],"position":"Engineer","startDate":"2020"}`))
	wantFieldError(t, err, "invalid_input", "data.name", nil)
}

func TestValidateEntryDataAcceptsPartialDates(t *testing.T) {
	for _, d := range []string{"2024", "2024-02", "2024-02-29", "1999-12-31"} {
		if _, err := ValidateEntryData(EntryTypeCertificate, map[string]any{"name": "Cert", "date": d}); err != nil {
			t.Errorf("date %q rejected: %v", d, err)
		}
	}
}

func TestValidateEntryDataRejects(t *testing.T) {
	long := strings.Repeat("a", 201)
	cases := []struct {
		name  string
		typ   EntryType
		data  string
		code  string
		field string
		index *int
	}{
		{"unknown key", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","salary":"1"}`, "unsupported_field", "data.salary", nil},
		{"unknown key before bad value", EntryTypeWork, `{"name":"A","position":"B","startDate":"bad","zz":"1"}`, "unsupported_field", "data.zz", nil},
		{"missing required", EntryTypeWork, `{"name":"A","startDate":"2020"}`, "invalid_input", "data.position", nil},
		{"blank required", EntryTypeWork, `{"name":"A","position":"   ","startDate":"2020"}`, "invalid_input", "data.position", nil},
		{"text wrong type", EntryTypeWork, `{"name":5,"position":"B","startDate":"2020"}`, "invalid_input", "data.name", nil},
		{"text multi-line", EntryTypeWork, `{"name":"A\nB","position":"B","startDate":"2020"}`, "invalid_input", "data.name", nil},
		{"text too long", EntryTypeWork, `{"name":"` + long + `","position":"B","startDate":"2020"}`, "invalid_input", "data.name", nil},
		{"longtext too long", EntryTypeAward, `{"title":"A","summary":"` + strings.Repeat("b", 10_001) + `"}`, "invalid_input", "data.summary", nil},
		{"impossible day", EntryTypeWork, `{"name":"A","position":"B","startDate":"2023-02-29"}`, "invalid_input", "data.startDate", nil},
		{"month 13", EntryTypeWork, `{"name":"A","position":"B","startDate":"2023-13"}`, "invalid_input", "data.startDate", nil},
		{"two-digit year", EntryTypeWork, `{"name":"A","position":"B","startDate":"23"}`, "invalid_input", "data.startDate", nil},
		{"full timestamp", EntryTypeWork, `{"name":"A","position":"B","startDate":"2023-01-01T00:00:00Z"}`, "invalid_input", "data.startDate", nil},
		{"single-digit month", EntryTypeWork, `{"name":"A","position":"B","startDate":"2023-1"}`, "invalid_input", "data.startDate", nil},
		{"bad enum", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","employment_type":"Full-time"}`, "invalid_input", "data.employment_type", nil},
		{"relative url", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","url":"example.com"}`, "invalid_input", "data.url", nil},
		{"ftp url", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","url":"ftp://example.com"}`, "invalid_input", "data.url", nil},
		{"list not array", EntryTypeProject, `{"name":"A","keywords":"Go"}`, "invalid_input", "data.keywords", nil},
		{"list blank item", EntryTypeProject, `{"name":"A","keywords":["Go"," "]}`, "invalid_input", "data.keywords", idx(1)},
		{"list number item", EntryTypeProject, `{"name":"A","keywords":["Go",3]}`, "invalid_input", "data.keywords", idx(1)},
		{"highlights not array", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","highlights":{}}`, "invalid_input", "data.highlights", nil},
		{"highlight blank text", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","highlights":[{"text":"ok"},{"text":""}]}`, "invalid_input", "data.highlights.text", idx(1)},
		{"highlight unknown key", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","highlights":[{"text":"ok","pin":true}]}`, "unsupported_field", "data.highlights.pin", idx(0)},
		{"highlight bad id", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","highlights":[{"id":"nope","text":"ok"}]}`, "invalid_input", "data.highlights.id", idx(0)},
		{"highlight repeated id", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"a"},{"id":"01960a3e-a000-7c00-8000-000000000301","text":"b"}]}`, "invalid_input", "data.highlights.id", idx(1)},
		{"custom not object", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","custom":[1]}`, "invalid_input", "data.custom", nil},
		{"custom huge integer", EntryTypeWork, `{"name":"A","position":"B","startDate":"2020","custom":{"n":{"m":9007199254740993}}}`, "invalid_input", "data.custom.n.m", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateEntryData(tc.typ, decodeData(t, tc.data))
			wantFieldError(t, err, tc.code, tc.field, tc.index)
		})
	}
}

func TestValidateEntryDataLimitsListLength(t *testing.T) {
	items := make([]any, 101)
	for i := range items {
		items[i] = "k"
	}
	_, err := ValidateEntryData(EntryTypeProject, map[string]any{"name": "A", "keywords": items})
	wantFieldError(t, err, "invalid_input", "data.keywords", nil)

	hl := make([]any, 101)
	for i := range hl {
		hl[i] = map[string]any{"text": "h"}
	}
	_, err = ValidateEntryData(EntryTypeProject, map[string]any{"name": "A", "highlights": hl})
	wantFieldError(t, err, "invalid_input", "data.highlights", nil)
}

func TestValidateEntryDataRejectsUnknownType(t *testing.T) {
	_, err := ValidateEntryData(EntryType("hobby"), map[string]any{"name": "A"})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
}

func TestValidateEntryDataRejectsValuesOfTheWrongShape(t *testing.T) {
	const work = `"name":"A","position":"B","startDate":"2020"`
	tests := []struct {
		name  string
		data  string
		field string
		index *int
	}{
		{"long text as a number", `{` + work + `,"summary":1}`, "data.summary", nil},
		{"date as a number", `{"name":"A","position":"B","startDate":2020}`, "data.startDate", nil},
		{"date of an impossible length", `{"name":"A","position":"B","startDate":"20200"}`, "data.startDate", nil},
		{"URL as a number", `{` + work + `,"url":1}`, "data.url", nil},
		{"enum as a number", `{` + work + `,"employment_type":1}`, "data.employment_type", nil},
		{"highlight as text", `{` + work + `,"highlights":["First."]}`, "data.highlights", idx(0)},
		{"highlight ID as a number", `{` + work + `,"highlights":[{"id":1,"text":"First."}]}`, "data.highlights.id", idx(0)},
		{"highlight text as a number", `{` + work + `,"highlights":[{"text":1}]}`, "data.highlights.text", idx(0)},
		{"custom number out of range", `{` + work + `,"custom":{"n":1e999}}`, "data.custom.n", nil},
		{"custom number out of range in a list", `{` + work + `,"custom":{"n":[1,[1e999]]}}`, "data.custom.n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidateEntryData(EntryTypeWork, decodeData(t, tt.data))
			if got != nil {
				t.Errorf("returned data %v with a refusal", got)
			}
			wantFieldError(t, err, "invalid_input", tt.field, tt.index)
		})
	}
}

func TestValidateEntryDataKeepsAnAbsoluteURL(t *testing.T) {
	got, err := ValidateEntryData(EntryTypeWork, decodeData(t, `{"name":"A","position":"B","startDate":"2020","url":" https://example.com/a "}`))
	if err != nil || got["url"] != "https://example.com/a" {
		t.Errorf("data = %v, %v", got, err)
	}
}

func TestCheckCustomNumbersRejectsATokenThatIsNotANumber(t *testing.T) {
	err := CheckCustomNumbers("data.custom.n", json.Number("abc"))
	wantFieldError(t, err, "invalid_input", "data.custom.n", nil)
}

func TestValidateEntryDataRejectsALetterInADate(t *testing.T) {
	_, err := ValidateEntryData(EntryTypeWork, decodeData(t, `{"name":"A","position":"B","startDate":"20a0"}`))
	wantFieldError(t, err, "invalid_input", "data.startDate", nil)
}
