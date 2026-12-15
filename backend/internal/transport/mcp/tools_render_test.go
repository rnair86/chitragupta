package mcptransport_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type fakeRenderer struct {
	mu     sync.Mutex
	calls  int
	failAs domain.RenderCategory
}

func (r *fakeRenderer) RenderPDF(context.Context, domain.RenderInput) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.failAs != "" {
		return nil, domain.RenderFailed(r.failAs)
	}
	return []byte(fmt.Sprintf("%%PDF-1.7 call %d", r.calls)), nil
}

func (r *fakeRenderer) Toolchain(context.Context) (domain.Toolchain, error) {
	return domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, nil
}

type exported struct {
	DocumentID  string `json:"document_id"`
	Version     int    `json:"version"`
	Format      string `json:"format"`
	DownloadURL string `json:"download_url"`
	ExpiresAt   string `json:"expires_at"`
	SizeBytes   int    `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	Filename    string `json:"filename"`
}

func TestRenderDocumentReturnsASignedLinkToTheStoredBytes(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme Corp - Data Engineer"}))
	reader := env.sessionFor(t, env.alice.ID, "read")

	if got := toolNames(t, reader); !slices.Contains(got, "render_document") {
		t.Fatalf("read token tools = %v, want render_document", got)
	}

	var first, second exported
	for _, out := range []*exported{&first, &second} {
		text, isError := env.read(t, reader, "render_document", map[string]any{"document_id": created.Document.ID})
		if isError {
			t.Fatalf("render_document = %s", text)
		}
		if err := json.Unmarshal([]byte(text), out); err != nil {
			t.Fatal(err)
		}
	}
	if first.SHA256 != second.SHA256 || env.renderer.calls != 1 {
		t.Errorf("first %+v second %+v, compiled %d times", first, second, env.renderer.calls)
	}
	if first.Version != 1 || first.Format != "pdf" || first.Filename != "Acme-Corp-Data-Engineer.pdf" ||
		first.SizeBytes != len("%PDF-1.7 call 1") || !strings.HasPrefix(first.DownloadURL, "http://app.test/dl/") {
		t.Errorf("result = %+v", first)
	}
	file, err := env.app.Download(t.Context(), strings.TrimPrefix(first.DownloadURL, "http://app.test/dl/"))
	if err != nil || string(file.PDF) != "%PDF-1.7 call 1" {
		t.Errorf("download = %q, %v", file.PDF, err)
	}
}

func TestRenderDocumentEmbedsTheFileOnlyWhenAsked(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	reader := env.sessionFor(t, env.alice.ID, "read")

	call := func(args map[string]any) *mcp.CallToolResult {
		res, err := reader.CallTool(t.Context(), &mcp.CallToolParams{Name: "render_document", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("render_document = %+v, %v", res, err)
		}
		return res
	}
	if res := call(map[string]any{"document_id": created.Document.ID, "include_file": false}); len(res.Content) != 1 {
		t.Errorf("content blocks = %d, want 1", len(res.Content))
	}
	res := call(map[string]any{"document_id": created.Document.ID, "version": 1, "include_file": true})
	if len(res.Content) != 2 {
		t.Fatalf("content blocks = %d, want 2", len(res.Content))
	}
	resource, ok := res.Content[1].(*mcp.EmbeddedResource)
	if !ok {
		t.Fatalf("content[1] = %T", res.Content[1])
	}
	wantURI := "chitragupta://documents/" + created.Document.ID + "/versions/1.pdf"
	if resource.Resource.URI != wantURI || resource.Resource.MIMEType != "application/pdf" ||
		string(resource.Resource.Blob) != "%PDF-1.7 call 1" {
		t.Errorf("resource = %+v", resource.Resource)
	}
	raw, _ := json.Marshal(resource)
	if !strings.Contains(string(raw), base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 call 1"))) {
		t.Errorf("blob is not standard base64: %s", raw)
	}
}

func TestRenderDocumentErrors(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	id := created.Document.ID
	alice := env.sessionFor(t, env.alice.ID, "read")
	bob := env.sessionFor(t, env.bob.ID, "read")

	cases := []struct {
		name    string
		session *mcp.ClientSession
		args    map[string]any
		want    string
	}{
		{"foreign document", bob, map[string]any{"document_id": id},
			`{"error":{"code":"not_found","message":"Some IDs were not found","details":[{"field":"document_id","message":"` + id + ` not found"}]}}`},
		{"missing version", alice, map[string]any{"document_id": id, "version": 7},
			`{"error":{"code":"not_found","message":"Some IDs were not found","details":[{"field":"version","message":"version 7 not found"}]}}`},
		{"no document_id", alice, map[string]any{},
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"document_id","message":"Required"}]}}`},
		{"bad uuid", alice, map[string]any{"document_id": "nope"},
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"document_id","message":"Must be a UUID"}]}}`},
		{"version zero", alice, map[string]any{"document_id": id, "version": 0},
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"version","message":"Must be a whole number of 1 or more"}]}}`},
		{"include_file text", alice, map[string]any{"document_id": id, "include_file": "yes"},
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"include_file","message":"Must be true or false"}]}}`},
		{"unknown key", alice, map[string]any{"document_id": id, "idempotency_key": "k"},
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"idempotency_key","message":"Unknown field \"idempotency_key\""}]}}`},
	}
	for _, c := range cases {
		text, isError := env.read(t, c.session, "render_document", c.args)
		if !isError || text != c.want {
			t.Errorf("%s: got %s (isError %v), want %s", c.name, text, isError, c.want)
		}
	}
	if env.renderer.calls != 0 {
		t.Errorf("a refused call compiled %d times", env.renderer.calls)
	}

	env.renderer.failAs = domain.RenderTimeout
	text, isError := env.read(t, alice, "render_document", map[string]any{"document_id": id})
	want := `{"error":{"code":"render_failed","message":"The document could not be rendered","details":[{"category":"timeout"}]}}`
	if !isError || text != want {
		t.Errorf("failed render: got %s, want %s", text, want)
	}
}
