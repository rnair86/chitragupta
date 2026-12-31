package domain_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	browserDocID   = "01960a40-2000-7000-8000-000000000801"
	browserContent = `"content":{"basics":{"refresh_contact":false,"refresh_introduction":false},"sections":[]}`
)

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TestParseBrowserWriteReadsEachOperation(t *testing.T) {
	create, err := domain.ParseBrowserWrite(domain.BrowserCreate, "",
		[]byte(`{"request_key":"k1","title":"  Acme  ","jd_text":" a\r\nb ",`+browserContent+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if create.RequestKey != "k1" || create.Title != "Acme" || create.Company != "" || create.Role != "" ||
		create.JDText == nil || *create.JDText != "a\nb" || create.BaseVersion != 0 {
		t.Errorf("create = %+v", create)
	}

	appended, err := domain.ParseBrowserWrite(domain.BrowserAppend, strings.ToUpper(browserDocID),
		[]byte(`{"request_key":"k2","base_version":1,"expected_version":2,"title":"T","company":"C","role":"R",`+browserContent+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if appended.DocumentID != browserDocID || appended.BaseVersion != 1 || appended.ExpectedVersion != 2 ||
		appended.Company != "C" || appended.Role != "R" || appended.JDText != nil || !appended.Stale() {
		t.Errorf("append = %+v", appended)
	}
}

func TestParseBrowserWriteHashesTheCanonicalUntrimmedBody(t *testing.T) {
	req, err := domain.ParseBrowserWrite(domain.BrowserCopy, browserDocID,
		[]byte(`{"title":" T ","request_key":"k","base_version":1.0,`+browserContent+`}`))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256Hex("copy\n" + browserDocID + "\n" +
		`{"base_version":1,"content":{"basics":{"refresh_contact":false,"refresh_introduction":false},"sections":[]},"title":" T "}`)
	if req.RequestHash != want {
		t.Errorf("hash = %s, want %s", req.RequestHash, want)
	}
}

func TestParseBrowserWriteNamesTheFirstBadField(t *testing.T) {
	const appendHead = `"request_key":"k","base_version":2,"expected_version":2,"title":"T",`
	tests := []struct {
		name  string
		op    domain.BrowserOperation
		body  string
		field string
	}{
		{"not an object", domain.BrowserCreate, `[]`, ""},
		{"repeated name", domain.BrowserCreate, `{"title":"a","title":"b"}`, ""},
		{"unknown field", domain.BrowserCreate, `{"request_key":"k","title":"T","base_version":1,` + browserContent + `}`, "base_version"},
		{"no key", domain.BrowserCreate, `{"title":"T",` + browserContent + `}`, "request_key"},
		{"bad key", domain.BrowserCreate, `{"request_key":"a b","title":"T",` + browserContent + `}`, "request_key"},
		{"long key", domain.BrowserCreate, `{"request_key":"` + strings.Repeat("k", 129) + `","title":"T",` + browserContent + `}`, "request_key"},
		{"no base", domain.BrowserCopy, `{"request_key":"k","title":"T",` + browserContent + `}`, "base_version"},
		{"no expected", domain.BrowserAppend, `{"request_key":"k","base_version":1,"title":"T",` + browserContent + `}`, "expected_version"},
		{"zero expected", domain.BrowserAppend, `{"request_key":"k","base_version":1,"expected_version":0,"title":"T",` + browserContent + `}`, "expected_version"},
		{"no title", domain.BrowserCreate, `{"request_key":"k",` + browserContent + `}`, "title"},
		{"blank title", domain.BrowserCreate, `{"request_key":"k","title":"  ",` + browserContent + `}`, "title"},
		{"company lines", domain.BrowserCreate, `{"request_key":"k","title":"T","company":"a\nb",` + browserContent + `}`, "company"},
		{"long role", domain.BrowserCreate, `{"request_key":"k","title":"T","role":"` + strings.Repeat("r", 201) + `",` + browserContent + `}`, "role"},
		{"jd type", domain.BrowserCreate, `{"request_key":"k","title":"T","jd_text":1,` + browserContent + `}`, "jd_text"},
		{"jd size", domain.BrowserCreate, `{"request_key":"k","title":"T","jd_text":"` + strings.Repeat("j", 65537) + `",` + browserContent + `}`, "jd_text"},
		{"stale jd", domain.BrowserAppend, `{"request_key":"k","base_version":1,"expected_version":2,"title":"T","jd_text":"",` + browserContent + `}`, "jd_text"},
		{"no content", domain.BrowserAppend, `{` + appendHead + `"jd_text":"x"}`, "content"},
		{"bad content", domain.BrowserAppend, `{` + appendHead + `"content":{"sections":[]}}`, "content.basics"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.ParseBrowserWrite(tt.op, browserDocID, []byte(tt.body))
			var de *domain.Error
			if !errors.As(err, &de) || de.Code != "invalid_input" {
				t.Fatalf("err = %v, want invalid_input", err)
			}
			if tt.field == "" {
				return
			}
			if len(de.Details) != 1 || de.Details[0].Field != tt.field {
				t.Errorf("details = %+v, want field %s", de.Details, tt.field)
			}
		})
	}
}

func TestParseBrowserRestore(t *testing.T) {
	body := []byte(`{"request_key":"k","expected_version":3}`)
	req, err := domain.ParseBrowserRestore(strings.ToUpper(browserDocID), "1", body)
	if err != nil {
		t.Fatal(err)
	}
	if req.Operation != domain.BrowserRestore || req.DocumentID != browserDocID || req.RequestKey != "k" ||
		req.BaseVersion != 1 || req.ExpectedVersion != 3 {
		t.Errorf("restore = %+v", req)
	}
	if want := sha256Hex("restore\n" + browserDocID + ":1\n" + `{"expected_version":3}`); req.RequestHash != want {
		t.Errorf("hash = %s, want %s", req.RequestHash, want)
	}
}

// A version that names no revision parses as 0, so the write reports it missing in its check order.
func TestParseBrowserRestoreUnreadableVersion(t *testing.T) {
	for _, version := range []string{"", "0", "-1", "one", "1.5", "99999999999999999999"} {
		req, err := domain.ParseBrowserRestore(browserDocID, version, []byte(`{"request_key":"k","expected_version":1}`))
		if err != nil || req.BaseVersion != 0 {
			t.Errorf("%q = %d, %v", version, req.BaseVersion, err)
		}
	}
}

func TestParseBrowserRestoreNamesTheFirstBadField(t *testing.T) {
	for name, tt := range map[string]struct{ body, field string }{
		"not an object": {`null`, ""},
		"unknown field": {`{"request_key":"k","expected_version":1,"title":"T"}`, "title"},
		"no key":        {`{"expected_version":1}`, "request_key"},
		"no expected":   {`{"request_key":"k"}`, "expected_version"},
		"zero expected": {`{"request_key":"k","expected_version":0}`, "expected_version"},
	} {
		_, err := domain.ParseBrowserRestore(browserDocID, "1", []byte(tt.body))
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "invalid_input" {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if tt.field != "" && (len(de.Details) != 1 || de.Details[0].Field != tt.field) {
			t.Errorf("%s: details = %+v", name, de.Details)
		}
	}
}

func TestParseBrowserWriteReadsThemeOverridesAndTemplateVersion(t *testing.T) {
	bare, err := domain.ParseBrowserWrite(domain.BrowserCreate, "", []byte(`{"request_key":"k","title":"T",`+browserContent+`}`))
	if err != nil || bare.ThemeOverrides != nil || bare.TemplateVersion != 0 {
		t.Fatalf("omitted = %v %d, %v", bare.ThemeOverrides, bare.TemplateVersion, err)
	}
	cleared, err := domain.ParseBrowserWrite(domain.BrowserCreate, "",
		[]byte(`{"request_key":"k","title":"T","theme_overrides":{},`+browserContent+`}`))
	if err != nil || cleared.ThemeOverrides == nil || *cleared.ThemeOverrides != "{}" || cleared.RequestHash == bare.RequestHash {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	for _, op := range []domain.BrowserOperation{domain.BrowserCopy, domain.BrowserAppend} {
		head := `{"request_key":"k","base_version":1,"title":"T",`
		if op == domain.BrowserAppend {
			head += `"expected_version":1,`
		}
		parse := func(extra string) domain.BrowserWrite {
			w, err := domain.ParseBrowserWrite(op, browserDocID, []byte(head+extra+browserContent+`}`))
			if err != nil {
				t.Fatal(err)
			}
			return w
		}
		got := parse(`"template_version":2,"theme_overrides":{"fonts":{"body":"Inter"}},`)
		if got.TemplateVersion != 2 || got.ThemeOverrides == nil || *got.ThemeOverrides != `{"fonts":{"body":"Inter"}}` {
			t.Errorf("%s = %+v", op, got)
		}
		if parse(`"template_version":2,`).RequestHash == parse(`"template_version":3,`).RequestHash {
			t.Errorf("%s: template_version is not hashed", op)
		}
	}
}

func TestParseBrowserWriteRefusesBadThemeFields(t *testing.T) {
	head := `{"request_key":"k","base_version":1,"title":"T",`
	for _, tt := range []struct {
		op          domain.BrowserOperation
		body, field string
	}{
		{domain.BrowserCreate, `{"request_key":"k","title":"T","template_version":1,` + browserContent + `}`, "template_version"},
		{domain.BrowserCopy, head + `"template_version":0,` + browserContent + `}`, "template_version"},
		{domain.BrowserCopy, head + `"template_version":null,` + browserContent + `}`, "template_version"},
		{domain.BrowserCopy, head + `"theme_overrides":null,` + browserContent + `}`, "theme_overrides"},
		{domain.BrowserCopy, head + `"theme_overrides":{"fonts":{"size_pt":20}},` + browserContent + `}`, "theme_overrides.fonts.size_pt"},
	} {
		_, err := domain.ParseBrowserWrite(tt.op, browserDocID, []byte(tt.body))
		var de *domain.Error
		if !errors.As(err, &de) || len(de.Details) != 1 || de.Details[0].Field != tt.field {
			t.Errorf("%s: err = %v, want field %s", tt.body, err, tt.field)
		}
	}
}

func TestParseBrowserPreviewReadsNewAndExistingDrafts(t *testing.T) {
	created, err := domain.ParseBrowserPreview([]byte(`{"draft_id":"d-1","title":"  Acme  ",` + browserContent + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.DraftID != "d-1" || created.Title != "Acme" || created.Company != "" || created.Role != "" ||
		created.DocumentID != "" || created.BaseVersion != 0 || created.TemplateVersion != 0 || created.ThemeOverrides != nil {
		t.Errorf("new = %+v", created)
	}

	existing, err := domain.ParseBrowserPreview([]byte(`{"draft_id":"d","document_id":"` + strings.ToUpper(browserDocID) +
		`","base_version":2,"template_version":3,"title":"T","company":"C","role":"R","theme_overrides":{},` + browserContent + `}`))
	if err != nil {
		t.Fatal(err)
	}
	if existing.DocumentID != browserDocID || existing.BaseVersion != 2 || existing.TemplateVersion != 3 ||
		existing.Company != "C" || existing.Role != "R" || existing.ThemeOverrides == nil || *existing.ThemeOverrides != "{}" {
		t.Errorf("existing = %+v", existing)
	}
}

func TestParseBrowserPreviewNamesTheBadField(t *testing.T) {
	const head = `"draft_id":"d","title":"T",`
	const onDoc = head + `"document_id":"` + browserDocID + `","base_version":1,`
	for name, tt := range map[string]struct{ body, field string }{
		"no draft_id":                       {`"title":"T",` + browserContent, "draft_id"},
		"bad draft_id":                      {`"draft_id":"a b","title":"T",` + browserContent, "draft_id"},
		"long draft_id":                     {`"draft_id":"` + strings.Repeat("a", 129) + `","title":"T",` + browserContent, "draft_id"},
		"document without base":             {head + `"document_id":"` + browserDocID + `",` + browserContent, "base_version"},
		"base without document":             {head + `"base_version":1,` + browserContent, "document_id"},
		"malformed document_id":             {head + `"document_id":"x","base_version":1,` + browserContent, "document_id"},
		"zero base_version":                 {head + `"document_id":"` + browserDocID + `","base_version":0,` + browserContent, "base_version"},
		"template_version without document": {head + `"template_version":1,` + browserContent, "template_version"},
		"zero template_version":             {onDoc + `"template_version":0,` + browserContent, "template_version"},
		"jd_text":                           {head + `"jd_text":"x",` + browserContent, "jd_text"},
		"request_key":                       {head + `"request_key":"x",` + browserContent, "request_key"},
		"no title":                          {`"draft_id":"d",` + browserContent, "title"},
		"long company":                      {head + `"company":"` + strings.Repeat("a", 201) + `",` + browserContent, "company"},
		"null theme":                        {head + `"theme_overrides":null,` + browserContent, "theme_overrides"},
		"no content":                        {`"draft_id":"d","title":"T"`, "content"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := domain.ParseBrowserPreview([]byte("{" + tt.body + "}"))
			var de *domain.Error
			if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &de) || de.Details[0].Field != tt.field {
				t.Errorf("err = %v, want invalid %s", err, tt.field)
			}
		})
	}
	if _, err := domain.ParseBrowserPreview([]byte(`[]`)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("non-object = %v", err)
	}
}
