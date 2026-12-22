package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// newWriteEnv is newSaveEnv with a token that may write the profile.
func newWriteEnv(t *testing.T, opts Options) *saveEnv {
	t.Helper()
	env := newSaveEnv(t, opts)
	env.auth.Token.Scopes = []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite}
	env.store.apiTokens[env.auth.Token.ID] = env.auth.Token
	return env
}

func entryInput(sectionID, data string) string {
	return `{"schema_version":1,"section_id":"` + sectionID + `","data":` + data + `}`
}

const newWorkData = `{"name":"Example Analytics","position":"Data Engineer","startDate":"2020-01","highlights":[{"text":"First."},{"text":"Second."}]}`

func (e *saveEnv) addEntry(input string) (domain.EntryWriteResult, error) {
	e.t.Helper()
	raw, err := e.app.AddOrUpdateProfileEntry(e.t.Context(), e.auth, []byte(input))
	if err != nil {
		return domain.EntryWriteResult{}, err
	}
	var result domain.EntryWriteResult
	if err := json.Unmarshal(raw, &result); err != nil {
		e.t.Fatalf("result %s: %v", raw, err)
	}
	return result, nil
}

// wantNoEntry fails unless the profile still holds only the seeded entry and revision.
func (e *saveEnv) wantNoEntry() {
	e.t.Helper()
	if len(e.store.profileEntries) != 1 || len(e.store.profileRevisions) != 1 {
		e.t.Errorf("a refused write stored rows: %d entries, %d revisions", len(e.store.profileEntries), len(e.store.profileRevisions))
	}
}

func TestAddProfileEntryWritesTheEntryAndAnAgentRevision(t *testing.T) {
	env := newWriteEnv(t, Options{})
	result, err := env.addEntry(entryInput(workSectionID, newWorkData))
	if err != nil {
		t.Fatal(err)
	}
	entry := env.store.profileEntries[result.Entry.EntryID]
	if result.Entry.Outcome != "created" || result.Entry.Version != 1 || result.Entry.SectionID != workSectionID ||
		len(result.Entry.HighlightIDs) != 2 || entry.DisplayStyle != "full" || entry.IsFeatured || entry.SortOrder != 1 {
		t.Errorf("result = %+v, entry = %+v", result, entry)
	}
	if result.Revision == nil || result.Revision.Version != 2 {
		t.Fatalf("revision = %+v, want v2", result.Revision)
	}
	rev := env.store.profileRevisions[result.Revision.ID]
	if rev.CreatedBy != domain.CreatedByAgent || rev.APITokenID == nil || *rev.APITokenID != env.auth.Token.ID || rev.ChangeSummary != "" {
		t.Errorf("stored revision = %+v", rev)
	}
}

func TestAddProfileEntryRechecksTheToken(t *testing.T) {
	for name, change := range map[string]func(env *saveEnv){
		"revoked": func(env *saveEnv) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.RevokedAt = &env.now
			env.store.apiTokens[token.ID] = token
		},
		"expired": func(env *saveEnv) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.ExpiresAt = &env.now
			env.store.apiTokens[token.ID] = token
		},
		"scope missing": func(env *saveEnv) {
			token := env.store.apiTokens[env.auth.Token.ID]
			token.Scopes = []domain.TokenScope{domain.ScopeRead}
			env.store.apiTokens[token.ID] = token
		},
		"owner disabled": func(env *saveEnv) {
			user := env.store.users[env.auth.User.ID]
			user.DisabledAt = &env.now
			env.store.users[user.ID] = user
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newWriteEnv(t, Options{})
			change(env)
			if _, err := env.addEntry(entryInput(workSectionID, newWorkData)); !errors.Is(err, domain.ErrForbidden) {
				t.Errorf("write = %v, want ErrForbidden", err)
			}
			env.wantNoEntry()
		})
	}
}

func TestAddProfileEntryRejectsAndWritesNothing(t *testing.T) {
	const otherID = "01960a3e-8000-7a00-8000-000000000999"
	for name, tc := range map[string]struct {
		change      func(env *saveEnv)
		input       string
		code, field string
	}{
		"unknown section": {input: entryInput(otherID, newWorkData), code: "not_found", field: "section_id"},
		"another member's section": {
			change: func(env *saveEnv) {
				section := env.store.profileSections[workSectionID]
				section.UserID = domain.NewID()
				env.store.profileSections[workSectionID] = section
			},
			input: entryInput(workSectionID, newWorkData), code: "not_found", field: "section_id",
		},
		"parse failure": {input: `[]`, code: "invalid_input"},
		// A create resolves its section before it looks at highlight ids.
		"unknown section before repeated highlight ids": {
			input: entryInput(otherID, `{"highlights":[{"id":"`+otherID+`","text":"a"},{"id":"`+otherID+`","text":"b"}]}`),
			code:  "not_found", field: "section_id",
		},
		"bad field": {input: entryInput(workSectionID, `{"name":"A"}`), code: "invalid_input", field: "data.position"},
		"display style on a skill": {
			change: func(env *saveEnv) {
				section := env.store.profileSections[workSectionID]
				section.EntryType = domain.EntryTypeSkill
				env.store.profileSections[workSectionID] = section
			},
			input: `{"schema_version":1,"section_id":"` + workSectionID + `","data":{"name":"Go"},"display_style":"full"}`,
			code:  "invalid_input", field: "display_style",
		},
		"featured work": {
			input: `{"schema_version":1,"section_id":"` + workSectionID + `","data":` + newWorkData + `,"is_featured":true}`,
			code:  "invalid_input", field: "is_featured",
		},
		"highlight with a null id": {
			input: entryInput(workSectionID, `{"name":"A","position":"B","startDate":"2020","highlights":[{"text":"a"},{"id":null,"text":"b"}]}`),
			code:  "invalid_input", field: "data.highlights[1].id",
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newWriteEnv(t, Options{})
			if tc.change != nil {
				tc.change(env)
			}
			entries := maps.Clone(env.store.profileEntries)
			_, err := env.addEntry(tc.input)
			var coded *domain.Error
			if !errors.As(err, &coded) || coded.Code != tc.code {
				t.Fatalf("write = %v, want %s", err, tc.code)
			}
			if tc.field != "" && (len(coded.Details) != 1 || coded.Details[0].Field != tc.field || coded.Details[0].Index != nil) {
				t.Errorf("details = %+v, want one on %s", coded.Details, tc.field)
			}
			if len(env.store.profileEntries) != len(entries) || len(env.store.profileRevisions) != 1 {
				t.Errorf("a refused write stored rows: %d entries, %d revisions", len(env.store.profileEntries), len(env.store.profileRevisions))
			}
		})
	}
}

func TestAddProfileEntryRollsBackOnStorageFailures(t *testing.T) {
	boom := errors.New("disk full")
	for name, fail := range map[string]func(store *fakeStore){
		"reading the latest revision": func(store *fakeStore) { store.failRevisionRead = boom },
		"reading the section":         func(store *fakeStore) { store.failSectionRead = boom },
		"appending the revision":      func(store *fakeStore) { store.failRevisionCreate = boom },
	} {
		t.Run(name, func(t *testing.T) {
			env := newWriteEnv(t, Options{})
			fail(env.store)
			if _, err := env.addEntry(entryInput(workSectionID, newWorkData)); !errors.Is(err, boom) {
				t.Errorf("write = %v, want the storage error", err)
			}
			env.wantNoEntry()
		})
	}
}

func TestAddProfileEntryRateLimit(t *testing.T) {
	env := newWriteEnv(t, Options{WriteRate: 1})
	if _, err := env.addEntry(entryInput(workSectionID, newWorkData)); err != nil {
		t.Fatal(err)
	}
	// The refusal comes before the input is read.
	_, err := env.addEntry(`[]`)
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != "rate_limited" || len(coded.Details) != 1 || coded.Details[0].RetryAfterS == nil {
		t.Errorf("write over the rate = %v", err)
	}
}

func updateInput(entryID string, version int, data, extra string) string {
	return `{"schema_version":1,"entry_id":"` + entryID + `","expected_version":` + strconv.Itoa(version) + `,"data":` + data + extra + `}`
}

// newWrittenEntry adds a work entry with two highlights and returns its result.
func newWrittenEntry(t *testing.T, env *saveEnv) domain.EntryResult {
	t.Helper()
	created, err := env.addEntry(entryInput(workSectionID, newWorkData))
	if err != nil {
		t.Fatal(err)
	}
	return created.Entry
}

const keptWorkData = `{"name":"Example Analytics","position":"Data Engineer","startDate":"2020-01"}`

func TestUpdateProfileEntryKeepsHighlightsAndClearsFields(t *testing.T) {
	env := newWriteEnv(t, Options{})
	created, err := env.addEntry(entryInput(workSectionID, strings.Replace(newWorkData, "{", `{"summary":"To be cleared.",`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	entry := created.Entry
	first, second := entry.HighlightIDs[0], entry.HighlightIDs[1]

	result, err := env.addEntry(updateInput(entry.EntryID, 1,
		`{"name":"Example Robotics","position":"Lead","startDate":"2021","highlights":[{"id":"`+strings.ToUpper(second)+`","text":"Changed."},{"text":"Third."}]}`,
		`,"display_style":"compact"`))
	if err != nil {
		t.Fatal(err)
	}
	stored := env.store.profileEntries[entry.EntryID]
	ids := result.Entry.HighlightIDs
	if result.Entry.Outcome != "updated" || result.Entry.Version != 2 || len(ids) != 3 || ids[0] != first || ids[1] != second || ids[2] == "" {
		t.Errorf("result = %+v", result.Entry)
	}
	if _, present := stored.Data["summary"]; present || stored.Data["name"] != "Example Robotics" || stored.DisplayStyle != "compact" || stored.Version != 2 {
		t.Errorf("stored = %+v", stored)
	}
	want := []any{
		map[string]any{"id": first, "text": "First."},
		map[string]any{"id": second, "text": "Changed."},
		map[string]any{"id": ids[2], "text": "Third."},
	}
	if !reflect.DeepEqual(stored.Data["highlights"], want) {
		t.Errorf("highlights = %v, want %v", stored.Data["highlights"], want)
	}
	if result.Revision == nil || env.store.profileRevisions[result.Revision.ID].CreatedBy != domain.CreatedByAgent {
		t.Errorf("revision = %+v", result.Revision)
	}
}

func TestUpdateProfileEntryRemovesEveryHighlight(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	result, err := env.addEntry(updateInput(entry.EntryID, 1, keptWorkData,
		`,"remove_highlight_ids":["`+entry.HighlightIDs[0]+`","`+entry.HighlightIDs[1]+`"]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, present := env.store.profileEntries[entry.EntryID].Data["highlights"]; present ||
		result.Entry.HighlightIDs == nil || len(result.Entry.HighlightIDs) != 0 {
		t.Errorf("result = %+v, data = %v", result.Entry, env.store.profileEntries[entry.EntryID].Data)
	}
}

func TestUpdateProfileEntryKeepsAnOmittedFeaturedFlag(t *testing.T) {
	env := newWriteEnv(t, Options{})
	section := env.store.profileSections[workSectionID]
	section.EntryType = domain.EntryTypeSkill
	env.store.profileSections[workSectionID] = section
	created, err := env.addEntry(entryInput(workSectionID, `{"name":"Go"}`))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Entry.EntryID
	if _, err := env.addEntry(updateInput(id, 1, `{"name":"Go"}`, `,"is_featured":true`)); err != nil {
		t.Fatal(err)
	}
	got, err := env.addEntry(updateInput(id, 2, `{"name":"Go"}`, ""))
	if err != nil || got.Entry.Outcome != "unchanged" || got.Entry.Version != 2 || !env.store.profileEntries[id].IsFeatured {
		t.Errorf("omitted flag = %+v, stored %+v, %v", got.Entry, env.store.profileEntries[id], err)
	}
}

// Omitted flags are kept, an equal update writes nothing, and a flag-only change is a change.
func TestUpdateProfileEntryOutcomeFollowsStoredValues(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	before := env.store.profileEntries[entry.EntryID]
	revisions := len(env.store.profileRevisions)

	equal, err := env.addEntry(updateInput(entry.EntryID, 1, keptWorkData, ""))
	if err != nil {
		t.Fatal(err)
	}
	if equal.Entry.Outcome != "unchanged" || equal.Entry.Version != 1 || equal.Revision != nil || len(equal.Entry.HighlightIDs) != 2 {
		t.Errorf("equal update = %+v", equal)
	}
	if !reflect.DeepEqual(env.store.profileEntries[entry.EntryID], before) || len(env.store.profileRevisions) != revisions {
		t.Errorf("an equal update wrote rows: %+v", env.store.profileEntries[entry.EntryID])
	}

	flagged, err := env.addEntry(updateInput(entry.EntryID, 1, keptWorkData, `,"display_style":"compact"`))
	if err != nil {
		t.Fatal(err)
	}
	if flagged.Entry.Outcome != "updated" || flagged.Entry.Version != 2 || flagged.Revision == nil {
		t.Errorf("flag change = %+v", flagged)
	}
	kept, err := env.addEntry(updateInput(entry.EntryID, 2, keptWorkData, ""))
	if err != nil || kept.Entry.Outcome != "unchanged" || env.store.profileEntries[entry.EntryID].DisplayStyle != "compact" {
		t.Errorf("omitted flag = %+v, %v", kept, err)
	}
}

// An empty highlight list keeps what is stored, while omitted custom data is cleared like any field.
func TestUpdateProfileEntryEmptyHighlightsAndOmittedCustom(t *testing.T) {
	env := newWriteEnv(t, Options{})
	created, err := env.addEntry(entryInput(workSectionID, strings.Replace(newWorkData, "{", `{"custom":{"team":"A"},`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	result, err := env.addEntry(updateInput(created.Entry.EntryID, 1,
		`{"name":"Example Analytics","position":"Data Engineer","startDate":"2020-01","highlights":[]}`, ""))
	if err != nil {
		t.Fatal(err)
	}
	stored := env.store.profileEntries[created.Entry.EntryID]
	if _, present := stored.Data["custom"]; present || result.Entry.Version != 2 ||
		!slices.Equal(result.Entry.HighlightIDs, created.Entry.HighlightIDs) {
		t.Errorf("result = %+v, data = %v", result.Entry, stored.Data)
	}
}

// The store writes both flags on every update, so the browser path must carry them over.
func TestBrowserUpdateKeepsTheDisplayFlags(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	stored := env.store.profileEntries[entry.EntryID]
	stored.DisplayStyle, stored.IsFeatured = "compact", true
	env.store.profileEntries[entry.EntryID] = stored

	if _, err := env.app.UpdateProfileEntry(t.Context(), memberSession(env.store, env.auth.User.ID), entry.EntryID, 1,
		json.RawMessage(`{"name":"A","position":"B","startDate":"2020"}`)); err != nil {
		t.Fatal(err)
	}
	got := env.store.profileEntries[entry.EntryID]
	if got.Version != 2 || got.DisplayStyle != "compact" || !got.IsFeatured {
		t.Errorf("after a browser update = %+v", got)
	}
}

func TestUpdateProfileEntryRejectsAndWritesNothing(t *testing.T) {
	const unknown = "01960a3e-8000-7a00-8000-000000000999"
	const badData = `{"name":"A"}`
	highlights := func(n int, id string) string {
		items := make([]string, 0, n+1)
		if id != "" {
			items = append(items, `{"id":"`+id+`","text":"x"}`)
		}
		for range n {
			items = append(items, `{"text":"x"}`)
		}
		return `{"name":"A","position":"B","startDate":"2020","highlights":[` + strings.Join(items, ",") + `]}`
	}
	for name, tc := range map[string]struct {
		input  func(e domain.EntryResult) string
		change func(env *saveEnv, e domain.EntryResult)
		code   string
		fields []string
	}{
		"unknown entry": {
			input: func(domain.EntryResult) string { return updateInput(unknown, 1, keptWorkData, "") },
			code:  "not_found", fields: []string{"entry_id"},
		},
		"another member's entry": {
			change: func(env *saveEnv, e domain.EntryResult) {
				stored := env.store.profileEntries[e.EntryID]
				stored.UserID = domain.NewID()
				env.store.profileEntries[e.EntryID] = stored
			},
			input: func(e domain.EntryResult) string { return updateInput(e.EntryID, 1, keptWorkData, "") },
			code:  "not_found", fields: []string{"entry_id"},
		},
		"deleted entry": {
			change: func(env *saveEnv, e domain.EntryResult) {
				stored := env.store.profileEntries[e.EntryID]
				stored.DeletedAt = &env.now
				env.store.profileEntries[e.EntryID] = stored
			},
			input: func(e domain.EntryResult) string { return updateInput(e.EntryID, 1, keptWorkData, "") },
			code:  "not_found", fields: []string{"entry_id"},
		},
		// Every bad highlight ID is listed, ahead of the stale version and the bad data.
		"unknown highlights": {
			input: func(e domain.EntryResult) string {
				return updateInput(e.EntryID, 9, `{"highlights":[{"id":"`+unknown+`","text":"x"}]}`,
					`,"remove_highlight_ids":["`+e.HighlightIDs[0]+`","`+domain.NewID()+`"]`)
			},
			code: "not_found", fields: []string{"remove_highlight_ids[1]", "data.highlights[0].id"},
		},
		"stale version before bad data": {
			input: func(e domain.EntryResult) string { return updateInput(e.EntryID, 2, badData, "") },
			code:  "conflict", fields: []string{"expected_version"},
		},
		"101 unknown highlights": {
			input: func(e domain.EntryResult) string {
				items := make([]string, 101)
				for i := range items {
					items[i] = `{"id":"` + domain.NewID() + `","text":"x"}`
				}
				return updateInput(e.EntryID, 1, `{"highlights":[`+strings.Join(items, ",")+`]}`, "")
			},
			code: "invalid_input", fields: []string{"data.highlights"},
		},
		"malformed highlight id before a stale version": {
			input: func(e domain.EntryResult) string {
				return updateInput(e.EntryID, 9, `{"highlights":[{"id":"x","text":"x"}]}`, "")
			},
			code: "invalid_input", fields: []string{"data.highlights[0].id"},
		},
		"missing required field": {
			input: func(e domain.EntryResult) string { return updateInput(e.EntryID, 1, badData, "") },
			code:  "invalid_input", fields: []string{"data.position"},
		},
		"flag on the wrong type": {
			input: func(e domain.EntryResult) string {
				return updateInput(e.EntryID, 1, keptWorkData, `,"is_featured":false`)
			},
			code: "invalid_input", fields: []string{"is_featured"},
		},
		"101 merged highlights": {
			input: func(e domain.EntryResult) string { return updateInput(e.EntryID, 1, highlights(99, ""), "") },
			code:  "invalid_input", fields: []string{"data.highlights"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newWriteEnv(t, Options{})
			entry := newWrittenEntry(t, env)
			if tc.change != nil {
				tc.change(env, entry)
			}
			entries, revisions := maps.Clone(env.store.profileEntries), len(env.store.profileRevisions)
			_, err := env.addEntry(tc.input(entry))
			var coded *domain.Error
			if !errors.As(err, &coded) || coded.Code != tc.code {
				t.Fatalf("write = %v, want %s", err, tc.code)
			}
			fields := []string{}
			for _, d := range coded.Details {
				fields = append(fields, d.Field)
			}
			if !slices.Equal(fields, tc.fields) {
				t.Errorf("fields = %v, want %v", fields, tc.fields)
			}
			if !reflect.DeepEqual(env.store.profileEntries, entries) || len(env.store.profileRevisions) != revisions {
				t.Error("a refused write stored rows")
			}
		})
	}
}

func TestUpdateProfileEntryAcceptsExactly100MergedHighlights(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	items := strings.Repeat(`,{"text":"x"}`, 98)[1:]
	result, err := env.addEntry(updateInput(entry.EntryID, 1,
		`{"name":"A","position":"B","startDate":"2020","highlights":[`+items+`]}`, ""))
	if err != nil || len(result.Entry.HighlightIDs) != 100 {
		t.Errorf("merged = %d, %v", len(result.Entry.HighlightIDs), err)
	}
}

func TestUpdateProfileEntryRollsBackOnStorageFailures(t *testing.T) {
	boom := errors.New("disk full")
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	env.store.failRevisionCreate = boom
	before := env.store.profileEntries[entry.EntryID]
	if _, err := env.addEntry(updateInput(entry.EntryID, 1, `{"name":"A","position":"B","startDate":"2020"}`, "")); !errors.Is(err, boom) {
		t.Errorf("write = %v, want the storage error", err)
	}
	if !reflect.DeepEqual(env.store.profileEntries[entry.EntryID], before) {
		t.Errorf("entry = %+v, want it rolled back", env.store.profileEntries[entry.EntryID])
	}
}

func TestBracketDetailIndexes(t *testing.T) {
	index := 2
	for field, want := range map[string]string{
		"data.highlights":      "data.highlights[2]",
		"data.highlights.text": "data.highlights[2].text",
		"data.keywords":        "data.keywords[2]",
	} {
		err := &domain.Error{Details: []domain.Detail{{Field: field, Index: &index}, {Field: "data.name"}}}
		bracketDetailIndexes(err)
		if err.Details[0].Field != want || err.Details[0].Index != nil || err.Details[1].Field != "data.name" {
			t.Errorf("%s = %+v, want %s", field, err.Details, want)
		}
	}
}

// keyed adds an idempotency key to a write input.
func keyed(key, input string) string {
	return `{"idempotency_key":"` + key + `",` + strings.TrimPrefix(input, "{")
}

func (e *saveEnv) writeRaw(input string) string {
	e.t.Helper()
	raw, err := e.app.AddOrUpdateProfileEntry(e.t.Context(), e.auth, []byte(input))
	if err != nil {
		e.t.Fatalf("write %s: %v", input, err)
	}
	return string(raw)
}

// profileRows counts everything a profile write can store.
func (e *saveEnv) profileRows() string {
	return fmt.Sprint(len(e.store.profileEntries), len(e.store.profileRevisions), len(e.store.idempotency))
}

func (e *saveEnv) wantWriteCode(input, code string) {
	e.t.Helper()
	before := e.profileRows()
	_, err := e.app.AddOrUpdateProfileEntry(e.t.Context(), e.auth, []byte(input))
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != code {
		e.t.Fatalf("write %s = %v, want %s", input, err, code)
	}
	if after := e.profileRows(); after != before {
		e.t.Errorf("a refused write stored rows: %s, was %s", after, before)
	}
}

func TestProfileEntryReplayReturnsTheFirstAnswerAfterLaterChanges(t *testing.T) {
	env := newWriteEnv(t, Options{})
	create := keyed("k1", entryInput(workSectionID, newWorkData))
	first := env.writeRaw(create)
	var result domain.EntryWriteResult
	if err := json.Unmarshal([]byte(first), &result); err != nil {
		t.Fatal(err)
	}

	update := keyed("k2", updateInput(result.Entry.EntryID, 1, `{"name":"Example Analytics","position":"Lead","startDate":"2020-01"}`, ""))
	updated := env.writeRaw(update)
	env.writeRaw(updateInput(result.Entry.EntryID, 2, `{"name":"Renamed","position":"Lead","startDate":"2020-01"}`, ""))

	before := env.profileRows()
	// The stale expected_version of the second call shows the key is checked before versions.
	for input, want := range map[string]string{create: first, update: updated} {
		if got := env.writeRaw(input); got != want {
			t.Errorf("replay = %s, want %s", got, want)
		}
	}
	if after := env.profileRows(); after != before {
		t.Errorf("replays wrote: %s, was %s", after, before)
	}
	if v := env.store.profileEntries[result.Entry.EntryID].Version; v != 3 {
		t.Errorf("entry version = %d, want 3", v)
	}
}

func TestProfileEntryKeyReuseIsRefused(t *testing.T) {
	env := newWriteEnv(t, Options{})
	env.auth.Token.Scopes = append(env.auth.Token.Scopes, domain.ScopeDocumentsWrite)
	env.store.apiTokens[env.auth.Token.ID] = env.auth.Token

	input := keyed("k1", entryInput(workSectionID, newWorkData))
	env.writeRaw(input)
	env.wantWriteCode(strings.Replace(input, "Data Engineer", "Data Engineer ", 1), "idempotency_key_reused")
	env.wantCode(createInput(`"idempotency_key":"k1",`), "idempotency_key_reused")

	env.mustSave(createInput(`"idempotency_key":"saved",`))
	env.wantWriteCode(keyed("saved", entryInput(workSectionID, newWorkData)), "idempotency_key_reused")
}

func TestFailedProfileEntryWriteLeavesTheKeyFree(t *testing.T) {
	env := newWriteEnv(t, Options{})
	env.wantWriteCode(keyed("k1", entryInput(workSectionID, `{"name":"A"}`)), "invalid_input")
	env.writeRaw(keyed("k1", entryInput(workSectionID, newWorkData)))
}

func TestProfileEntryReplayRechecksTokenAndRate(t *testing.T) {
	env := newWriteEnv(t, Options{WriteRate: 2})
	input := keyed("k1", entryInput(workSectionID, newWorkData))
	env.writeRaw(input)

	token := env.store.apiTokens[env.auth.Token.ID]
	token.RevokedAt = &env.now
	env.store.apiTokens[token.ID] = token
	if _, err := env.app.AddOrUpdateProfileEntry(t.Context(), env.auth, []byte(input)); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("replay with a revoked token = %v, want ErrForbidden", err)
	}
	// Both calls drew on the allowance, so a third is refused before anything else.
	env.wantWriteCode(input, "rate_limited")
}

func TestProfileEntryKeyExpires(t *testing.T) {
	env := newWriteEnv(t, Options{IdempotencyTTL: time.Hour})
	input := keyed("k1", entryInput(workSectionID, newWorkData))
	first := env.writeRaw(input)
	env.now = env.now.Add(time.Hour + time.Millisecond)
	if again := env.writeRaw(input); again == first {
		t.Errorf("an expired key replayed %s", again)
	}
}

func TestKeyedProfileEntryWriteRollsBackWhenTheRecordFails(t *testing.T) {
	env := newWriteEnv(t, Options{})
	boom := errors.New("disk full")
	env.store.failIdempotencySave = boom
	_, err := env.addEntry(keyed("k1", entryInput(workSectionID, newWorkData)))
	if !errors.Is(err, boom) {
		t.Fatalf("write = %v, want the storage error", err)
	}
	env.wantNoEntry()
}

// Keying a call must not change which check refuses a number too large to hash (profile-write.v1 4.1).
func TestKeyedProfileEntryNumberOutOfRangeKeepsTheCheckOrder(t *testing.T) {
	const huge = `{"name":"A","position":"B","startDate":"2020","custom":{"n":1e400}}`
	env := newWriteEnv(t, Options{})
	env.wantWriteCode(keyed("k1", entryInput("01960a3e-8000-7a00-8000-000000000999", huge)), "not_found")

	_, err := env.addEntry(keyed("k1", entryInput(workSectionID, huge)))
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != "invalid_input" || coded.Details[0].Field != "data.custom.n" {
		t.Errorf("write = %v, want invalid_input on data.custom.n", err)
	}
	env.wantNoEntry()

	env.writeRaw(keyed("used", entryInput(workSectionID, newWorkData)))
	env.wantWriteCode(keyed("used", entryInput(workSectionID, huge)), "idempotency_key_reused")

	token := env.store.apiTokens[env.auth.Token.ID]
	token.RevokedAt = &env.now
	env.store.apiTokens[token.ID] = token
	if _, err := env.addEntry(keyed("k1", entryInput(workSectionID, huge))); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("write with a revoked token = %v, want ErrForbidden", err)
	}
}
