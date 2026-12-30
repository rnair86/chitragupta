package mcptransport_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type fakeRenderer struct {
	mu     sync.Mutex
	calls  int
	failAs domain.RenderCategory
	// started and release, when set, hold every compile until release is closed.
	started   chan struct{}
	release   chan struct{}
	fonts     []domain.FontFamily
	fontsErr  error
	fontCalls int
}

func (r *fakeRenderer) RenderPDF(context.Context, domain.RenderInput) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.failAs != "" {
		return nil, domain.RenderFailed(r.failAs)
	}
	call := r.calls
	if r.release != nil {
		r.mu.Unlock()
		r.started <- struct{}{}
		<-r.release
		r.mu.Lock()
	}
	return []byte(fmt.Sprintf("%%PDF-1.7 call %d", call)), nil
}

func (*fakeRenderer) RenderSVG(context.Context, domain.RenderInput) ([]string, error) {
	return nil, nil
}

func (r *fakeRenderer) Toolchain(context.Context) (domain.Toolchain, error) {
	return domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, nil
}

func (r *fakeRenderer) Fonts(context.Context) ([]domain.FontFamily, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fontCalls++
	if r.fontsErr != nil {
		return nil, r.fontsErr
	}
	return r.fonts, nil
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
		{"include_file null", alice, map[string]any{"document_id": id, "include_file": nil},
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

func TestRenderDocumentRefusesAMissingFontBeforeRendering(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	reader := env.sessionFor(t, env.alice.ID, "read")
	env.renderer.fonts = []domain.FontFamily{{Family: "Lato", Source: domain.FontBundled}}
	env.renderer.fontCalls = 0 // the save read them too

	args := map[string]any{"document_id": created.Document.ID}
	text, isError := env.read(t, reader, "render_document", args)
	if !isError {
		t.Fatalf("missing font returned a result: %s", text)
	}
	var body struct {
		Error struct {
			Code    string          `json:"code"`
			Message string          `json:"message"`
			Details []domain.Detail `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatalf("error body %s: %v", text, err)
	}
	if body.Error.Code != domain.CodeRenderFailed || body.Error.Message != "The document could not be rendered" ||
		len(body.Error.Details) != 1 || body.Error.Details[0].Category != string(domain.RenderMissingFont) ||
		body.Error.Details[0].Message != `font family "Source Sans 3" is not available` ||
		body.Error.Details[0].Field != "" || body.Error.Details[0].RetryAfterS != nil {
		t.Errorf("missing font error = %s", text)
	}
	if env.renderer.calls != 0 || env.renderer.fontCalls != 1 {
		t.Errorf("missing font renderer calls = %d, font calls = %d", env.renderer.calls, env.renderer.fontCalls)
	}

	// The refusal stored nothing: restoring the font compiles on the next call.
	env.renderer.fonts = []domain.FontFamily{{Family: "Source Sans 3", Source: domain.FontBundled}}
	if text, isError := env.read(t, reader, "render_document", args); isError {
		t.Fatalf("after restoring the font: %s", text)
	}
	if env.renderer.calls != 1 {
		t.Errorf("compiles after restoring the font = %d, want 1", env.renderer.calls)
	}
}

func TestRenderDocumentServesAStoredArtifactAfterItsFrozenFontIsRemoved(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	reader := env.sessionFor(t, env.alice.ID, "read")
	args := map[string]any{"document_id": created.Document.ID}
	env.renderer.fontCalls = 0 // the save read them too

	firstText, isError := env.read(t, reader, "render_document", args)
	if isError {
		t.Fatalf("first render_document = %s", firstText)
	}
	var first exported
	if err := json.Unmarshal([]byte(firstText), &first); err != nil {
		t.Fatal(err)
	}
	env.renderer.fonts = nil
	secondText, isError := env.read(t, reader, "render_document", args)
	if isError {
		t.Fatalf("stored render_document = %s", secondText)
	}
	var second exported
	if err := json.Unmarshal([]byte(secondText), &second); err != nil {
		t.Fatal(err)
	}
	if first.SHA256 != second.SHA256 || second.DownloadURL == "" || first.Version != second.Version {
		t.Errorf("first = %+v, second = %+v", first, second)
	}
	if env.renderer.calls != 1 || env.renderer.fontCalls != 1 {
		t.Errorf("stored hit compiles = %d, font calls = %d; want 1 each", env.renderer.calls, env.renderer.fontCalls)
	}
	file, err := env.app.Download(t.Context(), strings.TrimPrefix(second.DownloadURL, "http://app.test/dl/"))
	if err != nil || string(file.PDF) != "%PDF-1.7 call 1" {
		t.Errorf("download = %q, %v", file.PDF, err)
	}
}

func TestRenderDocumentRateLimitIsAToolError(t *testing.T) {
	env := newSaveToolEnvWith(t, app.Options{RenderRate: 2})
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme"}))
	alice := env.sessionFor(t, env.alice.ID, "read")
	args := map[string]any{"document_id": created.Document.ID}
	for range 2 {
		if text, isError := env.read(t, alice, "render_document", args); isError {
			t.Fatalf("within the limit: %s", text)
		}
	}
	// A call that fails validation still spends a token, so the limit applies to it too.
	text, isError := env.read(t, alice, "render_document", map[string]any{"document_id": "nope"})
	if !isError || !strings.Contains(text, `"code":"rate_limited"`) || !regexp.MustCompile(`"retry_after_s":[1-9]`).MatchString(text) {
		t.Errorf("got %s (isError %v)", text, isError)
	}
}

func TestRenderDocumentBusyIsAToolError(t *testing.T) {
	env := newSaveToolEnvWith(t, app.Options{RenderWorkers: 1, RenderQueue: 1})
	alice := env.sessionFor(t, env.alice.ID, "read")
	var ids []string
	for _, title := range []string{"One", "Two", "Three"} {
		created, _ := env.save(t, env.args(map[string]any{"title": title}))
		ids = append(ids, created.Document.ID)
	}
	env.renderer.started, env.renderer.release = make(chan struct{}, 4), make(chan struct{})
	type answer struct {
		res *mcp.CallToolResult
		err error
	}
	// The workers only report; every assertion and fatal call stays on the test goroutine.
	answers := make(chan answer, 3)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	call := func(id string) {
		res, err := alice.CallTool(ctx, &mcp.CallToolParams{Name: "render_document", Arguments: map[string]any{"document_id": id}})
		answers <- answer{res, err}
	}
	var wg sync.WaitGroup
	release := sync.OnceFunc(func() { close(env.renderer.release) })
	defer release() // never leave a blocked renderer behind, whatever fails below
	wg.Go(func() { call(ids[0]) })
	select {
	case <-env.renderer.started: // the first call holds the only worker
	case a := <-answers:
		t.Fatalf("the first call answered before rendering: %+v", a)
	case <-time.After(10 * time.Second):
		t.Fatal("the first render never started")
	}
	wg.Go(func() { call(ids[1]) })
	wg.Go(func() { call(ids[2]) })

	// Whichever of the two contenders takes the queue place, the other is refused at once.
	var refused answer
	select {
	case refused = <-answers:
	case <-time.After(10 * time.Second):
		t.Fatal("no call was refused while the worker and the queue were full")
	}
	release()
	wg.Wait()
	if refused.err != nil {
		t.Fatalf("refused call: %v", refused.err)
	}
	text, isError := env.checkEnvelope(t, alice, "render_document", refused.res)
	if !isError || !strings.Contains(text, `"code":"busy"`) || !regexp.MustCompile(`"retry_after_s":[1-9]`).MatchString(text) {
		t.Errorf("refused call = %s (isError %v)", text, isError)
	}
	for range 2 {
		a := <-answers
		if a.err != nil {
			t.Errorf("an admitted call failed: %v", a.err)
			continue
		}
		if text, isError := env.checkEnvelope(t, alice, "render_document", a.res); isError {
			t.Errorf("an admitted call failed: %s", text)
		}
	}
}
