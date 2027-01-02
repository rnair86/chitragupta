package domain_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestParseSaveCoverLetterFixtures(t *testing.T) {
	create, err := domain.ParseSaveCoverLetter(fixture(t, "save_cover_letter/create.json"))
	if err != nil {
		t.Fatal(err)
	}
	if create.IdempotencyKey != "acme-cl-1" || create.DocumentID != "" || create.BaseDocumentID != "" ||
		create.Title == nil || *create.Title != "Acme Corp - Senior Data Engineer Cover Letter" ||
		create.Company == nil || *create.Company != "Acme Corp" ||
		create.Role == nil || *create.Role != "Senior Data Engineer" ||
		create.JDText == nil || !strings.HasPrefix(*create.JDText, "Acme Corp is hiring") {
		t.Errorf("create = %+v", create)
	}
	if create.ThemeOverrides != nil {
		t.Errorf("create ThemeOverrides = %q, want nil", *create.ThemeOverrides)
	}
	if create.Content.SchemaVersion != domain.CoverLetterSchemaVersion || len(create.Content.Blocks) == 0 ||
		create.Content.FrontMatter.RecipientName != "José García" ||
		!strings.HasPrefix(create.Content.Markdown, "---\nsender_name: Jordan Example\n") {
		t.Errorf("create content = %+v", create.Content)
	}
	if create.Content.Document != (domain.ContentDocument{
		Title: "Acme Corp - Senior Data Engineer Cover Letter", Company: "Acme Corp", Role: "Senior Data Engineer",
	}) {
		t.Errorf("create content document = %+v", create.Content.Document)
	}

	appendReq, err := domain.ParseSaveCoverLetter(fixture(t, "save_cover_letter/append.json"))
	if err != nil {
		t.Fatal(err)
	}
	if appendReq.IdempotencyKey != "acme-cl-2" || appendReq.DocumentID != "01960a40-2000-7000-8000-000000000811" ||
		appendReq.ExpectedVersion != 1 || appendReq.BaseDocumentID != "" ||
		appendReq.Title != nil || appendReq.Company != nil || appendReq.Role != nil || appendReq.JDText != nil {
		t.Errorf("append = %+v", appendReq)
	}
	const wantOverrides = `{"fonts":{"body":"Inter","heading":"Inter","size_pt":10.5},"colors":{"accent":"#1e3a5f"}}`
	if appendReq.ThemeOverrides == nil || *appendReq.ThemeOverrides != wantOverrides {
		t.Errorf("append ThemeOverrides = %v, want %s", appendReq.ThemeOverrides, wantOverrides)
	}
	if len(appendReq.Content.Blocks) == 0 || appendReq.Content.Document.Title != "" {
		t.Errorf("append content = %+v", appendReq.Content)
	}
}

func TestParseSaveCoverLetterNormalizesTextAndParsesMarkdown(t *testing.T) {
	raw := `{"schema_version":1,"title":"  T  ","company":" ","role":" R ","jd_text":"  a\r\nb \n",` +
		`"markdown":"Hello **world**.\r\n","theme_overrides":{}}`
	got, err := domain.ParseSaveCoverLetter([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if *got.Title != "T" || *got.Company != "" || *got.Role != "R" || *got.JDText != "a\nb" {
		t.Errorf("title=%q company=%q role=%q jd=%q", *got.Title, *got.Company, *got.Role, *got.JDText)
	}
	if got.ThemeOverrides == nil || *got.ThemeOverrides != "{}" {
		t.Errorf("ThemeOverrides = %v, want {}", got.ThemeOverrides)
	}
	if got.Content.Markdown != "Hello **world**.\n" || len(got.Content.Blocks) != 1 {
		t.Errorf("content = %+v", got.Content)
	}
}

func TestSaveCoverLetterRequestHash(t *testing.T) {
	hash := func(raw string) string {
		t.Helper()
		req, err := domain.ParseSaveCoverLetter([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return req.RequestHash
	}
	base := hash(`{"schema_version":1,"title":"T","markdown":"Hello.","idempotency_key":"a"}`)
	// The tool name and a line feed prefix the RFC 8785 form without idempotency_key.
	sum := sha256.Sum256([]byte("save_cover_letter\n" + `{"markdown":"Hello.","schema_version":1,"title":"T"}`))
	if want := hex.EncodeToString(sum[:]); base != want {
		t.Fatalf("hash = %s, want %s", base, want)
	}
	if got := hash(`{"markdown":"Hello.","title":"T","schema_version":1,"idempotency_key":"b"}`); got != base {
		t.Errorf("reordered keys and another key gave %s, want %s", got, base)
	}
	if got := hash(`{"schema_version":1,"title":"T ","markdown":"Hello."}`); got == base {
		t.Error("changed whitespace inside a string kept the hash")
	}
	if got := hash(`{"schema_version":1,"title":"T","markdown":"Hello.\n"}`); got == base {
		t.Error("changed markdown kept the hash")
	}
}

func TestParseSaveCoverLetterFailures(t *testing.T) {
	const tail = `"markdown":"Hello."`
	long := func(n int) string { return strings.Repeat("x", n) }
	tests := []struct {
		name, input, code, field, message string
	}{
		{"not an object", `[]`, "invalid_input", "", ""},
		{"trailing data", `{"schema_version":1} {}`, "invalid_input", "", ""},
		{"duplicate key", `{"schema_version":1,"title":"a","title":"b",` + tail + `}`, "invalid_input", "", ""},
		{"lone surrogate", `{"schema_version":1,"title":"\ud800",` + tail + `}`, "invalid_input", "", ""},
		{"no schema version", `{"title":"T",` + tail + `}`, "invalid_input", "schema_version", "is required"},
		{"future schema version wins over everything", `{"schema_version":2,"nope":1}`, "unsupported_schema_version", "schema_version", "Supported versions: 1"},
		{"fractional schema version", `{"schema_version":1.5}`, "invalid_input", "schema_version", ""},
		{"fraction that float64 rounds away", `{"schema_version":1.0000000000000001}`, "invalid_input", "schema_version", "must be an integer"},
		{"schema version beyond float64", `{"schema_version":1e309}`, "unsupported_schema_version", "schema_version", "Supported versions: 1"},
		{"schema version below float64", `{"schema_version":1e-99999999999999999999}`, "invalid_input", "schema_version", "must be an integer"},
		{"string schema version", `{"schema_version":"1"}`, "invalid_input", "schema_version", ""},
		{"unknown keys in byte order", `{"schema_version":1,"zeta":1,"alpha":1,` + tail + `}`, "invalid_input", "alpha", "Unknown field"},
		{"unknown key wins over a bad value", `{"schema_version":1,"title":5,"nope":1,` + tail + `}`, "invalid_input", "nope", "Unknown field"},
		{"empty unknown key", `{"schema_version":1,"title":"T",` + tail + `,"":true}`, "invalid_input", `""`, "Unknown field"},
		{"unknown theme override", `{"schema_version":1,"title":"T","theme_overrides":{"bogus":1},` + tail + `}`, "invalid_input", "theme_overrides.bogus", "Unknown field"},
		{"theme margin too small", `{"schema_version":1,"title":"T","theme_overrides":{"page":{"margins_mm":{"top":4}}},` + tail + `}`, "invalid_input", "theme_overrides.page.margins_mm.top", ""},
		{"null theme overrides", `{"schema_version":1,"title":"T","theme_overrides":null,` + tail + `}`, "invalid_input", "theme_overrides", "must be an object"},
		{"bad idempotency key", `{"schema_version":1,"idempotency_key":"a b",` + tail + `}`, "invalid_input", "idempotency_key", ""},
		{"long idempotency key", `{"schema_version":1,"idempotency_key":"` + long(129) + `",` + tail + `}`, "invalid_input", "idempotency_key", ""},
		{"document id not a uuid", `{"schema_version":1,"document_id":"x","expected_version":1,` + tail + `}`, "invalid_input", "document_id", ""},
		{"base document id not a uuid", `{"schema_version":1,"title":"T","base_document_id":"x",` + tail + `}`, "invalid_input", "base_document_id", "must be a UUID"},
		{"both targets", `{"schema_version":1,"document_id":"` + docID + `","expected_version":1,"base_document_id":"` + docID + `",` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"both targets with a bad version", `{"schema_version":1,"document_id":"` + docID + `","base_document_id":"` + docID + `","expected_version":0,` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"both targets, one null", `{"schema_version":1,"document_id":"` + docID + `","base_document_id":null,"expected_version":1,` + tail + `}`, "invalid_input", "base_document_id", "Use document_id or base_document_id, not both"},
		{"document id alone", `{"schema_version":1,"document_id":"` + docID + `",` + tail + `}`, "invalid_input", "expected_version", "is required with document_id"},
		{"version alone", `{"schema_version":1,"expected_version":1,"title":"T",` + tail + `}`, "invalid_input", "expected_version", "is only allowed with document_id"},
		{"version zero", `{"schema_version":1,"document_id":"` + docID + `","expected_version":0,` + tail + `}`, "invalid_input", "expected_version", ""},
		{"fractional expected version", `{"schema_version":1,"document_id":"` + docID + `","expected_version":1.0000000000000001,` + tail + `}`, "invalid_input", "expected_version", ""},
		{"create without title", `{"schema_version":1,` + tail + `}`, "invalid_input", "title", "is required"},
		{"blank title", `{"schema_version":1,"title":"  ",` + tail + `}`, "invalid_input", "title", ""},
		{"long title", `{"schema_version":1,"title":"` + long(201) + `",` + tail + `}`, "invalid_input", "title", ""},
		{"two line company", `{"schema_version":1,"title":"T","company":"a\nb",` + tail + `}`, "invalid_input", "company", ""},
		{"null role", `{"schema_version":1,"title":"T","role":null,` + tail + `}`, "invalid_input", "role", ""},
		{"long jd", `{"schema_version":1,"title":"T","jd_text":"` + long(65537) + `",` + tail + `}`, "invalid_input", "jd_text", ""},
		{"job description not text", `{"schema_version":1,"title":"T","jd_text":1,` + tail + `}`, "invalid_input", "jd_text", "must be text"},
		{"no markdown", `{"schema_version":1,"title":"T"}`, "invalid_input", "markdown", "is required"},
		{"markdown not text", `{"schema_version":1,"title":"T","markdown":1}`, "invalid_input", "markdown", "must be text"},
		{"long markdown", `{"schema_version":1,"title":"T","markdown":"` + long(65537) + `"}`, "invalid_input", "markdown", "must be at most 65536 bytes"},
		{"empty markdown", `{"schema_version":1,"title":"T","markdown":""}`, "invalid_input", "markdown", "line 1: cover letter body is required"},
		{"heading in markdown", `{"schema_version":1,"title":"T","markdown":"# Heading"}`, "invalid_input", "markdown", "line 1: headings are not supported in cover letters"},
		{"heading after CRLF reports normalized line", `{"schema_version":1,"title":"T","markdown":"Hello.\r\n\r\n# Heading"}`, "invalid_input", "markdown", "line 3: headings are not supported in cover letters"},
		{"table in markdown", `{"schema_version":1,"title":"T","markdown":"| Name | Role |\n| --- | --- |"}`, "invalid_input", "markdown", "line 1: tables are not supported in cover letters"},
		{"YAML block marker in front matter", `{"schema_version":1,"title":"T","markdown":"---\nsender_name: |\n---\nBody."}`, "invalid_input", "markdown", "line 2: remove YAML block marker from 'sender_name' (use indented continuation lines for address fields)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.ParseSaveCoverLetter([]byte(tt.input))
			de := domainError(t, err)
			if de.Code != tt.code {
				t.Fatalf("code = %s (%+v), want %s", de.Code, de.Details, tt.code)
			}
			if got.RequestHash != "" {
				t.Errorf("a refused request was hashed: %q", got.RequestHash)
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
