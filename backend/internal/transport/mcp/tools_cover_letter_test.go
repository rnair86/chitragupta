package mcptransport_test

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// newCoverLetterToolEnv is newSaveToolEnvWith with every bundled font available, so cover-letter
// themes validate with the template's default body and heading families.
func newCoverLetterToolEnv(t *testing.T, opts ...app.Options) *saveToolEnv {
	t.Helper()
	var appOpts app.Options
	if len(opts) > 0 {
		appOpts = opts[0]
	}
	env := newSaveToolEnvWith(t, appOpts)
	env.renderer.fonts = nil
	for _, family := range domain.BundledFontFamilies {
		env.renderer.fonts = append(env.renderer.fonts, domain.FontFamily{Family: family, Source: domain.FontBundled})
	}
	return env
}

func coverLetterArgs(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../../../docs/contracts/fixtures/save_cover_letter/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func (e *saveToolEnv) readCover(t *testing.T, session *mcp.ClientSession, args any) (string, bool) {
	t.Helper()
	return e.read(t, session, "save_cover_letter", args)
}

func TestSaveCoverLetterToolSchemasMatchContracts(t *testing.T) {
	env := newCoverLetterToolEnv(t)
	tool := env.tool(t, env.session, "save_cover_letter")

	want := readContractSchema(t, "save_cover_letter.v1.input.schema.json")
	themeDefs := readContractSchema(t, "template-data.v1.theme.schema.json")["$defs"].(map[string]any)
	for _, name := range []string{"color", "margin", "family", "partial_theme"} {
		want["$defs"].(map[string]any)[name] = themeDefs[name]
	}
	want["properties"].(map[string]any)["theme_overrides"].(map[string]any)["$ref"] = "#/$defs/partial_theme"
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"$schema", "$id", "title", "description"} {
		delete(want, key)
		delete(got, key)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("inputSchema differs from the contract:\n%s", raw)
	}

	defs := readContractSchema(t, "save_resume.v1.outputs.schema.json")["$defs"].(map[string]any)
	wantDefs := map[string]any{}
	for _, name := range []string{"uuid", "timestamp", "template_ref", "document", "revision"} {
		wantDefs[name] = defs[name]
	}
	wantOut := map[string]any{"type": "object", "$defs": wantDefs, "oneOf": []any{defs["save_resume_result"], defs["error"]}}
	rawOut, err := json.Marshal(tool.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var gotOut map[string]any
	if err := json.Unmarshal(rawOut, &gotOut); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotOut, wantOut) {
		t.Errorf("outputSchema differs from the contract:\n%s", rawOut)
	}
}

func TestSaveCoverLetterToolCreateAppendCopyAndReplay(t *testing.T) {
	env := newCoverLetterToolEnv(t)
	ctx := t.Context()

	createArgs := coverLetterArgs(t, "create.json")
	text, isError := env.readCover(t, env.session, createArgs)
	if isError {
		t.Fatalf("create = %s", text)
	}
	var created domain.SaveResumeResult
	if err := json.Unmarshal([]byte(text), &created); err != nil {
		t.Fatal(err)
	}
	if created.Outcome != domain.OutcomeCreated || created.Document.Kind != domain.DocumentCoverLetter ||
		created.Document.Version != 1 || created.Document.Title != "Acme Corp - Senior Data Engineer Cover Letter" ||
		created.Document.Template.BuiltinKey == nil || *created.Document.Template.BuiltinKey != domain.BuiltinCoverLetterKey ||
		created.Revision.Version != 1 || created.Revision.SourceProfileRevisionID != nil ||
		created.Revision.CreatedBy != domain.CreatedByAgent || created.Revision.APITokenID == nil ||
		created.Revision.APITokenName == nil || *created.Revision.APITokenName != "Tailoring" {
		t.Errorf("created = %+v", created)
	}
	if !strings.Contains(text, `"source_profile_revision_id":null`) || !strings.Contains(text, `"kind":"cover_letter"`) {
		t.Errorf("result JSON = %s", text)
	}
	id := created.Document.ID
	stored, err := env.store.DocumentRevision(ctx, env.alice.ID, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.DecodeCoverLetterContent([]byte(stored.ContentJSON), stored.ContentSchemaVersion)
	if err != nil {
		t.Fatalf("stored content: %v\n%s", err, stored.ContentJSON)
	}
	if content.Document.Title != created.Document.Title || content.Document.Company != "Acme Corp" ||
		content.FrontMatter.SenderName != "Jordan Example" || len(content.Blocks) == 0 ||
		stored.SourceProfileRevisionID != "" || stored.ThemeOverridesJSON != "{}" {
		t.Errorf("stored = %+v\ncontent = %+v", stored, content)
	}

	// A repeated key replays the stored response byte for byte.
	if replay, replayErr := env.readCover(t, env.session, createArgs); replayErr || replay != text {
		t.Errorf("replay = %s (isError=%v)\nwant %s", replay, replayErr, text)
	}

	// Append from the contract fixture keeps omitted metadata and stores its theme overrides.
	appendArgs := coverLetterArgs(t, "append.json")
	appendArgs["document_id"] = id
	appendText, isError := env.readCover(t, env.session, appendArgs)
	if isError {
		t.Fatalf("append = %s", appendText)
	}
	var appended domain.SaveResumeResult
	if err := json.Unmarshal([]byte(appendText), &appended); err != nil {
		t.Fatal(err)
	}
	if appended.Outcome != domain.OutcomeAppended || appended.Document.ID != id || appended.Document.Version != 2 ||
		appended.Document.Title != created.Document.Title || appended.Document.Company != "Acme Corp" ||
		appended.Document.Role != "Senior Data Engineer" || appended.Revision.SourceProfileRevisionID != nil {
		t.Errorf("appended = %+v", appended)
	}
	const wantOverrides = `{"fonts":{"body":"Inter","heading":"Inter","size_pt":10.5},"colors":{"accent":"#1e3a5f"}}`
	second, err := env.store.DocumentRevision(ctx, env.alice.ID, id, 2)
	if err != nil {
		t.Fatal(err)
	}
	if second.ThemeOverridesJSON != wantOverrides || second.SourceProfileRevisionID != "" {
		t.Errorf("second revision = %+v", second)
	}

	// Omitted metadata keeps the head; "" clears company, role and jd_text.
	clearArgs := map[string]any{
		"schema_version": 1, "document_id": id, "expected_version": 2,
		"company": "", "role": "", "jd_text": "", "markdown": "Short body.",
	}
	clearText, isError := env.readCover(t, env.session, clearArgs)
	if isError {
		t.Fatalf("clear = %s", clearText)
	}
	var cleared domain.SaveResumeResult
	if err := json.Unmarshal([]byte(clearText), &cleared); err != nil {
		t.Fatal(err)
	}
	if cleared.Outcome != domain.OutcomeAppended || cleared.Document.Version != 3 ||
		cleared.Document.Title != created.Document.Title || cleared.Document.Company != "" || cleared.Document.Role != "" {
		t.Errorf("cleared = %+v", cleared)
	}
	third, err := env.store.DocumentRevision(ctx, env.alice.ID, id, 3)
	if err != nil {
		t.Fatal(err)
	}
	clearedContent, err := domain.DecodeCoverLetterContent([]byte(third.ContentJSON), third.ContentSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if clearedContent.Document != (domain.ContentDocument{Title: created.Document.Title}) ||
		third.ThemeOverridesJSON != wantOverrides {
		t.Errorf("cleared content = %+v, overrides = %s", clearedContent.Document, third.ThemeOverridesJSON)
	}

	// Copy inherits the base's template version and theme overrides, clearing omitted metadata.
	copyArgs := map[string]any{"schema_version": 1, "base_document_id": id, "title": "Globex", "markdown": "Copy body."}
	copyText, isError := env.readCover(t, env.session, copyArgs)
	if isError {
		t.Fatalf("copy = %s", copyText)
	}
	var copied domain.SaveResumeResult
	if err := json.Unmarshal([]byte(copyText), &copied); err != nil {
		t.Fatal(err)
	}
	if copied.Outcome != domain.OutcomeCopied || copied.Document.ID == id || copied.Document.Version != 1 ||
		copied.Document.Kind != domain.DocumentCoverLetter || copied.Document.Company != "" || copied.Document.Role != "" ||
		copied.Document.Template.Version != 1 || copied.Revision.SourceProfileRevisionID != nil {
		t.Errorf("copied = %+v", copied)
	}
	first, err := env.store.DocumentRevision(ctx, env.alice.ID, copied.Document.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	copiedContent, err := domain.DecodeCoverLetterContent([]byte(first.ContentJSON), first.ContentSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if copiedContent.Document != (domain.ContentDocument{Title: "Globex"}) || first.ThemeOverridesJSON != wantOverrides {
		t.Errorf("copied content = %+v, overrides = %s", copiedContent.Document, first.ThemeOverridesJSON)
	}

	// The base document is unchanged (still version 3).
	if head, err := env.store.DocumentByID(ctx, env.alice.ID, id); err != nil || head.Version != 3 {
		t.Errorf("base head = %+v, %v", head, err)
	}

	// Logs never contain markdown, job description or title text.
	const (
		logMarkerTitle = "LOG-MARKER-TITLE"
		logMarkerJD    = "LOG-MARKER-JD"
		logMarkerMD    = "LOG-MARKER-MD"
	)
	if _, isError := env.readCover(t, env.session, map[string]any{
		"schema_version": 1, "title": logMarkerTitle, "jd_text": logMarkerJD, "markdown": logMarkerMD,
	}); isError {
		t.Fatal("sentinel create failed")
	}
	logs := env.logs.String()
	for _, leaked := range []string{logMarkerTitle, logMarkerJD, logMarkerMD, "Acme Corp is hiring", "I am applying"} {
		if strings.Contains(logs, leaked) {
			t.Errorf("logs contain %q", leaked)
		}
	}
}

func TestSaveCoverLetterToolScopeFilteringAndRateLimit(t *testing.T) {
	env := newCoverLetterToolEnv(t)
	ctx := t.Context()

	raw, err := os.ReadFile("../../../../docs/contracts/fixtures/save_cover_letter/scope-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
	var refusal struct {
		ToolCallReadTokenRefusal struct {
			TokenScopes []string `json:"token_scopes"`
			Response    struct {
				IsError           bool            `json:"isError"`
				StructuredContent json.RawMessage `json:"structuredContent"`
				Content           []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"response"`
		} `json:"tool_call_read_token_refusal"`
	}
	if err := json.Unmarshal(raw, &refusal); err != nil {
		t.Fatal(err)
	}
	wantRefusal := refusal.ToolCallReadTokenRefusal.Response

	refuse := func(session *mcp.ClientSession) {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "save_cover_letter", Arguments: map[string]any{}})
		if err != nil {
			t.Fatalf("save_cover_letter protocol error: %v", err)
		}
		if res.IsError != wantRefusal.IsError || len(res.Content) != 1 {
			t.Fatalf("refusal = %+v", res)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if text != wantRefusal.Content[0].Text {
			t.Errorf("refusal text = %s, want %s", text, wantRefusal.Content[0].Text)
		}
		structured, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if err := json.Unmarshal(structured, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(wantRefusal.StructuredContent, &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("refusal structured = %s, want %s", structured, wantRefusal.StructuredContent)
		}
	}

	readOnly := env.sessionFor(t, env.alice.ID, "read")
	if got, want := toolNames(t, readOnly), []string{"get_document", "get_profile", "list_documents", "render_document"}; !slices.Equal(got, want) {
		t.Errorf("read token tools = %v, want %v", got, want)
	}
	refuse(readOnly)

	profileWriter := env.sessionFor(t, env.alice.ID, "profile:write")
	profileTools := toolNames(t, profileWriter)
	if slices.Contains(profileTools, "save_cover_letter") || slices.Contains(profileTools, "save_resume") {
		t.Errorf("profile:write token sees document write tools: %v", profileTools)
	}
	if want := []string{"add_or_update_profile_entry", "batch_upsert_profile_entries", "get_document", "get_profile", "list_documents", "render_document"}; !slices.Equal(profileTools, want) {
		t.Errorf("profile token tools = %v, want %v", profileTools, want)
	}
	refuse(profileWriter)

	if got, want := toolNames(t, env.session), []string{
		"get_document", "get_profile", "list_documents", "render_document", "save_cover_letter", "save_resume",
	}; !slices.Equal(got, want) {
		t.Errorf("documents:write token tools = %v, want %v", got, want)
	}

	// WRITE_RATE is shared with save_resume: two writes exhaust it, and the refusal comes first.
	limited := newCoverLetterToolEnv(t, app.Options{WriteRate: 2})
	limited.save(t, limited.args(map[string]any{"title": "Resume"}))
	if text, isError := limited.readCover(t, limited.session, map[string]any{
		"schema_version": 1, "title": "Cover", "idempotency_key": "rate-1", "markdown": "Hello.",
	}); isError {
		t.Fatalf("cover save = %s", text)
	}
	text, isError := limited.readCover(t, limited.session, map[string]any{"schema_version": 2})
	if !isError || !strings.Contains(text, `"code":"rate_limited"`) || !strings.Contains(text, `"retry_after_s":`) {
		t.Errorf("call over the write rate = %s", text)
	}
}

func TestSaveCoverLetterToolContractErrors(t *testing.T) {
	env := newCoverLetterToolEnv(t)
	ctx := t.Context()

	createdText, isError := env.readCover(t, env.session, map[string]any{
		"schema_version": 1, "title": "Acme", "idempotency_key": "k", "markdown": "Hello.",
	})
	if isError {
		t.Fatalf("create = %s", createdText)
	}
	var created domain.SaveResumeResult
	if err := json.Unmarshal([]byte(createdText), &created); err != nil {
		t.Fatal(err)
	}
	id := created.Document.ID
	if text, isError := env.readCover(t, env.session, map[string]any{
		"schema_version": 1, "document_id": id, "expected_version": 1, "markdown": "Version two.",
	}); isError {
		t.Fatalf("append = %s", text)
	}
	resume, _ := env.save(t, env.args(map[string]any{"title": "Resume"}))
	unknown := domain.NewID()

	invalid := func(field, message string) string {
		quotedField, _ := json.Marshal(field)
		quotedMessage, _ := json.Marshal(message)
		return `{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":` +
			string(quotedField) + `,"message":` + string(quotedMessage) + `}]}}`
	}
	for name, tt := range map[string]struct {
		args any
		want string
	}{
		"both targets": {map[string]any{
			"schema_version": 1, "title": "T", "document_id": id, "expected_version": 2, "base_document_id": id, "markdown": "Hi.",
		}, invalid("base_document_id", "Use document_id or base_document_id, not both")},
		"heading in markdown": {map[string]any{"schema_version": 1, "title": "T", "markdown": "Hello.\n\n# Heading"},
			invalid("markdown", "line 3: headings are not supported in cover letters")},
		"table in markdown": {map[string]any{"schema_version": 1, "title": "T", "markdown": "| A | B |\n| - | - |"},
			invalid("markdown", "line 1: tables are not supported in cover letters")},
		"YAML marker in markdown": {map[string]any{"schema_version": 1, "title": "T", "markdown": "---\nsender_name: |\n---\nBody."},
			invalid("markdown", "line 2: remove YAML block marker from 'sender_name' (use indented continuation lines for address fields)")},
		"resume document_id": {map[string]any{"schema_version": 1, "document_id": resume.Document.ID, "expected_version": 1, "markdown": "Hi."},
			invalid("document_id", "is not a cover letter")},
		"resume base_document_id": {map[string]any{"schema_version": 1, "base_document_id": resume.Document.ID, "title": "T", "markdown": "Hi."},
			invalid("base_document_id", "is not a cover letter")},
		"unknown document_id": {map[string]any{"schema_version": 1, "document_id": unknown, "expected_version": 1, "markdown": "Hi."},
			`{"error":{"code":"not_found","message":"Some IDs were not found","details":[{"field":"document_id","message":"` + unknown + ` not found"}]}}`},
		"stale expected_version": {map[string]any{"schema_version": 1, "document_id": id, "expected_version": 1, "markdown": "Hi."},
			`{"error":{"code":"conflict","message":"The document changed since you loaded it","details":[{"field":"expected_version","message":"document changed since you loaded it"}]}}`},
		"unknown field": {map[string]any{"schema_version": 1, "title": "T", "markdown": "Hi.", "bogus": 1},
			invalid("bogus", "Unknown field")},
		"schema version": {map[string]any{"schema_version": 2, "title": "T", "markdown": "Hi."},
			`{"error":{"code":"unsupported_schema_version","message":"This schema version is not supported","details":[{"field":"schema_version","message":"Supported versions: 1"}]}}`},
		"missing theme font": {map[string]any{"schema_version": 1, "title": "T", "markdown": "Hi.",
			"theme_overrides": map[string]any{"fonts": map[string]any{"body": "Garamond Custom"}}},
			invalid("theme_overrides.fonts.body", `font family "Garamond Custom" is not available`)},
		"reused key": {map[string]any{"schema_version": 1, "title": "Acme", "idempotency_key": "k", "markdown": "Different."},
			`{"error":{"code":"idempotency_key_reused","message":"This idempotency key was already used with a different request"}}`},
		"no arguments": {nil,
			invalid("schema_version", "is required")},
	} {
		before := documentCount(t, env)
		text, isError := env.readCover(t, env.session, tt.args)
		if !isError || text != tt.want {
			t.Errorf("%s: isError=%v\n got %s\nwant %s", name, isError, text, tt.want)
		}
		if after := documentCount(t, env); after != before {
			t.Errorf("%s wrote a document: %d -> %d", name, before, after)
		}
	}
	if head, err := env.store.DocumentByID(ctx, env.alice.ID, id); err != nil || head.Version != 2 {
		t.Errorf("refused calls changed the cover letter: %+v, %v", head, err)
	}

	// A key used by save_resume is refused by save_cover_letter, and the reverse.
	env.save(t, env.args(map[string]any{"title": "Resume First", "idempotency_key": "shared-across"}))
	text, isError := env.readCover(t, env.session, map[string]any{
		"schema_version": 1, "title": "Cover", "idempotency_key": "shared-across", "markdown": "Hi.",
	})
	if want := `{"error":{"code":"idempotency_key_reused","message":"This idempotency key was already used with a different request"}}`; !isError || text != want {
		t.Errorf("cross-tool key = %s, want %s", text, want)
	}
	if _, isError := env.readCover(t, env.session, map[string]any{
		"schema_version": 1, "title": "Cover", "idempotency_key": "cover-only", "markdown": "Hi.",
	}); isError {
		t.Fatal("cover save failed")
	}
	if text, isError := env.call(t, env.args(map[string]any{"title": "Resume", "idempotency_key": "cover-only"})); !isError ||
		text != `{"error":{"code":"idempotency_key_reused","message":"This idempotency key was already used with a different request"}}` {
		t.Errorf("reverse cross-tool key = %s (isError=%v)", text, isError)
	}
}

func documentCount(t *testing.T, env *saveToolEnv) int {
	t.Helper()
	list, err := env.app.ListDocuments(t.Context(), env.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	return len(list.Documents)
}

func TestSaveCoverLetterToolReadBackAndRender(t *testing.T) {
	env := newCoverLetterToolEnv(t)
	ctx := t.Context()
	env.save(t, env.args(map[string]any{"title": "Acme Resume"}))
	createText, isError := env.readCover(t, env.session, coverLetterArgs(t, "create.json"))
	if isError {
		t.Fatalf("create = %s", createText)
	}
	var created domain.SaveResumeResult
	if err := json.Unmarshal([]byte(createText), &created); err != nil {
		t.Fatal(err)
	}
	id := created.Document.ID
	reader := env.sessionFor(t, env.alice.ID, "read")

	// list_documents returns both kinds; the cover letter keeps its built-in template reference.
	listText, isError := env.read(t, reader, "list_documents", map[string]any{})
	if isError {
		t.Fatalf("list_documents = %s", listText)
	}
	var list domain.DocumentList
	if err := json.Unmarshal([]byte(listText), &list); err != nil {
		t.Fatal(err)
	}
	var foundCover, foundResume bool
	for _, doc := range list.Documents {
		switch doc.Kind {
		case domain.DocumentCoverLetter:
			foundCover = doc.ID == id && doc.Template.BuiltinKey != nil && *doc.Template.BuiltinKey == domain.BuiltinCoverLetterKey
		case domain.DocumentResume:
			foundResume = true
		}
	}
	if !foundCover || !foundResume || len(list.Documents) != 2 {
		t.Errorf("list = %s", listText)
	}

	// get_document returns the frozen cover-letter-content.v1 revision.
	viewText, isError := env.read(t, reader, "get_document", map[string]any{"document_id": id})
	if isError {
		t.Fatalf("get_document = %s", viewText)
	}
	var view domain.DocumentView
	if err := json.Unmarshal([]byte(viewText), &view); err != nil {
		t.Fatal(err)
	}
	var content domain.CoverLetterContent
	if err := json.Unmarshal(view.Revision.Content, &content); err != nil {
		t.Fatalf("get_document content = %s: %v", view.Revision.Content, err)
	}
	if view.Document.Kind != domain.DocumentCoverLetter || view.Document.Title != created.Document.Title ||
		view.Revision.Version != 1 || content.SchemaVersion != domain.CoverLetterSchemaVersion ||
		content.Document.Title != created.Document.Title || content.FrontMatter.SenderName != "Jordan Example" ||
		content.FrontMatter.RecipientName != "José García" || len(content.Blocks) == 0 {
		t.Errorf("view = %+v\ncontent = %+v", view, content)
	}

	// render_document compiles the cover letter into a stored PDF and embeds it when asked.
	res, err := reader.CallTool(ctx, &mcp.CallToolParams{Name: "render_document", Arguments: map[string]any{
		"document_id": id, "include_file": true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	renderText, isError := env.checkEnvelope(t, reader, "render_document", res)
	if isError {
		t.Fatalf("render_document = %s", renderText)
	}
	var rendered exported
	if err := json.Unmarshal([]byte(renderText), &rendered); err != nil {
		t.Fatal(err)
	}
	const wantPDF = "%PDF-1.7 call 1"
	if rendered.DocumentID != id || rendered.Version != 1 || rendered.Format != "pdf" ||
		rendered.Filename != "Acme-Corp-Senior-Data-Engineer-Cover-Letter.pdf" ||
		rendered.SizeBytes != len(wantPDF) || !strings.HasPrefix(rendered.DownloadURL, "http://app.test/dl/") ||
		len(rendered.SHA256) != 64 {
		t.Errorf("rendered = %+v", rendered)
	}
	if len(res.Content) != 2 {
		t.Fatalf("content blocks = %d, want text and embedded PDF", len(res.Content))
	}
	resource, ok := res.Content[1].(*mcp.EmbeddedResource)
	if !ok || resource.Resource.MIMEType != "application/pdf" || string(resource.Resource.Blob) != wantPDF {
		t.Errorf("embedded resource = %+v", res.Content[1])
	}
	download, err := env.app.Download(ctx, strings.TrimPrefix(rendered.DownloadURL, "http://app.test/dl/"))
	if err != nil || string(download.PDF) != wantPDF || download.Filename != rendered.Filename {
		t.Errorf("download = %+v, %v", download, err)
	}
	// A second render reuses the stored PDF.
	againText, isError := env.read(t, reader, "render_document", map[string]any{"document_id": id})
	if isError {
		t.Fatalf("second render = %s", againText)
	}
	var again exported
	if err := json.Unmarshal([]byte(againText), &again); err != nil {
		t.Fatal(err)
	}
	if again.SHA256 != rendered.SHA256 || env.renderer.calls != 1 {
		t.Errorf("second render = %+v, compiles = %d", again, env.renderer.calls)
	}

	// get_document rejects corrupt stored cover-letter content with internal_error.
	badID := domain.NewID()
	tmpl := created.Document.Template
	now := time.Now().UTC()
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateDocument(ctx, domain.Document{
			ID: badID, UserID: env.alice.ID, Kind: domain.DocumentCoverLetter, Title: "Corrupt Letter",
			TemplateID: tmpl.ID, TemplateVersion: tmpl.Version, ThemeOverridesJSON: "{}", Version: 1, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return tx.CreateDocumentRevision(ctx, domain.DocumentRevision{
			ID: domain.NewID(), DocumentID: badID, Version: 1,
			ContentJSON: `{"content_schema_version":1}`, ContentSchemaVersion: domain.CoverLetterSchemaVersion,
			TemplateID: tmpl.ID, TemplateVersion: tmpl.Version, ThemeSnapshotJSON: "{}",
			CreatedBy: domain.CreatedByAgent, CreatedAt: now,
		})
	}); err != nil {
		t.Fatal(err)
	}
	corruptText, isError := env.read(t, reader, "get_document", map[string]any{"document_id": badID})
	wantCorrupt := `{"error":{"code":"internal_error","message":"An unexpected error occurred"}}`
	if !isError || corruptText != wantCorrupt {
		t.Errorf("corrupt get_document = %s (isError=%v), want %s", corruptText, isError, wantCorrupt)
	}
}
