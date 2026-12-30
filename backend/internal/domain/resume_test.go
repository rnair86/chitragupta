package domain_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	docID    = "01960a40-2000-7000-8000-000000000801"
	sectionA = "01960a3e-8000-7a00-8000-000000000101"
	entryA   = "01960a3e-9000-7b00-8000-000000000201"
	entryB   = "01960a3e-9000-7b00-8000-000000000203"
	hl1      = "01960a3e-a000-7c00-8000-000000000301"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func domainError(t *testing.T, err error) *domain.Error {
	t.Helper()
	var de *domain.Error
	if !errors.As(err, &de) {
		t.Fatalf("error = %v, want a domain.Error", err)
	}
	return de
}

func TestParseSaveResumeAcceptsTheContractFixtures(t *testing.T) {
	create, err := domain.ParseSaveResume(fixture(t, "save_resume/create.json"))
	if err != nil {
		t.Fatal(err)
	}
	if create.IdempotencyKey != "acme-1" || create.DocumentID != "" || create.Title == nil || *create.Title != "Acme Corp - Senior Data Engineer" {
		t.Errorf("create = %+v", create)
	}
	if got := create.Content.Sections[0].Entries[1].HighlightIDs; got == nil || len(got) != 0 {
		t.Errorf("highlight_ids [] = %#v, want empty and not nil", got)
	}
	if got := create.Content.Sections[1].Entries[0].HighlightIDs; got != nil {
		t.Errorf("omitted highlight_ids = %#v, want nil", got)
	}
	appendReq, err := domain.ParseSaveResume(fixture(t, "save_resume/append.json"))
	if err != nil {
		t.Fatal(err)
	}
	if appendReq.DocumentID != docID || appendReq.ExpectedVersion != 1 || appendReq.Title != nil || appendReq.Company != nil {
		t.Errorf("append = %+v", appendReq)
	}
	copyReq, err := domain.ParseSaveResume(fixture(t, "save_resume/copy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if copyReq.BaseDocumentID != docID {
		t.Errorf("copy = %+v", copyReq)
	}
}

func TestParseSaveResumeNormalizesText(t *testing.T) {
	got, err := domain.ParseSaveResume([]byte(`{"schema_version":1,"title":"  T  ","company":" ","jd_text":"  a\r\nb \n","content":{"sections":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if *got.Title != "T" || *got.Company != "" || *got.JDText != "a\nb" || got.Role != nil {
		t.Errorf("title=%q company=%q jd=%q role=%v", *got.Title, *got.Company, *got.JDText, got.Role)
	}
}

func TestRequestHash(t *testing.T) {
	hash := func(raw string) string {
		t.Helper()
		req, err := domain.ParseSaveResume([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return req.RequestHash
	}
	base := hash(`{"schema_version":1,"title":"T","content":{"sections":[]},"idempotency_key":"a"}`)
	sum := sha256.Sum256([]byte("save_resume\n" + `{"content":{"sections":[]},"schema_version":1,"title":"T"}`))
	if want := hex.EncodeToString(sum[:]); base != want {
		t.Fatalf("hash = %s, want %s", base, want)
	}
	if got := hash(`{"content":{"sections":[]},"title":"T","schema_version":1,"idempotency_key":"b"}`); got != base {
		t.Errorf("reordered keys and another key gave %s, want %s", got, base)
	}
	if got := hash(`{"schema_version":1,"title":"T ","content":{"sections":[]}}`); got == base {
		t.Error("changed whitespace inside a string kept the hash")
	}
}

func TestParseSaveResumeFailures(t *testing.T) {
	const tail = `"content":{"sections":[]}`
	long := func(n int) string { return strings.Repeat("x", n) }
	withSections := func(sections string) string {
		return `{"schema_version":1,"title":"T","content":{"sections":` + sections + `}}`
	}
	section := func(entries string) string {
		return `[{"section_id":"` + sectionA + `","entries":` + entries + `}]`
	}
	tests := []struct {
		name, input, code, field, message string
	}{
		{"not an object", `[]`, "invalid_input", "", ""},
		{"trailing data", `{"schema_version":1} {}`, "invalid_input", "", ""},
		{"duplicate key", `{"schema_version":1,"title":"a","title":"b",` + tail + `}`, "invalid_input", "", ""},
		{"duplicate nested key", `{"schema_version":1,"title":"T","content":{"sections":[],"sections":[]}}`, "invalid_input", "", ""},
		{"lone surrogate", `{"schema_version":1,"title":"\ud800",` + tail + `}`, "invalid_input", "", ""},
		{"no schema version", `{"title":"T"}`, "invalid_input", "schema_version", "is required"},
		{"future schema version wins over everything", `{"schema_version":2,"nope":1}`, "unsupported_schema_version", "schema_version", "Supported versions: 1"},
		{"fractional schema version", `{"schema_version":1.5}`, "invalid_input", "schema_version", ""},
		{"fraction that float64 rounds away", `{"schema_version":1.0000000000000001}`, "invalid_input", "schema_version", "must be an integer"},
		{"fractional expected version", `{"schema_version":1,"document_id":"` + sectionA + `","expected_version":1.0000000000000001,` + tail + `}`, "invalid_input", "expected_version", ""},
		{"both targets with a bad version", `{"schema_version":1,"document_id":"` + sectionA + `","base_document_id":"` + sectionA + `","expected_version":0,` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"schema version beyond float64", `{"schema_version":1e309}`, "unsupported_schema_version", "schema_version", "Supported versions: 1"},
		{"schema version below float64", `{"schema_version":1e-99999999999999999999}`, "invalid_input", "schema_version", "must be an integer"},
		{"both targets, one null", `{"schema_version":1,"document_id":"` + sectionA + `","base_document_id":null,"expected_version":0,` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"string schema version", `{"schema_version":"1"}`, "invalid_input", "schema_version", ""},
		{"unknown keys in byte order", `{"schema_version":1,"zeta":1,"alpha":1}`, "invalid_input", "alpha", "Unknown field"},
		{"unknown key in content", `{"schema_version":1,"theme_overrides":{},"content":{"sections":[],"zzz":1}}`, "invalid_input", "content.zzz", "Unknown field"},
		{"unknown nested", withSections(section(`[{"entry_id":"x","nope":1}]`)), "invalid_input", "content.sections[0].entries[0].nope", "Unknown field"},
		{"unknown theme override", `{"schema_version":1,"title":"T","theme_overrides":{"bogus":1},` + tail + `}`, "invalid_input", "theme_overrides.bogus", "Unknown field"},
		{"theme margin too small", `{"schema_version":1,"title":"T","theme_overrides":{"page":{"margins_mm":{"top":4}}},` + tail + `}`, "invalid_input", "theme_overrides.page.margins_mm.top", ""},
		{"null theme overrides", `{"schema_version":1,"title":"T","theme_overrides":null,` + tail + `}`, "invalid_input", "theme_overrides", "must be an object"},
		{"bad idempotency key", `{"schema_version":1,"idempotency_key":"a b",` + tail + `}`, "invalid_input", "idempotency_key", ""},
		{"long idempotency key", `{"schema_version":1,"idempotency_key":"` + long(129) + `",` + tail + `}`, "invalid_input", "idempotency_key", ""},
		{"document id not a uuid", `{"schema_version":1,"document_id":"x","expected_version":1,` + tail + `}`, "invalid_input", "document_id", ""},
		{"both targets", `{"schema_version":1,"document_id":"` + docID + `","expected_version":1,"base_document_id":"` + docID + `",` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"document id alone", `{"schema_version":1,"document_id":"` + docID + `",` + tail + `}`, "invalid_input", "expected_version", "is required with document_id"},
		{"version alone", `{"schema_version":1,"expected_version":1,"title":"T",` + tail + `}`, "invalid_input", "expected_version", "is only allowed with document_id"},
		{"version zero", `{"schema_version":1,"document_id":"` + docID + `","expected_version":0,` + tail + `}`, "invalid_input", "expected_version", ""},
		{"create without title", `{"schema_version":1,` + tail + `}`, "invalid_input", "title", "is required"},
		{"blank title", `{"schema_version":1,"title":"  ",` + tail + `}`, "invalid_input", "title", ""},
		{"long title", `{"schema_version":1,"title":"` + long(201) + `",` + tail + `}`, "invalid_input", "title", ""},
		{"two line company", `{"schema_version":1,"title":"T","company":"a\nb",` + tail + `}`, "invalid_input", "company", ""},
		{"null role", `{"schema_version":1,"title":"T","role":null,` + tail + `}`, "invalid_input", "role", ""},
		{"long jd", `{"schema_version":1,"title":"T","jd_text":"` + long(65537) + `",` + tail + `}`, "invalid_input", "jd_text", ""},
		{"no content", `{"schema_version":1,"title":"T"}`, "invalid_input", "content", "is required"},
		{"no sections", `{"schema_version":1,"title":"T","content":{}}`, "invalid_input", "content.sections", "is required"},
		{"bad variant id", `{"schema_version":1,"title":"T","content":{"summary_variant_id":1,"sections":[]}}`, "invalid_input", "content.summary_variant_id", ""},
		{"too many sections", withSections("[" + strings.TrimSuffix(strings.Repeat("{},", 51), ",") + "]"), "invalid_input", "content.sections", ""},
		{"section twice", withSections(`[{"section_id":"` + sectionA + `","entries":[]},{"section_id":"` + strings.ToUpper(sectionA) + `","entries":[]}]`), "invalid_input", "content.sections[1].section_id", ""},
		{"entry twice", withSections(section(`[{"entry_id":"` + entryA + `"},{"entry_id":"` + entryA + `"}]`)), "invalid_input", "content.sections[0].entries[1].entry_id", ""},
		{"highlight twice", withSections(section(`[{"entry_id":"` + entryA + `","highlight_ids":["` + hl1 + `","` + hl1 + `"]}]`)), "invalid_input", "content.sections[0].entries[0].highlight_ids[1]", ""},
		{"highlights not a list", withSections(section(`[{"entry_id":"` + entryA + `","highlight_ids":null}]`)), "invalid_input", "content.sections[0].entries[0].highlight_ids", ""},
		{"missing entries", withSections(`[{"section_id":"` + sectionA + `"}]`), "invalid_input", "content.sections[0].entries", "is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.ParseSaveResume([]byte(tt.input))
			de := domainError(t, err)
			if de.Code != tt.code {
				t.Fatalf("code = %s (%+v), want %s", de.Code, de.Details, tt.code)
			}
			if tt.field == "" {
				return
			}
			if len(de.Details) != 1 || de.Details[0].Field != tt.field {
				t.Fatalf("details = %+v, want one on %s", de.Details, tt.field)
			}
			if tt.message != "" && de.Details[0].Message != tt.message {
				t.Errorf("message = %q, want %q", de.Details[0].Message, tt.message)
			}
		})
	}
}

func TestParseSaveResumeThemeOverrides(t *testing.T) {
	tail := `"content":{"sections":[]}`
	omitted, err := domain.ParseSaveResume([]byte(`{"schema_version":1,"title":"T",` + tail + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if omitted.ThemeOverrides != nil {
		t.Errorf("omitted ThemeOverrides = %q, want nil", *omitted.ThemeOverrides)
	}

	cleared, err := domain.ParseSaveResume([]byte(`{"schema_version":1,"title":"T","theme_overrides":{},` + tail + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if cleared.ThemeOverrides == nil || *cleared.ThemeOverrides != "{}" {
		t.Errorf("cleared ThemeOverrides = %v, want {}", cleared.ThemeOverrides)
	}

	set, err := domain.ParseSaveResume([]byte(`{"schema_version":1,"title":"T","theme_overrides":{"layout":{"company_grouping":true},"colors":{"accent":"#1e3a5f"},"fonts":{"heading":"IBM Plex Serif","body":"Inter"}},` + tail + `}`))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"fonts":{"body":"Inter","heading":"IBM Plex Serif"},"colors":{"accent":"#1e3a5f"},"layout":{"company_grouping":true}}`
	if set.ThemeOverrides == nil || *set.ThemeOverrides != want {
		t.Errorf("set ThemeOverrides = %v, want %s", set.ThemeOverrides, want)
	}
}

func TestParseSaveResumeRejectsAnEmptyKey(t *testing.T) {
	for _, input := range []string{
		`{"schema_version":1,"title":"T","content":{"sections":[]},"":true}`,
		`{"schema_version":1,"":true,"theme_overrides":{}}`,
	} {
		_, err := domain.ParseSaveResume([]byte(input))
		if de := domainError(t, err); de.Code != "invalid_input" || len(de.Details) != 1 || de.Details[0].Field != `""` || de.Details[0].Message != "Unknown field" {
			t.Errorf("%s = %+v", input, de)
		}
	}
}

func TestParseSaveResumeReadsWholeNumbers(t *testing.T) {
	for _, one := range []string{"1", "1.0", "1.000e0", "0.1e1", "10e-1", "100E-2"} {
		if _, err := domain.ParseSaveResume([]byte(`{"schema_version":` + one + `,"title":"T","content":{"sections":[]}}`)); err != nil {
			t.Errorf("schema_version %s: %v", one, err)
		}
	}
}

// Untrusted numbers can be as long as the request limit, so reading one must stay linear.
func TestParseSaveResumeReadsALongNumberCheaply(t *testing.T) {
	input := []byte(`{"schema_version":1.` + strings.Repeat("123456789", 60_000) + `}`)
	start := time.Now()
	_, err := domain.ParseSaveResume(input)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("took %s", elapsed)
	}
	if de := domainError(t, err); de.Code != "invalid_input" {
		t.Errorf("code = %s", de.Code)
	}
}

func TestParseSaveResumeRejectsValuesOfTheWrongShape(t *testing.T) {
	content := func(value string) string { return `{"schema_version":1,"title":"T","content":` + value + `}` }
	sections := func(value string) string { return content(`{"sections":` + value + `}`) }
	tests := []struct{ name, input, field, message string }{
		{"base document not a UUID", `{"schema_version":1,"title":"T","base_document_id":"x","content":{"sections":[]}}`, "base_document_id", "must be a UUID"},
		{"job description not text", `{"schema_version":1,"title":"T","jd_text":1,"content":{"sections":[]}}`, "jd_text", "must be text"},
		{"content not an object", content(`[]`), "content", "must be an object"},
		{"section not an object", sections(`["work"]`), "content.sections[0]", "must be an object"},
		{"null section ID", sections(`[{"section_id":null,"entries":[]}]`), "content.sections[0].section_id", "is required"},
		{"section ID not a UUID", sections(`[{"section_id":"x","entries":[]}]`), "content.sections[0].section_id", "must be a UUID"},
		{"entry not an object", sections(`[{"section_id":"` + sectionA + `","entries":["x"]}]`), "content.sections[0].entries[0]", "must be an object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.ParseSaveResume([]byte(tt.input))
			de := domainError(t, err)
			if de.Code != "invalid_input" || len(de.Details) != 1 || de.Details[0].Field != tt.field || de.Details[0].Message != tt.message {
				t.Errorf("error = %s %+v", de.Code, de.Details)
			}
			if got.RequestHash != "" {
				t.Errorf("a refused request was hashed: %q", got.RequestHash)
			}
		})
	}
}

func TestIsUUID(t *testing.T) {
	for value, want := range map[string]bool{sectionA: true, strings.ToUpper(sectionA): true, "{" + sectionA + "}": false, "": false} {
		if got := domain.IsUUID(value); got != want {
			t.Errorf("IsUUID(%q) = %v", value, got)
		}
	}
}
