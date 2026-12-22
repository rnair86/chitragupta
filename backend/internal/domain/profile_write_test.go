package domain

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

const entrySectionID = "01960a3e-8000-7a00-8000-000000000101"

func TestParseEntryCreate(t *testing.T) {
	got, err := ParseEntryCreate([]byte(`{"schema_version":1,"section_id":"01960A3E-8000-7A00-8000-000000000101",` +
		`"data":{"name":"A","custom":{"n":1.50}},"display_style":"compact","is_featured":false}`))
	if err != nil {
		t.Fatal(err)
	}
	featured := false
	want := EntryCreateRequest{
		SectionID:    entrySectionID,
		Data:         map[string]any{"name": "A", "custom": map[string]any{"n": json.Number("1.50")}},
		DisplayStyle: "compact",
		IsFeatured:   &featured,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("request = %+v, want %+v", got, want)
	}

	got, err = ParseEntryCreate([]byte(`{"schema_version":1,"section_id":"` + entrySectionID + `","data":{}}`))
	if err != nil || got.DisplayStyle != "" || got.IsFeatured != nil {
		t.Errorf("omitted flags = %+v, %v", got, err)
	}
}

func TestParseEntryCreateFailures(t *testing.T) {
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
		{"update", with(`"entry_id":"x","idempotency_key":"k"`), "unsupported_field", "entry_id", "This field is not supported yet"},
		{"idempotency key", with(`"idempotency_key":"k"`), "unsupported_field", "idempotency_key", "This field is not supported yet"},
		{"expected version", with(`"expected_version":1`), "invalid_input", "expected_version", "is not allowed when creating an entry"},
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
			_, err := ParseEntryCreate([]byte(tt.input))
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
