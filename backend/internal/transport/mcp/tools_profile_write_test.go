package mcptransport_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	transporthttp "github.com/rnair86/chitragupta/backend/internal/transport/http"
)

const writeTool = "add_or_update_profile_entry"

// importSession connects userID with a "Profile import" token and returns its raw value too.
func (e *saveToolEnv) importSession(t *testing.T, userID string) (*mcp.ClientSession, string) {
	t.Helper()
	_, token, err := e.app.CreateAPIToken(t.Context(), userID, app.CreateTokenInput{
		Name: "Profile import", Scopes: []string{"read", "profile:write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return connectMCPClient(t, e.handler, token), token
}

func (e *saveToolEnv) sectionBySlug(t *testing.T, userID, slug string) domain.ProfileSection {
	t.Helper()
	profile, err := e.app.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(profile.Sections, func(s domain.ProfileSection) bool { return s.Slug == slug })
	if i < 0 {
		t.Fatalf("no %s section", slug)
	}
	return profile.Sections[i]
}

func (e *saveToolEnv) revisions(t *testing.T, userID string) []domain.ProfileRevisionSummary {
	t.Helper()
	revs, err := e.store.ListProfileRevisions(t.Context(), userID, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	return revs
}

func (e *saveToolEnv) created(t *testing.T, session *mcp.ClientSession, args any) domain.EntryWriteResult {
	t.Helper()
	text, isError := e.read(t, session, writeTool, args)
	if isError {
		t.Fatalf("%s failed: %s", writeTool, text)
	}
	var result domain.EntryWriteResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func createArgs(sectionID string, data map[string]any, extra map[string]any) map[string]any {
	args := map[string]any{"schema_version": 1, "section_id": sectionID, "data": data}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

func workEntry() map[string]any {
	return map[string]any{
		"name": "Example Analytics", "position": "Data Engineer", "startDate": "2020-01",
		"highlights": []any{map[string]any{"text": "First thing."}, map[string]any{"text": "Second thing."}},
	}
}

func TestAddProfileEntryCreates(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)

	// The env already holds one work entry, so this one sorts after it.
	got := env.created(t, session, createArgs(strings.ToUpper(env.sectionID), workEntry(), nil))
	if got.Entry.Version != 1 || got.Entry.Outcome != "created" || got.Entry.SectionID != env.sectionID || len(got.Entry.HighlightIDs) != 2 {
		t.Fatalf("result = %+v", got)
	}
	work := env.sectionBySlug(t, env.alice.ID, "work")
	stored := work.Entries[len(work.Entries)-1]
	if stored.ID != got.Entry.EntryID || stored.SortOrder != 1 || stored.DisplayStyle != "full" || stored.IsFeatured || stored.EntryType != domain.EntryTypeWork {
		t.Errorf("stored = %+v", stored)
	}
	for i, want := range []string{"First thing.", "Second thing."} {
		h := stored.Data["highlights"].([]any)[i].(map[string]any)
		if h["text"] != want || h["id"] != got.Entry.HighlightIDs[i] {
			t.Errorf("highlight %d = %v, want %q with id %s", i, h, want, got.Entry.HighlightIDs[i])
		}
	}

	compact := env.created(t, session, createArgs(env.sectionID, workEntry(), map[string]any{"display_style": "compact"}))
	entry, err := env.store.ProfileEntryByID(t.Context(), env.alice.ID, compact.Entry.EntryID)
	if err != nil || entry.DisplayStyle != "compact" || entry.SortOrder != 2 {
		t.Errorf("compact entry = %+v, %v", entry, err)
	}

	volunteer := env.sectionBySlug(t, env.alice.ID, "volunteer")
	helped := env.created(t, session, createArgs(volunteer.ID, map[string]any{"organization": "Example Shelter"},
		map[string]any{"display_style": "compact"}))
	entry, err = env.store.ProfileEntryByID(t.Context(), env.alice.ID, helped.Entry.EntryID)
	if err != nil || entry.DisplayStyle != "compact" {
		t.Errorf("volunteer entry = %+v, %v", entry, err)
	}

	skills := env.sectionBySlug(t, env.alice.ID, "skills")
	skill := env.created(t, session, createArgs(skills.ID, map[string]any{"name": "Go"}, map[string]any{"is_featured": true}))
	entry, err = env.store.ProfileEntryByID(t.Context(), env.alice.ID, skill.Entry.EntryID)
	if err != nil || !entry.IsFeatured || entry.SortOrder != 0 || skill.Entry.HighlightIDs == nil || len(skill.Entry.HighlightIDs) != 0 {
		t.Errorf("skill entry = %+v, result %+v, %v", entry, skill, err)
	}
	if logs := env.logs.String(); strings.Contains(logs, "Example Analytics") || strings.Contains(logs, "First thing.") {
		t.Errorf("profile text was logged: %s", logs)
	}
}

func TestAddProfileEntryRecordsAnAgentRevision(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	work := env.sectionBySlug(t, env.bob.ID, "work")

	got := env.created(t, session, createArgs(work.ID, workEntry(), nil))
	revs := env.revisions(t, env.bob.ID) // newest first
	if len(revs) != 2 {
		t.Fatalf("revisions = %+v, want the starting profile then the entry", revs)
	}
	agent, starting := revs[0], revs[1]
	if starting.ChangeSummary != "Starting profile" || starting.CreatedBy != "system" || starting.APITokenID != nil {
		t.Errorf("starting revision = %+v", starting)
	}
	if agent.CreatedBy != "agent" || agent.APITokenID == nil || agent.TokenName == nil || *agent.TokenName != "Profile import" || agent.ChangeSummary != "" {
		t.Errorf("agent revision = %+v", agent)
	}
	if got.Revision == nil || got.Revision.ID != agent.ID || got.Revision.Version != 2 {
		t.Errorf("result revision = %+v, want %s v2", got.Revision, agent.ID)
	}
}

func TestAddProfileEntryNeedsProfileWrite(t *testing.T) {
	env := newSaveToolEnv(t)
	args := createArgs(env.sectionID, workEntry(), nil)
	before := len(env.revisions(t, env.alice.ID))
	for name, scopes := range map[string][]string{"read-only": {"read"}, "tailoring": {"documents:write"}} {
		session := env.sessionFor(t, env.alice.ID, scopes...)
		if names := toolNames(t, session); slices.Contains(names, writeTool) {
			t.Errorf("%s token sees %s: %v", name, writeTool, names)
		}
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: writeTool, Arguments: args})
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"forbidden"`) {
			t.Errorf("%s call = %+v, %v", name, res, err)
		}
	}
	if after := len(env.revisions(t, env.alice.ID)); after != before {
		t.Errorf("revisions went from %d to %d", before, after)
	}
}

func TestAddProfileEntryRechecksTheTokenInTheWrite(t *testing.T) {
	env := newSaveToolEnv(t)
	ctx := t.Context()
	_, raw := env.importSession(t, env.bob.ID)
	auth, err := env.app.AuthenticateAPIToken(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	work := env.sectionBySlug(t, env.bob.ID, "work")
	if err := env.app.RevokeAPIToken(ctx, env.bob.ID, auth.Token.ID); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(createArgs(work.ID, workEntry(), nil))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := env.app.AddOrUpdateProfileEntry(ctx, auth, args); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("error = %v, want forbidden", err)
	}
	if entries := env.sectionBySlug(t, env.bob.ID, "work").Entries; len(entries) != 0 {
		t.Errorf("entries = %+v, want none", entries)
	}
	if revs := env.revisions(t, env.bob.ID); len(revs) != 0 {
		t.Errorf("revisions = %+v, want none", revs)
	}
}

func TestAddProfileEntryRejectsAndWritesNothing(t *testing.T) {
	env := newSaveToolEnv(t)
	ctx := t.Context()
	session, _ := env.importSession(t, env.alice.ID)
	skills := env.sectionBySlug(t, env.alice.ID, "skills")
	others := env.sectionBySlug(t, env.bob.ID, "work")

	deleted := env.sectionBySlug(t, env.alice.ID, "awards")
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		now := time.Now()
		deleted.DeletedAt = &now
		return tx.UpdateProfileSectionForRestore(ctx, deleted)
	}); err != nil {
		t.Fatal(err)
	}

	const unknown = "01960a3e-8000-7a00-8000-000000000999"
	work := env.sectionID
	with := func(key string, value any) map[string]any {
		args := createArgs(work, workEntry(), nil)
		args[key] = value
		return args
	}
	without := func(key string) map[string]any {
		args := createArgs(work, workEntry(), nil)
		delete(args, key)
		return args
	}
	data := func(key string, value any) map[string]any {
		entry := workEntry()
		entry[key] = value
		return createArgs(work, entry, nil)
	}

	before := len(env.revisions(t, env.alice.ID))
	for name, tc := range map[string]struct {
		args        map[string]any
		code, field string
	}{
		"unknown section":          {with("section_id", unknown), "not_found", "section_id"},
		"deleted section":          {with("section_id", deleted.ID), "not_found", "section_id"},
		"another member's section": {with("section_id", others.ID), "not_found", "section_id"},
		"no schema_version":        {without("schema_version"), "invalid_input", "schema_version"},
		"fractional version":       {with("schema_version", 1.5), "invalid_input", "schema_version"},
		"later version":            {with("schema_version", 2), "unsupported_schema_version", "schema_version"},
		"unknown key":              {with("extra", 1), "invalid_input", "extra"},
		"entry_id with section_id": {with("entry_id", unknown), "invalid_input", "section_id"},
		"bad idempotency key":      {with("idempotency_key", "a b"), "invalid_input", "idempotency_key"},
		"expected_version":         {with("expected_version", 1), "invalid_input", "expected_version"},
		"remove_highlight_ids":     {with("remove_highlight_ids", []any{}), "invalid_input", "remove_highlight_ids"},
		"no section_id":            {without("section_id"), "invalid_input", "section_id"},
		"bad section_id":           {with("section_id", "work"), "invalid_input", "section_id"},
		"no data":                  {without("data"), "invalid_input", "data"},
		"data is a list":           {with("data", []any{}), "invalid_input", "data"},
		"bad display_style":        {with("display_style", "tiny"), "invalid_input", "display_style"},
		"is_featured is text":      {with("is_featured", "yes"), "invalid_input", "is_featured"},
		"display_style on a skill": {createArgs(skills.ID, map[string]any{"name": "Go"}, map[string]any{"display_style": "full"}), "invalid_input", "display_style"},
		"is_featured on work":      {with("is_featured", false), "invalid_input", "is_featured"},
		"missing required field":   {data("position", ""), "invalid_input", "data.position"},
		"bad date":                 {data("startDate", "May 2024"), "invalid_input", "data.startDate"},
		"unknown data key":         {data("nickname", "x"), "unsupported_field", "data.nickname"},
		"empty list item": {
			createArgs(skills.ID, map[string]any{"name": "Go", "keywords": []any{"a", ""}}, nil),
			"invalid_input", "data.keywords[1]",
		},
		"highlight with an id": {
			data("highlights", []any{map[string]any{"id": unknown, "text": "x"}}),
			"invalid_input", "data.highlights[0].id",
		},
		"highlight with a null id": {
			data("highlights", []any{map[string]any{"text": "a"}, map[string]any{"id": nil, "text": "b"}}),
			"invalid_input", "data.highlights[1].id",
		},
		"highlight with an empty id": {
			data("highlights", []any{map[string]any{"text": "a"}, map[string]any{"id": "", "text": "b"}}),
			"invalid_input", "data.highlights[1].id",
		},
		"highlight with a blank id": {
			data("highlights", []any{map[string]any{"text": "a"}, map[string]any{"id": "  ", "text": "b"}}),
			"invalid_input", "data.highlights[1].id",
		},
		"empty highlight": {
			data("highlights", []any{map[string]any{"text": "a"}, map[string]any{"text": ""}}),
			"invalid_input", "data.highlights[1].text",
		},
	} {
		t.Run(name, func(t *testing.T) {
			text, isError := env.read(t, session, writeTool, tc.args)
			var body struct {
				Error struct {
					Code    string          `json:"code"`
					Details []domain.Detail `json:"details"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(text), &body); err != nil {
				t.Fatal(err)
			}
			if !isError || body.Error.Code != tc.code || len(body.Error.Details) != 1 ||
				body.Error.Details[0].Field != tc.field || body.Error.Details[0].Index != nil {
				t.Errorf("result = %s, want %s on %s", text, tc.code, tc.field)
			}
		})
	}
	if after := len(env.revisions(t, env.alice.ID)); after != before {
		t.Errorf("revisions went from %d to %d", before, after)
	}
	if entries := env.sectionBySlug(t, env.alice.ID, "work").Entries; len(entries) != 1 {
		t.Errorf("work entries = %d, want only the seeded one", len(entries))
	}
}

func TestAddProfileEntrySharesTheWriteRate(t *testing.T) {
	env := newSaveToolEnvWith(t, app.Options{WriteRate: 1})
	session, _ := env.importSession(t, env.alice.ID)
	env.created(t, session, createArgs(env.sectionID, workEntry(), nil))

	text, isError := env.read(t, session, writeTool, createArgs(env.sectionID, workEntry(), nil))
	if !isError || !strings.Contains(text, `"code":"rate_limited"`) || !strings.Contains(text, `"retry_after_s":`) {
		t.Errorf("call over the write rate = %s", text)
	}
	if text, _ := env.call(t, map[string]any{}); !strings.Contains(text, `"code":"rate_limited"`) {
		t.Errorf("save_resume did not draw on the same allowance: %s", text)
	}
}

func TestAddProfileEntryReplaysByIdempotencyKey(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	args := createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": "import-1"})

	first, isError := env.read(t, session, writeTool, args)
	if isError {
		t.Fatalf("first call = %s", first)
	}
	var created domain.EntryWriteResult
	if err := json.Unmarshal([]byte(first), &created); err != nil {
		t.Fatal(err)
	}
	// The profile moves on before the retry.
	env.created(t, session, updateArgs(created.Entry.EntryID, 1, map[string]any{
		"name": "Example Analytics", "position": "Lead", "startDate": "2020-01",
	}, nil))
	revisions := len(env.revisions(t, env.alice.ID))

	again, isError := env.read(t, session, writeTool, args)
	if isError || again != first {
		t.Errorf("replay = %s, want %s", again, first)
	}
	if got := len(env.revisions(t, env.alice.ID)); got != revisions {
		t.Errorf("the replay added a revision: %d, was %d", got, revisions)
	}
	if entries := env.sectionBySlug(t, env.alice.ID, "work").Entries; len(entries) != 2 {
		t.Errorf("work entries = %d, want the seeded one and the created one", len(entries))
	}

	other := createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": "import-1", "display_style": "compact"})
	if text, isError := env.read(t, session, writeTool, other); !isError || !strings.Contains(text, `"code":"idempotency_key_reused"`) {
		t.Errorf("another payload = %s", text)
	}
}

func TestFailedAddProfileEntryLeavesTheKeyFree(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	key := map[string]any{"idempotency_key": "k"}

	bad := createArgs(env.sectionID, map[string]any{"name": "Example Analytics"}, key)
	if text, isError := env.read(t, session, writeTool, bad); !isError || !strings.Contains(text, `"code":"invalid_input"`) {
		t.Fatalf("incomplete entry = %s", text)
	}
	env.created(t, session, createArgs(env.sectionID, workEntry(), key))
}

// Over HTTP a revoked token is refused at authentication, so this covers the recheck in the write.
func TestAddProfileEntryReplayRechecksTheToken(t *testing.T) {
	env := newSaveToolEnv(t)
	ctx := t.Context()
	_, raw := env.importSession(t, env.alice.ID)
	auth, err := env.app.AuthenticateAPIToken(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.app.AddOrUpdateProfileEntry(ctx, auth, args); err != nil {
		t.Fatal(err)
	}
	if err := env.app.RevokeAPIToken(ctx, env.alice.ID, auth.Token.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := env.app.AddOrUpdateProfileEntry(ctx, auth, args); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("replay with a revoked token = %v, want forbidden", err)
	}
}

// One token's key is shared by every write tool (profile-write.v1 section 4.3).
func TestProfileEntryAndSaveResumeShareKeys(t *testing.T) {
	env := newSaveToolEnv(t)
	session := env.sessionFor(t, env.alice.ID, "read", "profile:write", "documents:write")
	reused := func(tool string, args any) {
		t.Helper()
		if text, isError := env.read(t, session, tool, args); !isError || !strings.Contains(text, `"code":"idempotency_key_reused"`) {
			t.Errorf("%s = %s, want idempotency_key_reused", tool, text)
		}
	}
	entry := func(key string) map[string]any {
		return createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": key})
	}
	resume := func(key string) map[string]any {
		return map[string]any{
			"schema_version": 1, "title": "Acme", "idempotency_key": key,
			"content": map[string]any{"sections": []any{}},
		}
	}

	if text, isError := env.read(t, session, "save_resume", resume("resume-first")); isError {
		t.Fatalf("save_resume = %s", text)
	}
	reused(writeTool, entry("resume-first"))
	env.created(t, session, entry("entry-first"))
	reused("save_resume", resume("entry-first"))
}

func TestAddProfileEntryReplayIsRateLimited(t *testing.T) {
	env := newSaveToolEnvWith(t, app.Options{WriteRate: 2})
	session, _ := env.importSession(t, env.alice.ID)
	args := createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": "k"})
	env.created(t, session, args)
	env.created(t, session, args)

	if text, isError := env.read(t, session, writeTool, args); !isError || !strings.Contains(text, `"code":"rate_limited"`) {
		t.Errorf("replay over the write rate = %s", text)
	}
}

// Calls racing under one key write once, whichever payload wins (profile-write.v1 section 4.3).
func TestAddProfileEntryConcurrentSameKey(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)

	input := func(position string) json.RawMessage {
		return json.RawMessage(`{"schema_version":1,"idempotency_key":"race","section_id":"` + env.sectionID +
			`","data":{"name":"Example Analytics","position":"` + position + `","startDate":"2020-01"}}`)
	}
	reordered := json.RawMessage(`{"data":{"startDate":"2020-01","position":"Engineer","name":"Example Analytics"},"section_id":"` +
		env.sectionID + `","idempotency_key":"race","schema_version":1}`)
	calls := []json.RawMessage{
		input("Engineer"), reordered, input("Manager"), input("Engineer"),
		reordered, input("Manager"), input("Engineer"), reordered,
	}
	results := make([]*mcp.CallToolResult, len(calls))
	var wg sync.WaitGroup
	for i, args := range calls {
		wg.Go(func() {
			res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: writeTool, Arguments: args})
			if err != nil {
				t.Errorf("call %d: %v", i, err)
			}
			results[i] = res
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}

	manager := func(i int) bool { return strings.Contains(string(calls[i]), "Manager") }
	winners, answers := map[bool]bool{}, map[string]bool{}
	for i, res := range results {
		text, isError := env.checkEnvelope(t, session, writeTool, res)
		if isError {
			if !strings.Contains(text, `"code":"idempotency_key_reused"`) {
				t.Errorf("call %d = %s", i, text)
			}
			continue
		}
		winners[manager(i)], answers[text] = true, true
	}
	if len(winners) != 1 || len(answers) != 1 {
		t.Fatalf("%d payloads and %d distinct answers succeeded, want 1 of each", len(winners), len(answers))
	}
	for i, res := range results {
		if won := winners[manager(i)]; res.IsError == won {
			t.Errorf("call %d: error = %t, but its payload won = %t", i, res.IsError, won)
		}
	}
	if entries := env.sectionBySlug(t, env.alice.ID, "work").Entries; len(entries) != 2 {
		t.Errorf("work entries = %d, want the seeded one and one created", len(entries))
	}
	agent := 0
	for _, rev := range env.revisions(t, env.alice.ID) {
		if rev.CreatedBy == domain.CreatedByAgent {
			agent++
		}
	}
	if agent != 1 {
		t.Errorf("agent revisions = %d, want 1", agent)
	}
}

// The advertised input schema is profile-write.v1 section 7.1 apart from descriptions.
func TestAddProfileEntryInputSchemaMatchesTheContract(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	raw, err := json.Marshal(env.tool(t, session, writeTool).InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		AdditionalProperties bool           `json:"additionalProperties"`
		Required             []string       `json:"required"`
		Properties           map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(got.Properties))
	for k := range got.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := []string{"data", "display_style", "entry_id", "expected_version", "idempotency_key", "is_featured", "remove_highlight_ids", "schema_version", "section_id"}
	if got.AdditionalProperties || !slices.Equal(got.Required, []string{"schema_version", "data"}) || !slices.Equal(keys, want) {
		t.Errorf("inputSchema = %s", raw)
	}
}

func updateArgs(entryID string, version int, data map[string]any, extra map[string]any) map[string]any {
	args := map[string]any{"schema_version": 1, "entry_id": entryID, "expected_version": version, "data": data}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

// profile-write.v1 section 8.5.
func TestUpdateProfileEntryKeepsUnsentHighlights(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	work := env.sectionBySlug(t, env.bob.ID, "work")
	entry := workEntry()
	entry["employment_type"], entry["summary"] = "full_time", "Old summary."
	created := env.created(t, session, createArgs(work.ID, entry, nil)).Entry

	got := env.created(t, session, updateArgs(strings.ToUpper(created.EntryID), 1, map[string]any{
		"name": "Example Robotics", "position": "Senior Data Engineer", "startDate": "2022-03",
		"highlights": []any{map[string]any{"text": "Introduced schema checks on every load."}},
	}, nil))
	ids := got.Entry.HighlightIDs
	if got.Entry.EntryID != created.EntryID || got.Entry.SectionID != work.ID || got.Entry.Version != 2 ||
		got.Entry.Outcome != "updated" || len(ids) != 3 || !slices.Equal(ids[:2], created.HighlightIDs) {
		t.Fatalf("result = %+v", got.Entry)
	}
	stored, err := env.store.ProfileEntryByID(t.Context(), env.bob.ID, created.EntryID)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"employment_type", "summary"} {
		if v, present := stored.Data[key]; present {
			t.Errorf("%s = %v, want it cleared", key, v)
		}
	}
	latest := env.revisions(t, env.bob.ID)[0]
	if got.Revision == nil || got.Revision.ID != latest.ID || latest.CreatedBy != "agent" || latest.APITokenID == nil {
		t.Errorf("result revision = %+v, latest = %+v", got.Revision, latest)
	}
}

// The profile-write.v1 section 3.4 example table, through the tool.
func TestUpdateProfileEntryHighlightTable(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	// A, B and C are the stored highlights; D is a new one.
	type item struct{ name, text string }
	for name, tc := range map[string]struct {
		sent          []item
		removed, want []string
	}{
		"text update":   {sent: []item{{"B", "new text"}}, want: []string{"A", "new text", "C"}},
		"partial + new": {sent: []item{{"B", "B"}, {"", "D"}}, want: []string{"A", "B", "C", "D"}},
		"full reorder":  {sent: []item{{"C", "C"}, {"A", "A"}, {"B", "B"}}, want: []string{"C", "A", "B"}},
		"survivors + new": {
			sent: []item{{"C", "C"}, {"", "D"}, {"A", "A"}}, removed: []string{"B"}, want: []string{"C", "D", "A"},
		},
		"removal only": {removed: []string{"B"}, want: []string{"A", "C"}},
	} {
		t.Run(name, func(t *testing.T) {
			entry := workEntry()
			entry["highlights"] = []any{map[string]any{"text": "A"}, map[string]any{"text": "B"}, map[string]any{"text": "C"}}
			created := env.created(t, session, createArgs(env.sectionID, entry, nil)).Entry
			idOf := map[string]string{"A": created.HighlightIDs[0], "B": created.HighlightIDs[1], "C": created.HighlightIDs[2]}

			sent := []any{}
			for _, i := range tc.sent {
				h := map[string]any{"text": i.text}
				if i.name != "" {
					h["id"] = idOf[i.name]
				}
				sent = append(sent, h)
			}
			removed := []string{}
			for _, n := range tc.removed {
				removed = append(removed, idOf[n])
			}
			entry["highlights"] = sent
			got := env.created(t, session, updateArgs(created.EntryID, 1, entry, map[string]any{"remove_highlight_ids": removed})).Entry

			stored, err := env.store.ProfileEntryByID(t.Context(), env.alice.ID, created.EntryID)
			if err != nil {
				t.Fatal(err)
			}
			texts, ids := []string{}, []string{}
			for _, h := range stored.Data["highlights"].([]any) {
				texts = append(texts, h.(map[string]any)["text"].(string))
				ids = append(ids, h.(map[string]any)["id"].(string))
			}
			if !slices.Equal(texts, tc.want) || !slices.Equal(ids, got.HighlightIDs) {
				t.Errorf("texts = %v, want %v; ids = %v, result %v", texts, tc.want, ids, got.HighlightIDs)
			}
		})
	}
}

func TestUpdateProfileEntryFlagsAndUnchanged(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	skills := env.sectionBySlug(t, env.alice.ID, "skills")
	data := map[string]any{"name": "Go"}
	id := env.created(t, session, createArgs(skills.ID, data, nil)).Entry.EntryID
	before := len(env.revisions(t, env.alice.ID))

	equal := env.created(t, session, updateArgs(id, 1, data, nil))
	want := domain.EntryWriteResult{Entry: domain.EntryResult{
		EntryID: id, SectionID: skills.ID, Version: 1, Outcome: "unchanged", HighlightIDs: []string{},
	}}
	if !reflect.DeepEqual(equal, want) {
		t.Errorf("equal update = %+v", equal)
	}
	if after := len(env.revisions(t, env.alice.ID)); after != before {
		t.Errorf("revisions went from %d to %d", before, after)
	}

	got := env.created(t, session, updateArgs(id, 1, data, map[string]any{"is_featured": true}))
	stored, err := env.store.ProfileEntryByID(t.Context(), env.alice.ID, id)
	if err != nil || got.Entry.Outcome != "updated" || got.Entry.Version != 2 || got.Revision == nil || !stored.IsFeatured {
		t.Errorf("flag change = %+v, stored %+v, %v", got, stored, err)
	}

	volunteer := env.sectionBySlug(t, env.alice.ID, "volunteer")
	shelter := map[string]any{"organization": "Example Shelter"}
	vid := env.created(t, session, createArgs(volunteer.ID, shelter, nil)).Entry.EntryID
	env.created(t, session, updateArgs(vid, 1, shelter, map[string]any{"display_style": "compact"}))
	stored, err = env.store.ProfileEntryByID(t.Context(), env.alice.ID, vid)
	if err != nil || stored.DisplayStyle != "compact" || stored.Version != 2 {
		t.Errorf("volunteer = %+v, %v", stored, err)
	}
}

func TestUpdateProfileEntryRejectsAndWritesNothing(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	created := env.created(t, session, createArgs(env.sectionID, workEntry(), nil)).Entry
	bobsSession, _ := env.importSession(t, env.bob.ID)
	bobsWork := env.sectionBySlug(t, env.bob.ID, "work")
	bobs := env.created(t, bobsSession, createArgs(bobsWork.ID, workEntry(), nil)).Entry

	const unknown = "01960a3e-8000-7a00-8000-000000000999"
	id, first := created.EntryID, created.HighlightIDs[0]
	with := func(entryID string, version int, key string, value any) map[string]any {
		data := workEntry()
		delete(data, "highlights")
		args := updateArgs(entryID, version, data, nil)
		if key != "" {
			args[key] = value
		}
		return args
	}
	highlights := func(ids ...string) map[string]any {
		items := []any{}
		for _, h := range ids {
			items = append(items, map[string]any{"id": h, "text": "x"})
		}
		data := workEntry()
		data["highlights"] = items
		return updateArgs(id, 1, data, nil)
	}
	tooMany := func() map[string]any {
		items := []any{}
		for range 99 {
			items = append(items, map[string]any{"text": "x"})
		}
		data := workEntry()
		data["highlights"] = items
		return updateArgs(id, 1, data, nil)
	}

	entries := env.sectionBySlug(t, env.alice.ID, "work").Entries
	before := len(env.revisions(t, env.alice.ID))
	for name, tc := range map[string]struct {
		args   map[string]any
		code   string
		fields []string
	}{
		"unknown entry":          {with(unknown, 1, "", nil), "not_found", []string{"entry_id"}},
		"another member's entry": {with(bobs.EntryID, 1, "", nil), "not_found", []string{"entry_id"}},
		"unknown highlight":      {highlights(unknown), "not_found", []string{"data.highlights[0].id"}},
		"another entry's highlight": {
			with(id, 1, "remove_highlight_ids", []string{bobs.HighlightIDs[0]}), "not_found", []string{"remove_highlight_ids[0]"},
		},
		"repeated highlight": {highlights(first, first), "invalid_input", []string{"data.highlights[1].id"}},
		"sent and removed": {
			func() map[string]any {
				args := highlights(first)
				args["remove_highlight_ids"] = []string{first}
				return args
			}(), "invalid_input", []string{"data.highlights[0].id"},
		},
		"101 unknown": {
			func() map[string]any {
				ids := make([]string, 101)
				for i := range ids {
					ids[i] = domain.NewID()
				}
				return highlights(ids...)
			}(), "invalid_input", []string{"data.highlights"},
		},
		"compact highlight id": {highlights(strings.ReplaceAll(first, "-", "")), "invalid_input", []string{"data.highlights[0].id"}},
		"101 merged":           {tooMany(), "invalid_input", []string{"data.highlights"}},
		"stale version":        {with(id, 2, "", nil), "conflict", []string{"expected_version"}},
		"wrong flag":           {with(id, 1, "is_featured", true), "invalid_input", []string{"is_featured"}},
	} {
		t.Run(name, func(t *testing.T) {
			text, isError := env.read(t, session, writeTool, tc.args)
			var body struct {
				Error struct {
					Code    string          `json:"code"`
					Details []domain.Detail `json:"details"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(text), &body); err != nil {
				t.Fatal(err)
			}
			fields := []string{}
			for _, d := range body.Error.Details {
				fields = append(fields, d.Field)
			}
			if !isError || body.Error.Code != tc.code || !slices.Equal(fields, tc.fields) {
				t.Errorf("result = %s, want %s on %v", text, tc.code, tc.fields)
			}
		})
	}
	if after := len(env.revisions(t, env.alice.ID)); after != before {
		t.Errorf("revisions went from %d to %d", before, after)
	}
	if now := env.sectionBySlug(t, env.alice.ID, "work").Entries; !reflect.DeepEqual(now, entries) {
		t.Errorf("entries changed: %+v", now)
	}
}

const batchTool = "batch_upsert_profile_entries"

func batchArgs(extra map[string]any, items ...any) map[string]any {
	args := map[string]any{"schema_version": 1, "entries": append([]any{}, items...)}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

func newItem(sectionID string, data map[string]any) map[string]any {
	return map[string]any{"section_id": sectionID, "data": data}
}

func (e *saveToolEnv) batched(t *testing.T, session *mcp.ClientSession, args any) (domain.BatchWriteResult, string) {
	t.Helper()
	text, isError := e.read(t, session, batchTool, args)
	if isError {
		t.Fatalf("%s failed: %s", batchTool, text)
	}
	var result domain.BatchWriteResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		t.Fatal(err)
	}
	return result, text
}

func TestBatchUpsertCreatesAndUpdates(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	revisions := len(env.revisions(t, env.alice.ID))
	skills := env.sectionBySlug(t, env.alice.ID, "skills")
	args := batchArgs(map[string]any{"idempotency_key": "import-1"},
		newItem(skills.ID, map[string]any{"name": "Go"}),
		map[string]any{"entry_id": env.entryID, "expected_version": 1, "data": map[string]any{
			"name": "Example Robotics", "position": "Lead", "startDate": "2022-03",
		}},
		newItem(skills.ID, map[string]any{"name": "SQL"}),
	)

	got, first := env.batched(t, session, args)
	if len(got.Entries) != 3 || got.Revision == nil || !strings.Contains(first, `"sections":[]`) {
		t.Fatalf("result = %s", first)
	}
	if got.Entries[1].EntryID != env.entryID || got.Entries[1].Outcome != "updated" || got.Entries[1].Version != 2 || got.Entries[1].Index != 1 {
		t.Errorf("update result = %+v", got.Entries[1])
	}
	stored := env.sectionBySlug(t, env.alice.ID, "skills").Entries
	if len(stored) != 2 || stored[0].ID != got.Entries[0].EntryID || stored[1].ID != got.Entries[2].EntryID ||
		stored[0].SortOrder != 0 || stored[1].SortOrder != 1 {
		t.Errorf("skills = %+v", stored)
	}
	if n := len(env.revisions(t, env.alice.ID)); n != revisions+1 {
		t.Errorf("revisions = %d, want %d", n, revisions+1)
	}

	if _, again := env.batched(t, session, args); again != first {
		t.Errorf("replay = %s, want %s", again, first)
	}
	if n := len(env.revisions(t, env.alice.ID)); n != revisions+1 {
		t.Errorf("the replay added a revision: %d", n)
	}
	// The hash covers the tool name, so the single tool cannot reuse a batch key.
	text, isError := env.read(t, session, writeTool, createArgs(env.sectionID, workEntry(), map[string]any{"idempotency_key": "import-1"}))
	if !isError || !strings.Contains(text, `"code":"idempotency_key_reused"`) {
		t.Errorf("single tool with a batch key = %s", text)
	}
}

// profile-write.v1 section 8.2.
func TestBatchUpsertRejectsAndLeavesTheKeyFree(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	revisions := len(env.revisions(t, env.alice.ID))
	projects := env.sectionBySlug(t, env.alice.ID, "projects")
	key := map[string]any{"idempotency_key": "k"}
	good := newItem(env.sectionID, workEntry())

	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"bad date": {
			batchArgs(key, good, newItem(projects.ID, map[string]any{"name": "Pipelines", "startDate": "May 2024"})),
			`"details":[{"index":1,"field":"entries.data.startDate","message":"must be a date written YYYY, YYYY-MM or YYYY-MM-DD"}]`,
		},
		"empty":  {batchArgs(key), `"details":[{"field":"entries","message":"Send basics, sections or entries"}]`},
		"basics": {batchArgs(map[string]any{"basics": map[string]any{}}, good), `"field":"basics.expected_version","message":"is required"`},
		"ref":    {batchArgs(key, map[string]any{"section_ref": "talks", "data": map[string]any{}}), `"field":"entries.section_ref"`},
	} {
		if text, isError := env.read(t, session, batchTool, tc.args); !isError || !strings.Contains(text, `"code":"invalid_input"`) || !strings.Contains(text, tc.want) {
			t.Errorf("%s = %s, want %s", name, text, tc.want)
		}
	}
	if n := len(env.sectionBySlug(t, env.alice.ID, "work").Entries); n != 1 || len(env.revisions(t, env.alice.ID)) != revisions {
		t.Errorf("refused batches wrote: %d work entries, %d revisions", n, len(env.revisions(t, env.alice.ID)))
	}
	env.batched(t, session, batchArgs(key, good))
}

func TestBatchUpsertNeedsProfileWrite(t *testing.T) {
	env := newSaveToolEnv(t)
	if names := toolNames(t, env.session); slices.Contains(names, batchTool) {
		t.Errorf("tailoring token sees %v", names)
	}
	res, err := env.session.CallTool(t.Context(), &mcp.CallToolParams{Name: batchTool, Arguments: batchArgs(nil, newItem(env.sectionID, workEntry()))})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, `"forbidden"`) {
		t.Errorf("tailoring call = %+v, %v", res, err)
	}
	if n := len(env.sectionBySlug(t, env.alice.ID, "work").Entries); n != 1 {
		t.Errorf("work entries = %d, want 1", n)
	}
}

// contractJSON returns the first json block of profile-write.v1 that follows heading.
func contractJSON(t *testing.T, heading string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../../docs/contracts/profile-write.v1.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), heading)
	_, rest, opened := strings.Cut(rest, "```json\n")
	block, _, closed := strings.Cut(rest, "```")
	if !found || !opened || !closed {
		t.Fatalf("no json block after %q", heading)
	}
	return []byte(block)
}

func withoutDescriptions(v any) any {
	switch v := v.(type) {
	case map[string]any:
		delete(v, "description")
		for _, child := range v {
			withoutDescriptions(child)
		}
	case []any:
		for _, child := range v {
			withoutDescriptions(child)
		}
	}
	return v
}

// The advertised input schema is profile-write.v1 section 7.1, apart from descriptions.
func TestBatchUpsertInputSchemaMatchesTheContract(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	raw, err := json.Marshal(env.tool(t, session, batchTool).InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(contractJSON(t, "### 7.1 Input schemas"), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(withoutDescriptions(got), want) {
		t.Errorf("inputSchema = %s", raw)
	}
}

// wantSchemaValid fails unless the answer matches the tool's advertised output schema.
func (e *saveToolEnv) wantSchemaValid(t *testing.T, session *mcp.ClientSession, text string) {
	t.Helper()
	raw, err := json.Marshal(e.tool(t, session, batchTool).OutputSchema)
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
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(value); err != nil {
		t.Errorf("answer %s does not match the output schema: %v", text, err)
	}
}

func (e *saveToolEnv) sections(t *testing.T, userID string) []domain.ProfileSection {
	t.Helper()
	profile, err := e.app.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return profile.Sections
}

// profile-write.v1 section 8.1, sent as the contract writes it.
func TestBatchUpsertCreatesASectionWithItsEntry(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	revisions, sections := len(env.revisions(t, env.alice.ID)), len(env.sections(t, env.alice.ID))
	args := json.RawMessage(contractJSON(t, "### 8.1 "))

	got, first := env.batched(t, session, args)
	env.wantSchemaValid(t, session, first)
	section := env.sectionBySlug(t, env.alice.ID, "conference-talks")
	want := domain.SectionResult{Ref: "talks", SectionID: section.ID, Slug: "conference-talks", Version: 1, Outcome: "created"}
	if len(got.Sections) != 1 || got.Sections[0] != want {
		t.Errorf("sections = %+v, want %+v", got.Sections, want)
	}
	if len(env.sections(t, env.alice.ID)) != sections+1 || len(section.Entries) != 1 ||
		section.Entries[0].ID != got.Entries[0].EntryID || got.Entries[0].SectionID != section.ID {
		t.Errorf("section = %+v, result %s", section, first)
	}
	if n := len(env.revisions(t, env.alice.ID)); n != revisions+1 {
		t.Errorf("revisions = %d, want %d", n, revisions+1)
	}

	if _, again := env.batched(t, session, args); again != first {
		t.Errorf("replay = %s, want %s", again, first)
	}
	if len(env.sections(t, env.alice.ID)) != sections+1 || len(env.revisions(t, env.alice.ID)) != revisions+1 {
		t.Error("the replay wrote again")
	}
	if logs := env.logs.String(); strings.Contains(logs, "Conference Talks") || strings.Contains(logs, "Pipelines on a Budget") {
		t.Errorf("profile text was logged: %s", logs)
	}
}

// profile-write.v1 section 8.4, and the other refusals that involve sections.
func TestBatchUpsertSectionRefusalsWriteNothing(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	rename := func(id string, version int, title string) map[string]any {
		return map[string]any{"section_id": id, "expected_version": version, "title": title}
	}
	create := map[string]any{"ref": "talks", "title": "Talks"}
	batch := func(sections []any, entries ...any) map[string]any {
		return batchArgs(map[string]any{"sections": sections, "idempotency_key": "k"}, entries...)
	}
	byRef := func(ref string, data map[string]any) map[string]any {
		return map[string]any{"section_ref": ref, "data": data}
	}
	moved, _ := env.batched(t, session, batch([]any{rename(env.sectionID, 1, "Work History")}))
	if moved.Sections[0].Version != 2 || moved.Sections[0].Ref != "" || moved.Sections[0].Slug != "work" {
		t.Fatalf("rename = %+v", moved.Sections)
	}
	before, revisions := env.sections(t, env.alice.ID), len(env.revisions(t, env.alice.ID))
	failing := func(args map[string]any) map[string]any {
		args["idempotency_key"] = "refused"
		return args
	}

	stale := failing(batch([]any{rename(env.sectionID, 1, "Experience")}))
	text, isError := env.read(t, session, batchTool, stale)
	env.wantSchemaValid(t, session, text)
	var got, want any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(contractJSON(t, "### 8.4 "), &want); err != nil {
		t.Fatal(err)
	}
	if !isError || !reflect.DeepEqual(got, want.(map[string]any)["structuredContent"]) {
		t.Errorf("stale rename = %s", text)
	}

	for name, tc := range map[string]struct {
		args  map[string]any
		field string
	}{
		"undeclared ref": {batch([]any{create}, byRef("other", map[string]any{"title": "A"})), "entries.section_ref"},
		"duplicate ref":  {batch([]any{create, create}), "sections.ref"},
		"duplicate section": {
			batch([]any{rename(env.sectionID, 2, "A"), rename(env.sectionID, 2, "B")}), "sections.section_id",
		},
		"both ids":    {batch([]any{map[string]any{"section_id": env.sectionID, "ref": "a", "title": "A"}}), "sections.ref"},
		"neither id":  {batch([]any{map[string]any{"title": "A"}}), "sections.section_id"},
		"later entry": {batch([]any{create}, byRef("talks", map[string]any{"title": "A"}), byRef("talks", map[string]any{})), "entries.data.title"},
	} {
		text, isError := env.read(t, session, batchTool, failing(tc.args))
		if !isError || !strings.Contains(text, `"code":"invalid_input"`) || !strings.Contains(text, `"field":"`+tc.field+`"`) {
			t.Errorf("%s = %s, want invalid_input on %s", name, text, tc.field)
		}
	}
	if after := env.sections(t, env.alice.ID); !reflect.DeepEqual(after, before) || len(env.revisions(t, env.alice.ID)) != revisions {
		t.Errorf("refused batches wrote: %+v", after)
	}
}

func TestBatchUpsertAtTheSectionCap(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.alice.ID)
	for i := len(env.sections(t, env.alice.ID)); i < domain.MaxLiveSections; i++ {
		if _, err := env.app.CreateProfileSection(t.Context(), env.aliceSession, "Extra"); err != nil {
			t.Fatal(err)
		}
	}
	create := map[string]any{"schema_version": 1, "sections": []any{map[string]any{"ref": "a", "title": "One Too Many"}}}
	text, isError := env.read(t, session, batchTool, create)
	want := `"details":[{"index":0,"field":"sections.title","message":"a profile holds at most 50 sections"}]`
	if !isError || !strings.Contains(text, want) {
		t.Errorf("create = %s, want %s", text, want)
	}
	got, _ := env.batched(t, session, map[string]any{"schema_version": 1, "sections": []any{
		map[string]any{"section_id": env.sectionID, "expected_version": 1, "title": "Experience"},
	}})
	if got.Sections[0].Outcome != "updated" || len(env.sections(t, env.alice.ID)) != domain.MaxLiveSections {
		t.Errorf("rename at the cap = %+v", got.Sections)
	}
}

func basicsArgs(version int, variants ...any) map[string]any {
	return map[string]any{
		"expected_version": version, "name": "Jordan Example", "title": "Data Engineer", "email": "jordan@example.com", "phone": "",
		"location": map[string]any{"city": "Springfield"}, "links": []any{map[string]any{"label": "Portfolio", "url": "https://example.com/j"}},
		"summary_variants": append([]any{}, variants...), "custom": map[string]any{"monogram": "JE"},
	}
}

func variant(id, name string) map[string]any {
	v := map[string]any{"name": name, "summary": "Summary for " + name}
	if id != "" {
		v["id"] = id
	}
	return v
}

func basicsOnly(basics map[string]any) map[string]any {
	return map[string]any{"schema_version": 1, "basics": basics}
}

func (e *saveToolEnv) basics(t *testing.T, userID string) domain.ProfileBasics {
	t.Helper()
	profile, err := e.app.GetProfile(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return profile.Basics
}

func variantNames(b domain.ProfileBasics) []string {
	names := []string{}
	for _, v := range b.SummaryVariants {
		names = append(names, v.Name)
	}
	return names
}

func variantIDs(b domain.ProfileBasics) []string {
	ids := []string{}
	for _, v := range b.SummaryVariants {
		ids = append(ids, v.ID)
	}
	return ids
}

func TestBatchUpsertBasicsCreatesAndReportsUnchanged(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	work := env.sectionBySlug(t, env.bob.ID, "work")
	args := batchArgs(map[string]any{"basics": basicsArgs(0, variant("", "Default")), "idempotency_key": "import"}, newItem(work.ID, workEntry()))

	got, first := env.batched(t, session, args)
	env.wantSchemaValid(t, session, first)
	stored := env.basics(t, env.bob.ID)
	want := &domain.BasicsResult{Outcome: "created", Version: 1, SummaryVariantIDs: variantIDs(stored)}
	if !reflect.DeepEqual(got.Basics, want) || stored.Name != "Jordan Example" || stored.Version != 1 || len(stored.SummaryVariants) != 1 {
		t.Errorf("basics = %+v, stored %+v", got.Basics, stored)
	}
	// Basics and entries are one change: the starting profile, then this call.
	if revs := env.revisions(t, env.bob.ID); len(revs) != 2 || revs[0].CreatedBy != "agent" {
		t.Errorf("revisions = %+v", revs)
	}
	// A replay answers the first call's basics, although their version has moved on.
	if _, replay := env.batched(t, session, args); replay != first {
		t.Errorf("replay = %s, want %s", replay, first)
	}

	same := basicsOnly(basicsArgs(1, variant(stored.SummaryVariants[0].ID, "Default")))
	again, text := env.batched(t, session, same)
	env.wantSchemaValid(t, session, text)
	want = &domain.BasicsResult{Outcome: "unchanged", Version: 1, SummaryVariantIDs: variantIDs(stored)}
	if !reflect.DeepEqual(again.Basics, want) || again.Revision != nil || len(env.revisions(t, env.bob.ID)) != 2 {
		t.Errorf("unchanged = %s", text)
	}

	_, without := env.batched(t, session, batchArgs(nil, newItem(work.ID, workEntry())))
	if strings.Contains(without, `"basics"`) {
		t.Errorf("basics not sent, yet answered: %s", without)
	}
	if logs := env.logs.String(); strings.Contains(logs, "Jordan Example") || strings.Contains(logs, "Summary for") {
		t.Errorf("basics text was logged: %s", logs)
	}
}

func TestBatchUpsertBasicsMergesVariants(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	env.batched(t, session, basicsOnly(basicsArgs(0, variant("", "A"), variant("", "B"), variant("", "C"))))
	ids := variantIDs(env.basics(t, env.bob.ID))

	// A partial list keeps places and appends; links, location and custom are replaced.
	partial := basicsArgs(1, variant("", "D"), variant(strings.ToUpper(ids[1]), "B2"))
	partial["links"], partial["location"], partial["custom"] = []any{}, map[string]any{}, map[string]any{}
	got, _ := env.batched(t, session, basicsOnly(partial))
	stored := env.basics(t, env.bob.ID)
	if names := variantNames(stored); !slices.Equal(names, []string{"A", "B2", "C", "D"}) {
		t.Errorf("partial = %v", names)
	}
	if got.Basics.Outcome != "updated" || got.Basics.Version != 2 || !slices.Equal(got.Basics.SummaryVariantIDs, variantIDs(stored)) ||
		len(stored.Links) != 0 || stored.Location != (domain.Location{}) || len(stored.Custom) != 0 {
		t.Errorf("result = %+v, stored %+v", got.Basics, stored)
	}

	// Listing every current variant sets the order.
	ids = variantIDs(stored)
	env.batched(t, session, basicsOnly(basicsArgs(2,
		variant(ids[3], "D"), variant("", "E"), variant(ids[2], "C"), variant(ids[1], "B2"), variant(ids[0], "A"))))
	if names := variantNames(env.basics(t, env.bob.ID)); !slices.Equal(names, []string{"D", "E", "C", "B2", "A"}) {
		t.Errorf("complete = %v", names)
	}
}

func TestBatchUpsertBasicsRefusalsWriteNothing(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	work := env.sectionBySlug(t, env.bob.ID, "work")
	var twenty []any
	for range 20 {
		twenty = append(twenty, variant("", "V"))
	}
	env.batched(t, session, basicsOnly(basicsArgs(0, twenty...)))
	before, revisions := env.basics(t, env.bob.ID), len(env.revisions(t, env.bob.ID))
	id := before.SummaryVariants[0].ID
	unknown := domain.NewID()

	with := func(key string, value any) map[string]any {
		b := basicsArgs(1)
		b[key] = value
		return b
	}
	without := func(key string) map[string]any {
		b := basicsArgs(1)
		delete(b, key)
		return b
	}
	staleEntry := map[string]any{"section_id": unknown, "data": map[string]any{}}
	for name, tc := range map[string]struct {
		args map[string]any
		code string
		want string
	}{
		"21 merged": {basicsOnly(basicsArgs(1, variant("", "one more"))), "invalid_input",
			`"field":"basics.summary_variants","message":"must have at most 20 items"`},
		"unknown variant": {basicsOnly(basicsArgs(1, variant(id, "a"), variant(unknown, "b"))), "not_found",
			`"details":[{"field":"basics.summary_variants[1].id","message":"` + unknown + ` not found"}]`},
		"unknown variant and section, stale basics": {batchArgs(map[string]any{"basics": basicsArgs(9, variant(unknown, "b"))}, staleEntry), "not_found",
			`"field":"basics.summary_variants[0].id"`},
		"stale": {basicsOnly(basicsArgs(9)), "conflict",
			`"details":[{"field":"basics.expected_version","message":"basics changed since you loaded them"}]`},
		"stale basics and section": {map[string]any{"schema_version": 1, "basics": basicsArgs(0),
			"sections": []any{map[string]any{"section_id": work.ID, "expected_version": 9, "title": "T"}}}, "conflict",
			`"details":[{"field":"basics.expected_version","message":"basics changed since you loaded them"},{"index":0,"field":"sections.expected_version"`},
		"duplicate variant": {basicsOnly(basicsArgs(1, variant(id, "a"), variant(strings.ToUpper(id), "b"))), "invalid_input",
			`"field":"basics.summary_variants[1].id"`},
		"missing field":    {basicsOnly(without("phone")), "invalid_input", `"field":"basics.phone","message":"is required"`},
		"missing version":  {basicsOnly(without("expected_version")), "invalid_input", `"field":"basics.expected_version"`},
		"negative version": {basicsOnly(with("expected_version", -1)), "invalid_input", `"field":"basics.expected_version"`},
		"unknown key":      {basicsOnly(with("nickname", "x")), "invalid_input", `"field":"basics.nickname","message":"Unknown field"`},
		"not an object":    {map[string]any{"schema_version": 1, "basics": nil}, "invalid_input", `"field":"basics"`},
		"name type":        {basicsOnly(with("name", 1)), "invalid_input", `"field":"basics.name"`},
		"location type":    {basicsOnly(with("location", "here")), "invalid_input", `"field":"basics.location"`},
		"location key":     {basicsOnly(with("location", map[string]any{"planet": "x"})), "invalid_input", `"field":"basics.location.planet"`},
		"location value":   {basicsOnly(with("location", map[string]any{"city": 1})), "invalid_input", `"field":"basics.location.city"`},
		"links type":       {basicsOnly(with("links", "x")), "invalid_input", `"field":"basics.links"`},
		"link type":        {basicsOnly(with("links", []any{"x"})), "invalid_input", `"field":"basics.links[0]"`},
		"link key":         {basicsOnly(with("links", []any{map[string]any{"label": "a", "url": "https://example.com", "x": 1}})), "invalid_input", `"field":"basics.links[0].x"`},
		"link missing url": {basicsOnly(with("links", []any{map[string]any{"label": "a"}})), "invalid_input", `"field":"basics.links[0].url","message":"is required"`},
		"bad url": {basicsOnly(with("links", []any{map[string]any{"label": "a", "url": "https://example.com"}, map[string]any{"label": "b", "url": "ftp://x"}})),
			"invalid_input", `"field":"basics.links[1].url"`},
		"variant type":      {basicsOnly(with("summary_variants", []any{1})), "invalid_input", `"field":"basics.summary_variants[0]"`},
		"variant id":        {basicsOnly(basicsArgs(1, variant("nope", "a"))), "invalid_input", `"field":"basics.summary_variants[0].id"`},
		"variant id blank":  {basicsOnly(with("summary_variants", []any{map[string]any{"id": "", "name": "a", "summary": "s"}})), "invalid_input", `"field":"basics.summary_variants[0].id"`},
		"variant id spaces": {basicsOnly(with("summary_variants", []any{map[string]any{"id": " \t ", "name": "a", "summary": "s"}})), "invalid_input", `"field":"basics.summary_variants[0].id"`},
		"variant id padded": {basicsOnly(basicsArgs(1, variant(" "+id+" ", "a"))), "invalid_input", `"field":"basics.summary_variants[0].id"`},
		"variant summary":   {basicsOnly(with("summary_variants", []any{map[string]any{"name": "a"}})), "invalid_input", `"field":"basics.summary_variants[0].summary"`},
		"custom type":       {basicsOnly(with("custom", []any{})), "invalid_input", `"field":"basics.custom"`},
		"values before duplicates": {map[string]any{"schema_version": 1, "basics": with("email", "nope"),
			"sections": []any{map[string]any{"ref": "a", "title": "A"}, map[string]any{"ref": "a", "title": "B"}}}, "invalid_input",
			`"field":"basics.email"`},
	} {
		text, isError := env.read(t, session, batchTool, tc.args)
		env.wantSchemaValid(t, session, text)
		if !isError || !strings.Contains(text, `"code":"`+tc.code+`"`) || !strings.Contains(text, tc.want) {
			t.Errorf("%s = %s, want %s %s", name, text, tc.code, tc.want)
		}
	}
	if after := env.basics(t, env.bob.ID); !reflect.DeepEqual(after, before) || len(env.revisions(t, env.bob.ID)) != revisions {
		t.Errorf("refused batches wrote: %+v", after)
	}
}

// A failure after basics were applied rolls them back.
func TestBatchUpsertBasicsRollsBackWithAnEntry(t *testing.T) {
	env := newSaveToolEnv(t)
	session, _ := env.importSession(t, env.bob.ID)
	work := env.sectionBySlug(t, env.bob.ID, "work")
	args := batchArgs(map[string]any{"basics": basicsArgs(0)}, newItem(work.ID, map[string]any{}))
	if text, isError := env.read(t, session, batchTool, args); !isError || !strings.Contains(text, `"field":"entries.data.`) {
		t.Fatalf("result = %s", text)
	}
	if b := env.basics(t, env.bob.ID); b.Version != 0 || len(env.revisions(t, env.bob.ID)) != 0 {
		t.Errorf("basics = %+v", b)
	}
}

// undoEnv is one member using the whole server: MCP tools and browser routes on one address.
type undoEnv struct {
	*saveToolEnv
	userID  string
	base    string
	browser *http.Client
}

// newUndoEnv signs a member who has written nothing into the browser and makes env.session their
// import agent.
func newUndoEnv(t *testing.T) *undoEnv {
	t.Helper()
	ctx := t.Context()
	env := newSaveToolEnv(t)
	carol, password, err := env.app.CreateMemberWithTemporaryPassword(ctx, "carol", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		stored, err := tx.UserByID(ctx, carol.ID)
		if err != nil {
			return err
		}
		return tx.UpdateUserPassword(ctx, carol.ID, stored.PasswordHash, false)
	}); err != nil {
		t.Fatal(err)
	}
	_, token, err := env.app.CreateAPIToken(ctx, carol.ID, app.CreateTokenInput{
		Name: "Profile import", Scopes: []string{"read", "profile:write", "documents:write"},
	})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(nil)
	base := "http://" + server.Listener.Addr().String()
	baseURL, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = transporthttp.NewHandler(transporthttp.Config{
		BaseURL: baseURL, Version: "test", App: env.app, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ready: func(context.Context) (int, error) { return 1, nil },
	})
	server.Start()
	t.Cleanup(server.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	agent, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   base + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: token, base: server.Client().Transport}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	env.session = agent
	undo := &undoEnv{saveToolEnv: env, userID: carol.ID, base: base, browser: &http.Client{Jar: jar}}
	undo.route(t, http.MethodPost, "/auth/login", map[string]any{"username": "carol", "password": password}, http.StatusOK, nil)
	return undo
}

// route calls a browser route as the signed-in member and decodes the answer into out, if given.
func (e *undoEnv) route(t *testing.T, method, path string, body any, status int, out any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.base+"/api/v1"+path, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path != "/auth/login" {
		req.Header.Set("X-Chitragupta-Member", e.userID)
	}
	res, err := e.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("%s %s = %d %s, %v, want %d", method, path, res.StatusCode, answer, err, status)
	}
	if out != nil {
		if err := json.Unmarshal(answer, out); err != nil {
			t.Fatal(err)
		}
	}
}

// restoreTo restores revisionID as the history screen does and returns the new latest revision ID.
func (e *undoEnv) restoreTo(t *testing.T, revisionID string) string {
	t.Helper()
	var out struct {
		Restored bool `json:"restored"`
		Revision struct {
			ID string `json:"id"`
		} `json:"revision"`
	}
	e.route(t, http.MethodPost, "/profile/revisions/"+revisionID+"/restore",
		map[string]any{"current_revision_id": e.revisions(t, e.userID)[0].ID, "mode": "restore_only"}, http.StatusOK, &out)
	if !out.Restored {
		t.Fatal("restore changed nothing")
	}
	return out.Revision.ID
}

// snapshot is a revision's stored profile as the browser reads it, without the named section.
func (e *undoEnv) snapshot(t *testing.T, revisionID, without string) map[string]any {
	t.Helper()
	var out struct {
		Snapshot map[string]any `json:"snapshot"`
	}
	e.route(t, http.MethodGet, "/profile/revisions/"+revisionID, nil, http.StatusOK, &out)
	sections, ok := out.Snapshot["sections"].([]any)
	if !ok {
		t.Fatalf("snapshot = %v", out.Snapshot)
	}
	out.Snapshot["sections"] = slices.DeleteFunc(sections, func(s any) bool { return s.(map[string]any)["id"] == without })
	return out.Snapshot
}

type agentSection struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	IsHidden bool   `json:"is_hidden"`
	Entries  []struct {
		ID string `json:"id"`
	} `json:"entries"`
}

// agentSections is get_profile's section list by section ID.
func (e *undoEnv) agentSections(t *testing.T, args map[string]any) map[string]agentSection {
	t.Helper()
	text, isError := e.read(t, e.session, "get_profile", args)
	if isError {
		t.Fatal(text)
	}
	var profile struct {
		Sections []agentSection `json:"sections"`
	}
	if err := json.Unmarshal([]byte(text), &profile); err != nil {
		t.Fatal(err)
	}
	sections := map[string]agentSection{}
	for _, s := range profile.Sections {
		sections[s.ID] = s
	}
	return sections
}

// The Phase 9 exit: a one-call import is one revision, and restoring past it undoes it.
func TestRestoreUndoesABatchImport(t *testing.T) {
	env := newUndoEnv(t)
	work := env.sectionBySlug(t, env.userID, "work")
	skills := env.sectionBySlug(t, env.userID, "skills")
	talks := map[string]any{"ref": "talks", "title": "Conference Talks"}
	byRef := func(title string) map[string]any {
		return map[string]any{"section_ref": "talks", "data": map[string]any{"title": title}}
	}

	imported, _ := env.batched(t, env.session, batchArgs(
		map[string]any{"basics": basicsArgs(0, variant("", "Default")), "sections": []any{talks}},
		newItem(work.ID, workEntry()), newItem(skills.ID, map[string]any{"name": "Go"}),
		byRef("Pipelines on a Budget"), byRef("Testing Data Loads"),
	))

	revs := env.revisions(t, env.userID) // newest first
	if len(revs) != 2 || revs[1].ChangeSummary != "Starting profile" || revs[1].CreatedBy != "system" || revs[0].CreatedBy != "agent" {
		t.Fatalf("revisions = %+v, want the starting profile and one agent revision", revs)
	}
	saved, _ := env.save(t, map[string]any{"schema_version": 1, "title": "Imported", "content": map[string]any{"sections": []any{
		map[string]any{"section_id": work.ID, "entries": []any{map[string]any{"entry_id": imported.Entries[0].EntryID}}},
	}}})
	readDocument := func() (string, domain.DocumentRevision) {
		text, isError := env.read(t, env.session, "get_document", map[string]any{"document_id": saved.Document.ID})
		if isError {
			t.Fatal(text)
		}
		rev, err := env.store.DocumentRevision(t.Context(), env.userID, saved.Document.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		return text, rev
	}
	documentBefore, revisionBefore := readDocument()

	restored := env.restoreTo(t, revs[1].ID)

	section := imported.Sections[0].SectionID
	if got, want := env.snapshot(t, restored, section), env.snapshot(t, revs[1].ID, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("restored profile = %v, want the starting profile %v", got, want)
	}
	visible := env.agentSections(t, map[string]any{})
	if _, ok := visible[section]; ok {
		t.Error("get_profile lists the imported section without include_hidden")
	}
	for _, s := range visible {
		if len(s.Entries) != 0 {
			t.Errorf("section %s still has entries", s.Slug)
		}
	}
	hidden, ok := env.agentSections(t, map[string]any{"include_hidden": true})[section]
	if !ok || !hidden.IsHidden || hidden.Slug != "conference-talks" || len(hidden.Entries) != 0 {
		t.Errorf("imported section = %+v, want live, hidden and empty", hidden)
	}
	documentAfter, revisionAfter := readDocument()
	if documentAfter != documentBefore || !reflect.DeepEqual(revisionAfter, revisionBefore) {
		t.Errorf("saved document changed:\n%s\n%s", documentBefore, documentAfter)
	}

	again, _ := env.batched(t, env.session, batchArgs(map[string]any{"sections": []any{talks}}))
	if got := again.Sections[0]; got.Slug != "conference-talks-2" || got.SectionID == section {
		t.Errorf("repeat import section = %+v, want a new section with slug conference-talks-2", got)
	}
}

func TestRestoreReturnsADeletedSectionPastTheCap(t *testing.T) {
	env := newUndoEnv(t)
	type row struct {
		ID      string `json:"id"`
		Slug    string `json:"slug"`
		Version int    `json:"version"`
	}
	create := func(title string) row {
		var out row
		env.route(t, http.MethodPost, "/profile/sections", map[string]any{"title": title}, http.StatusCreated, &out)
		return out
	}
	original := create("Talks")
	var entry row
	env.route(t, http.MethodPost, "/profile/sections/"+original.ID+"/entries",
		map[string]any{"data": map[string]any{"title": "Pipelines on a Budget"}}, http.StatusCreated, &entry)
	for range domain.MaxLiveSections - len(env.sections(t, env.userID)) {
		create("Extra")
	}
	target := env.revisions(t, env.userID)[0].ID

	env.route(t, http.MethodDelete, "/profile/entries/"+entry.ID+"?expected_version=1", nil, http.StatusNoContent, nil)
	env.route(t, http.MethodDelete, "/profile/sections/"+original.ID+"?expected_version=1", nil, http.StatusNoContent, nil)
	replacement := create("Talks")
	if replacement.Slug != "talks-2" {
		t.Fatalf("replacement = %+v, want slug talks-2", replacement)
	}

	env.restoreTo(t, target)

	sections := env.sections(t, env.userID)
	if len(sections) != domain.MaxLiveSections+1 {
		t.Fatalf("live sections = %d, want %d", len(sections), domain.MaxLiveSections+1)
	}
	all := env.agentSections(t, map[string]any{"include_hidden": true})
	if s := all[original.ID]; s.Slug != "talks" || s.IsHidden || len(s.Entries) != 1 || s.Entries[0].ID != entry.ID {
		t.Errorf("original section = %+v, want its ID, slug and entry %s back", s, entry.ID)
	}
	if s := all[replacement.ID]; s.Slug != "talks-2" || !s.IsHidden || len(s.Entries) != 0 {
		t.Errorf("replacement section = %+v, want hidden and empty", s)
	}

	restored := env.sectionBySlug(t, env.userID, "talks")
	env.route(t, http.MethodPut, "/profile/sections/"+restored.ID,
		map[string]any{"expected_version": restored.Version, "title": "Renamed", "is_hidden": false}, http.StatusOK, nil)
	renamed, _ := env.batched(t, env.session, batchArgs(
		map[string]any{"sections": []any{map[string]any{"section_id": restored.ID, "expected_version": restored.Version + 1, "title": "Talks Given"}}},
		newItem(restored.ID, map[string]any{"title": "Still Writable"}),
	))
	if renamed.Sections[0].Outcome != "updated" || renamed.Entries[0].Outcome != "created" {
		t.Errorf("agent write past the cap = %+v", renamed)
	}

	sections = env.sections(t, env.userID)
	sections[0], sections[1] = sections[1], sections[0]
	order, moved := []string{}, []any{}
	for _, s := range sections {
		order = append(order, s.ID)
		moved = append(moved, map[string]any{"id": s.ID, "expected_version": s.Version})
	}
	env.route(t, http.MethodPut, "/profile/section-order", map[string]any{"order": order, "moved": moved}, http.StatusOK, nil)
	if got := env.sections(t, env.userID); got[0].ID != order[0] || got[1].ID != order[1] {
		t.Error("the reorder was not stored")
	}

	env.route(t, http.MethodPost, "/profile/sections", map[string]any{"title": "One Too Many"}, http.StatusBadRequest, nil)
	text, isError := env.read(t, env.session, batchTool,
		batchArgs(map[string]any{"sections": []any{map[string]any{"ref": "a", "title": "One Too Many"}}}))
	if !isError || !strings.Contains(text, "a profile holds at most 50 sections") {
		t.Errorf("agent create past the cap = %s", text)
	}
}
