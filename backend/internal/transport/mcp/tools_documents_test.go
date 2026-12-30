package mcptransport_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

type saveToolEnv struct {
	*testMCPEnv
	session *mcp.ClientSession
	output  *jsonschema.Resolved
	token   string

	sectionID, entryID, highlightA, highlightB string
}

func newSaveToolEnv(t *testing.T) *saveToolEnv {
	t.Helper()
	return newSaveToolEnvWith(t, app.Options{})
}

func newSaveToolEnvWith(t *testing.T, appOpts app.Options) *saveToolEnv {
	t.Helper()
	ctx := t.Context()
	env := &saveToolEnv{testMCPEnv: newTestMCPEnvWith(t, appOpts)}
	env.activateBrowserFixtures(t)
	if _, err := env.app.SyncBuiltinTemplates(ctx, templates.Builtins()); err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.SaveProfileBasics(ctx, env.aliceSession, app.BasicsInput{Name: "Alice Example", Title: "Engineer"}); err != nil {
		t.Fatal(err)
	}
	profile, err := env.app.GetProfile(ctx, env.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range profile.Sections {
		if s.Slug == "work" {
			env.sectionID = s.ID
		}
	}
	entry, err := env.app.CreateProfileEntry(ctx, env.aliceSession, env.sectionID, json.RawMessage(
		`{"name":"Example Robotics","position":"Engineer","startDate":"2022-03","highlights":[{"text":"Cut runtime."},{"text":"Mentored two."}]}`), domain.DisplayFlags{})

	if err != nil {
		t.Fatal(err)
	}
	env.entryID = entry.ID
	highlights := entry.Data["highlights"].([]any)
	env.highlightA = highlights[0].(map[string]any)["id"].(string)
	env.highlightB = highlights[1].(map[string]any)["id"].(string)

	_, env.token, err = env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{Name: "Tailoring", Scopes: []string{"documents:write"}})
	if err != nil {
		t.Fatal(err)
	}
	env.session = connectMCPClient(t, env.handler, env.token)

	var schema jsonschema.Schema
	raw, err := json.Marshal(env.tool(t, env.session, "save_resume").OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if env.output, err = schema.Resolve(nil); err != nil {
		t.Fatalf("resolving the save_resume outputSchema: %v", err)
	}
	return env
}

func (e *saveToolEnv) tool(t *testing.T, session *mcp.ClientSession, name string) *mcp.Tool {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("%s is not listed: %+v", name, listed.Tools)
	return nil
}

func (e *saveToolEnv) args(extra map[string]any) map[string]any {
	args := map[string]any{
		"schema_version": 1,
		"content": map[string]any{"sections": []any{map[string]any{
			"section_id": e.sectionID,
			"entries":    []any{map[string]any{"entry_id": e.entryID}},
		}}},
	}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

// call runs save_resume and checks the envelope against the advertised outputSchema.
func (e *saveToolEnv) call(t *testing.T, args any) (string, bool) {
	t.Helper()
	res, err := e.session.CallTool(t.Context(), &mcp.CallToolParams{Name: "save_resume", Arguments: args})
	if err != nil {
		t.Fatalf("save_resume protocol error: %v", err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("content len = %d, want 1", len(res.Content))
	}
	text := res.Content[0].(*mcp.TextContent).Text
	var fromText any
	if err := json.Unmarshal([]byte(text), &fromText); err != nil {
		t.Fatalf("content text is not JSON: %v (%s)", err, text)
	}
	if err := e.output.Validate(fromText); err != nil {
		t.Fatalf("result does not match outputSchema: %v\n%s", err, text)
	}
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var fromStructured any
	if err := json.Unmarshal(structured, &fromStructured); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromStructured, fromText) {
		t.Fatalf("structuredContent = %v, want the text block %s", res.StructuredContent, text)
	}
	return text, res.IsError
}

func (e *saveToolEnv) save(t *testing.T, args any) (domain.SaveResumeResult, string) {
	t.Helper()
	text, isError := e.call(t, args)
	if isError {
		t.Fatalf("save_resume failed: %s", text)
	}
	var result domain.SaveResumeResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		t.Fatal(err)
	}
	return result, text
}

func TestSaveResumeToolSavesReplaysAndFreezes(t *testing.T) {
	env := newSaveToolEnv(t)
	ctx := t.Context()
	args := env.args(map[string]any{"title": "Acme", "idempotency_key": "acme-1", "jd_text": "SECRET JOB TEXT"})
	created, first := env.save(t, args)
	_, second := env.save(t, args)
	if first != second {
		t.Errorf("replay = %s\nwant %s", second, first)
	}
	if created.Outcome != "created" || created.Document.Version != 1 || created.Document.Template.BuiltinKey == nil {
		t.Errorf("created = %+v", created)
	}

	stored, err := env.store.DocumentRevision(ctx, env.alice.ID, created.Document.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Cut runtime.", "Mentored two.", "Example Robotics", `"title":"Acme"`} {
		if !strings.Contains(stored.ContentJSON, want) {
			t.Errorf("content is missing %q: %s", want, stored.ContentJSON)
		}
	}
	if strings.Contains(stored.ContentJSON, "SECRET JOB TEXT") {
		t.Error("the job description was frozen into the content")
	}

	// Editing and deleting profile rows never changes the saved revision.
	entry, err := env.app.UpdateProfileEntry(ctx, env.aliceSession, env.entryID, 1, json.RawMessage(
		`{"name":"Renamed","position":"Engineer","startDate":"2022-03"}`), domain.DisplayFlags{})

	if err != nil {
		t.Fatal(err)
	}
	if err := env.app.DeleteProfileEntry(ctx, env.aliceSession, entry.ID, entry.Version); err != nil {
		t.Fatal(err)
	}
	after, err := env.store.DocumentRevision(ctx, env.alice.ID, created.Document.ID, 1)
	if err != nil || after != stored {
		t.Errorf("revision changed after a profile edit: %+v, %v", after, err)
	}
	if _, replay := env.save(t, args); replay != first {
		t.Errorf("replay after the profile changed = %s", replay)
	}

	appended, _ := env.save(t, map[string]any{"schema_version": 1, "document_id": created.Document.ID, "expected_version": 1,
		"content": map[string]any{"sections": []any{}}})
	copied, _ := env.save(t, map[string]any{"schema_version": 1, "base_document_id": created.Document.ID, "title": "Globex",
		"content": map[string]any{"sections": []any{}}})
	if appended.Outcome != "appended" || appended.Document.Version != 2 || copied.Outcome != "copied" || copied.Document.ID == created.Document.ID {
		t.Errorf("appended = %+v\ncopied = %+v", appended, copied)
	}

	for _, leaked := range []string{"SECRET JOB TEXT", "Cut runtime.", "Alice Example", "Acme"} {
		if strings.Contains(env.logs.String(), leaked) {
			t.Errorf("logs contain %q", leaked)
		}
	}
}

func TestSaveResumeToolContractErrors(t *testing.T) {
	env := newSaveToolEnv(t)
	created, _ := env.save(t, env.args(map[string]any{"title": "Acme", "idempotency_key": "k"}))
	doc := created.Document.ID
	env.save(t, env.args(map[string]any{"document_id": doc, "expected_version": 1}))
	unknown := domain.NewID()

	withEntry := func(entry map[string]any) map[string]any {
		return env.args(map[string]any{"title": "T", "content": map[string]any{"sections": []any{
			map[string]any{"section_id": env.sectionID, "entries": []any{entry}},
		}}})
	}
	for name, tt := range map[string]struct {
		args any
		want string
	}{
		"both targets": {env.args(map[string]any{"document_id": doc, "expected_version": 2, "base_document_id": doc}),
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"base_document_id","message":"Use document_id or base_document_id, not both"}]}}`},
		"unknown highlight": {withEntry(map[string]any{"entry_id": env.entryID, "highlight_ids": []any{env.highlightB, unknown}}),
			`{"error":{"code":"not_found","message":"Some IDs were not found","details":[{"field":"content.sections[0].entries[0].highlight_ids[1]","message":"` + unknown + ` not found"}]}}`},
		"schema version": {env.args(map[string]any{"schema_version": 2, "title": "T"}),
			`{"error":{"code":"unsupported_schema_version","message":"This schema version is not supported","details":[{"field":"schema_version","message":"Supported versions: 1"}]}}`},
		"missing theme font": {env.args(map[string]any{"title": "T", "theme_overrides": map[string]any{"fonts": map[string]any{"body": "Garamond Custom"}}}),
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"theme_overrides.fonts.body","message":"font family \"Garamond Custom\" is not available"}]}}`},
		"stale version": {env.args(map[string]any{"document_id": doc, "expected_version": 1, "idempotency_key": "other"}),
			`{"error":{"code":"conflict","message":"The document changed since you loaded it","details":[{"field":"expected_version","message":"document changed since you loaded it"}]}}`},
		"reused key": {env.args(map[string]any{"title": "Different", "idempotency_key": "k"}),
			`{"error":{"code":"idempotency_key_reused","message":"This idempotency key was already used with a different request"}}`},
		"no arguments": {nil,
			`{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"schema_version","message":"is required"}]}}`},
	} {
		text, isError := env.call(t, tt.args)
		if !isError || text != tt.want {
			t.Errorf("%s: isError=%v\n got %s\nwant %s", name, isError, text, tt.want)
		}
	}

	// Only documents:write reaches the tool.
	_, profileToken, err := env.app.CreateAPIToken(t.Context(), env.alice.ID, app.CreateTokenInput{Name: "Profile", Scopes: []string{"profile:write"}})
	if err != nil {
		t.Fatal(err)
	}
	if body := postMCP(env.handler, profileToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_resume","arguments":{}}}`, nil).Body.String(); !strings.Contains(body, "forbidden") {
		t.Errorf("profile:write token = %s", body)
	}
	if _, err := env.store.DocumentRevision(t.Context(), env.alice.ID, doc, 3); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a refused call wrote revision 3: %v", err)
	}

	entry, err := env.app.CreateProfileEntry(t.Context(), env.aliceSession, env.sectionID, json.RawMessage(`{"name":"Gone","position":"Engineer","startDate":"2020"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.app.DeleteProfileEntry(t.Context(), env.aliceSession, entry.ID, entry.Version); err != nil {
		t.Fatal(err)
	}
	if text, _ := env.call(t, withEntry(map[string]any{"entry_id": entry.ID})); !strings.Contains(text, entry.ID+" not found") {
		t.Errorf("deleted entry = %s", text)
	}

	// Another member's document and IDs read the same as unknown ones.
	_, bobToken, err := env.app.CreateAPIToken(t.Context(), env.bob.ID, app.CreateTokenInput{Name: "Bob", Scopes: []string{"documents:write"}})
	if err != nil {
		t.Fatal(err)
	}
	env.session = connectMCPClient(t, env.handler, bobToken)
	text, _ := env.call(t, env.args(map[string]any{"title": "T", "base_document_id": doc}))
	if !strings.Contains(text, `"not_found"`) || !strings.Contains(text, "base_document_id") {
		t.Errorf("foreign base = %s", text)
	}
	text, _ = env.call(t, env.args(map[string]any{"document_id": doc, "expected_version": 2}))
	if !strings.Contains(text, `"not_found"`) || !strings.Contains(text, `"document_id"`) {
		t.Errorf("foreign append = %s", text)
	}
	text, _ = env.call(t, env.args(map[string]any{"title": "T"}))
	if !strings.Contains(text, `"not_found"`) || !strings.Contains(text, env.sectionID+" not found") || !strings.Contains(text, env.entryID+" not found") {
		t.Errorf("foreign references = %s", text)
	}
}

func TestSaveResumeToolOverrides(t *testing.T) {
	env := newSaveToolEnv(t)
	profile, err := env.app.GetProfile(t.Context(), env.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	var skills string
	for _, s := range profile.Sections {
		if s.Slug == "skills" {
			skills = s.ID
		}
	}
	skill, err := env.app.CreateProfileEntry(t.Context(), env.aliceSession, skills, json.RawMessage(`{"name":"Languages"}`), domain.DisplayFlags{})
	if err != nil {
		t.Fatal(err)
	}
	with := func(sectionID string, entry map[string]any) map[string]any {
		return env.args(map[string]any{"title": "T", "content": map[string]any{"sections": []any{
			map[string]any{"section_id": sectionID, "entries": []any{entry}},
		}}})
	}
	work := func(extra map[string]any) map[string]any {
		entry := map[string]any{"entry_id": env.entryID}
		maps.Copy(entry, extra)
		return with(env.sectionID, entry)
	}
	highlight := map[string]any{"id": env.highlightB, "text": "Mentored five."}

	created, _ := env.save(t, work(map[string]any{
		"display_style": "compact", "field_overrides": map[string]any{"position": "Staff Engineer"},
		"highlight_overrides": []any{highlight},
	}))
	stored, err := env.store.DocumentRevision(t.Context(), env.alice.ID, created.Document.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"position":"Staff Engineer"`, `"fields":{"position":"Engineer"}`, "Mentored five.", "Mentored two.", `"basics_version":1`, `"section_version":1`} {
		if !strings.Contains(stored.ContentJSON, want) {
			t.Errorf("content is missing %s: %s", want, stored.ContentJSON)
		}
	}

	// The stored bytes satisfy the content contract, including the overrides and source pairing.
	contract := readContractSchema(t, "resume-content.v1.schema.json")
	delete(contract, "$id") // a relative $id does not resolve
	raw, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	var content any
	if err := json.Unmarshal([]byte(stored.ContentJSON), &content); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(content); err != nil {
		t.Errorf("content does not match resume-content.v1: %v\n%s", err, stored.ContentJSON)
	}

	invalid := func(field, message string) string {
		quoted, _ := json.Marshal(field)
		return `{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":` + string(quoted) + `,"message":"` + message + `"}]}}`
	}
	const at = "content.sections[0].entries[0]."
	for name, tt := range map[string]struct {
		args any
		want string
	}{
		"display_style on a skill": {with(skills, map[string]any{"entry_id": skill.ID, "display_style": "full"}),
			invalid(at+"display_style", "is not allowed for this entry type")},
		"is_featured on work": {work(map[string]any{"is_featured": true}),
			invalid(at+"is_featured", "is not allowed for this entry type")},
		"empty required field": {work(map[string]any{"field_overrides": map[string]any{"position": ""}}),
			invalid(at+"field_overrides.position", "is required")},
		"unselected highlight": {work(map[string]any{"highlight_ids": []any{env.highlightA}, "highlight_overrides": []any{highlight}}),
			invalid(at+"highlight_overrides[0].id", "must be a selected highlight of this entry")},
		"duplicate highlight override": {work(map[string]any{"highlight_overrides": []any{highlight, highlight}}),
			invalid(at+"highlight_overrides[1].id", "repeats an earlier ID")},
		"theme margin out of range": {env.args(map[string]any{"title": "T", "theme_overrides": map[string]any{"page": map[string]any{"margins_mm": map[string]any{"top": 4}}}}),
			invalid("theme_overrides.page.margins_mm.top", "must be a number from 5 to 40")},
	} {
		if text, isError := env.call(t, tt.args); !isError || text != tt.want {
			t.Errorf("%s: isError=%v\n got %s\nwant %s", name, isError, text, tt.want)
		}
	}
	if strings.Contains(env.logs.String(), "Mentored five.") {
		t.Error("logs contain override text")
	}
}

func TestSaveResumeToolThemeOverrides(t *testing.T) {
	env := newSaveToolEnv(t)
	env.renderer.fonts = append(env.renderer.fonts, domain.FontFamily{Family: "Newsreader", Source: domain.FontBundled})

	read := func(id string, version int) (string, string, string) {
		t.Helper()
		view, err := env.app.GetDocumentWithTheme(t.Context(), env.alice.ID, id, version)
		if err != nil {
			t.Fatal(err)
		}
		var theme map[string]any
		if err := json.Unmarshal(view.Revision.Theme, &theme); err != nil {
			t.Fatal(err)
		}
		body := theme["fonts"].(map[string]any)["body"].(string)
		return string(view.Document.ThemeOverrides), string(view.Revision.ThemeOverrides), body
	}

	first := map[string]any{
		"fonts":  map[string]any{"body": "Newsreader"},
		"colors": map[string]any{"accent": "#1e3a5f"},
		"layout": map[string]any{"company_grouping": true},
	}
	createArgs := env.args(map[string]any{"title": "Acme", "idempotency_key": "theme-1", "theme_overrides": first})
	created, firstRaw := env.save(t, createArgs)
	doc := created.Document.ID

	const wantFirst = `{"fonts":{"body":"Newsreader"},"colors":{"accent":"#1e3a5f"},"layout":{"company_grouping":true}}`
	if head, rev, body := read(doc, 1); head != wantFirst || rev != wantFirst || body != "Newsreader" {
		t.Fatalf("create: head=%s rev=%s body=%s", head, rev, body)
	}

	// Omit on append keeps overrides.
	env.save(t, env.args(map[string]any{"document_id": doc, "expected_version": 1}))
	if head, rev, body := read(doc, 2); head != wantFirst || rev != wantFirst || body != "Newsreader" {
		t.Fatalf("append omit: head=%s rev=%s body=%s", head, rev, body)
	}

	// Omit on copy copies base overrides.
	copied, _ := env.save(t, env.args(map[string]any{"base_document_id": doc, "title": "Copy"}))
	if head, rev, body := read(copied.Document.ID, 1); head != wantFirst || rev != wantFirst || body != "Newsreader" {
		t.Fatalf("copy omit: head=%s rev=%s body=%s", head, rev, body)
	}

	// Replace on append replaces the whole object.
	second := map[string]any{"colors": map[string]any{"accent": "#224466"}}
	const wantSecond = `{"colors":{"accent":"#224466"}}`
	env.save(t, env.args(map[string]any{"document_id": doc, "expected_version": 2, "theme_overrides": second}))
	if head, rev, body := read(doc, 3); head != wantSecond || rev != wantSecond || body != "Source Sans 3" {
		t.Fatalf("append replace: head=%s rev=%s body=%s", head, rev, body)
	}

	// Empty object clears all overrides back to defaults.
	env.save(t, env.args(map[string]any{"document_id": doc, "expected_version": 3, "theme_overrides": map[string]any{}}))
	if head, rev, body := read(doc, 4); head != "{}" || rev != "{}" || body != "Source Sans 3" {
		t.Fatalf("append clear: head=%s rev=%s body=%s", head, rev, body)
	}

	// Remove the custom font: replay of createArgs still succeeds.
	env.renderer.fonts = env.renderer.fonts[:1]
	if replayed, isError := env.call(t, createArgs); isError || replayed != firstRaw {
		t.Fatalf("replay after font removal: isError=%v got=%s want=%s", isError, replayed, firstRaw)
	}

	// Copy from doc that still has Newsreader with a new key fails on theme.fonts.body.
	text, isError := env.call(t, env.args(map[string]any{"base_document_id": copied.Document.ID, "title": "Copy Fail"}))
	wantErr := `{"error":{"code":"invalid_input","message":"Some fields are not valid","details":[{"field":"theme.fonts.body","message":"font family \"Newsreader\" is not available"}]}}`
	if !isError || text != wantErr {
		t.Errorf("inherited missing font: isError=%v\n got %s\nwant %s", isError, text, wantErr)
	}
}

func TestSaveResumeToolConcurrentRetries(t *testing.T) {
	env := newSaveToolEnv(t)
	args, err := json.Marshal(env.args(map[string]any{"title": "Acme", "idempotency_key": "same"}))
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_resume","arguments":` + string(args) + `}}`
	// The same request with its keys in another order is equivalent; another title is not.
	reordered := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_resume","arguments":{"title":"Acme","idempotency_key":"same","schema_version":1,"content":{"sections":[{"entries":[{"entry_id":"` +
		env.entryID + `"}],"section_id":"` + env.sectionID + `"}]}}}}`
	different := strings.Replace(body, `"Acme"`, `"Globex"`, 1)
	bodies := []string{body, reordered, body, reordered, body, reordered, different, different}
	responses := make([]string, len(bodies))
	var wg sync.WaitGroup
	for i := range responses {
		wg.Go(func() { responses[i] = postMCP(env.handler, env.token, bodies[i], nil).Body.String() })
	}
	wg.Wait()

	// Whichever payload wins the key, its callers share one result and the others are refused.
	var saved []string
	for i, r := range responses {
		if strings.Contains(r, `"isError":true`) {
			if !strings.Contains(r, "idempotency_key_reused") {
				t.Fatalf("response %d = %s", i, r)
			}
			continue
		}
		saved = append(saved, r)
	}
	if len(saved) != 2 && len(saved) != 6 {
		t.Fatalf("saved %d of %d responses: %v", len(saved), len(responses), responses)
	}
	for _, r := range saved {
		if r != saved[0] || !strings.Contains(r, `"outcome":"created"`) {
			t.Fatalf("concurrent response = %s\nfirst = %s", r, saved[0])
		}
	}
	var answer struct {
		Result struct {
			StructuredContent domain.SaveResumeResult `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(saved[0]), &answer); err != nil {
		t.Fatal(err)
	}
	doc := answer.Result.StructuredContent.Document.ID
	if _, err := env.store.DocumentRevision(t.Context(), env.alice.ID, doc, 2); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("revision 2 of the replayed document: %v, want not found", err)
	}
}

func TestSaveResumeToolScopeAndRateLimit(t *testing.T) {
	env := newSaveToolEnv(t)
	_, readToken, err := env.app.CreateAPIToken(t.Context(), env.alice.ID, app.CreateTokenInput{Name: "Read", Scopes: []string{"read"}})
	if err != nil {
		t.Fatal(err)
	}
	reader := connectMCPClient(t, env.handler, readToken)
	listed, err := reader.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == "save_resume" {
			t.Error("a read token sees save_resume")
		}
	}
	res, err := reader.CallTool(t.Context(), &mcp.CallToolParams{Name: "save_resume", Arguments: env.args(map[string]any{"title": "T"})})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"forbidden"`) {
		t.Fatalf("read token call = %+v, %v", res, err)
	}

	for range app.DefaultWriteRate {
		env.call(t, map[string]any{})
	}
	text, _ := env.call(t, map[string]any{})
	if !strings.Contains(text, `"code":"rate_limited"`) || !strings.Contains(text, `"retry_after_s":`) {
		t.Errorf("call over the write rate = %s", text)
	}
}

func TestSaveResumeOutputSchemaMatchesTheContract(t *testing.T) {
	env := newSaveToolEnv(t)
	defs := readContractSchema(t, "save_resume.v1.outputs.schema.json")["$defs"].(map[string]any)
	wantDefs := map[string]any{}
	for _, name := range []string{"uuid", "timestamp", "template_ref", "document", "revision"} {
		wantDefs[name] = defs[name]
	}
	want := map[string]any{"type": "object", "$defs": wantDefs, "oneOf": []any{defs["save_resume_result"], defs["error"]}}

	raw, err := json.Marshal(env.tool(t, env.session, "save_resume").OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("outputSchema differs from the contract:\n%s", raw)
	}
}

func readContractSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../../../docs/contracts/schemas/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

// The advertised input schema must stay the contract file made self-contained (section 2.8).
func TestSaveResumeInputSchemaMatchesTheContract(t *testing.T) {
	env := newSaveToolEnv(t)
	want := readContractSchema(t, "save_resume.v1.input.schema.json")
	themeDefs := readContractSchema(t, "template-data.v1.theme.schema.json")["$defs"].(map[string]any)
	for _, name := range []string{"color", "margin", "family", "partial_theme"} {
		want["$defs"].(map[string]any)[name] = themeDefs[name]
	}
	want["properties"].(map[string]any)["theme_overrides"].(map[string]any)["$ref"] = "#/$defs/partial_theme"

	raw, err := json.Marshal(env.tool(t, env.session, "save_resume").InputSchema)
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
}
