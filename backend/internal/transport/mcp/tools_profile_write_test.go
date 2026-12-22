package mcptransport_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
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
		"update":                   {with("entry_id", unknown), "unsupported_field", "entry_id"},
		"idempotency key":          {with("idempotency_key", "a"), "unsupported_field", "idempotency_key"},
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
