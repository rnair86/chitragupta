package app

import (
	"context"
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

	if _, err := env.app.UpdateProfileEntry(t.Context(), memberSession(env.store, env.auth.User.ID), entry.EntryID, 1, json.RawMessage(`{"name":"A","position":"B","startDate":"2020"}`), domain.DisplayFlags{}); err != nil {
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
		err.BracketIndexes()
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

func batchInput(items ...string) string {
	return `{"schema_version":1,"entries":[` + strings.Join(items, ",") + `]}`
}

func createItem(sectionID, data string) string {
	return `{"section_id":"` + sectionID + `","data":` + data + `}`
}

func updateItem(entryID string, version int, data, extra string) string {
	return `{"entry_id":"` + entryID + `","expected_version":` + strconv.Itoa(version) + `,"data":` + data + extra + `}`
}

func (e *saveEnv) batch(input string) (domain.BatchWriteResult, error) {
	e.t.Helper()
	raw, err := e.app.BatchUpsertProfileEntries(e.t.Context(), e.auth, []byte(input))
	if err != nil {
		return domain.BatchWriteResult{}, err
	}
	var result domain.BatchWriteResult
	if err := json.Unmarshal(raw, &result); err != nil {
		e.t.Fatalf("result %s: %v", raw, err)
	}
	return result, nil
}

// wantBatchError fails unless input is refused with code and exactly the "index field" details, and
// writes nothing.
func (e *saveEnv) wantBatchError(input, code string, details ...string) {
	e.t.Helper()
	entries, sections, rows := maps.Clone(e.store.profileEntries), maps.Clone(e.store.profileSections), e.profileRows()
	_, err := e.batch(input)
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != code {
		e.t.Fatalf("batch %s = %v, want %s", input, err, code)
	}
	got := []string{}
	for _, d := range coded.Details {
		if d.Index == nil {
			got = append(got, "- "+d.Field)
		} else {
			got = append(got, strconv.Itoa(*d.Index)+" "+d.Field)
		}
	}
	if !slices.Equal(got, append([]string{}, details...)) {
		e.t.Errorf("details = %q, want %q", got, details)
	}
	if !reflect.DeepEqual(e.store.profileEntries, entries) || !reflect.DeepEqual(e.store.profileSections, sections) || e.profileRows() != rows {
		e.t.Errorf("a refused batch stored rows: %s, was %s", e.profileRows(), rows)
	}
}

func TestBatchUpsertAppliesCreatesAndUpdatesAsOneRevision(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	revisions := len(env.store.profileRevisions)

	result, err := env.batch(batchInput(
		createItem(workSectionID, keptWorkData),
		updateItem(entry.EntryID, 1, `{"name":"Renamed","position":"Lead","startDate":"2021"}`, ""),
		createItem(strings.ToUpper(workSectionID), newWorkData),
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 3 || result.Sections == nil || len(result.Sections) != 0 {
		t.Fatalf("result = %+v", result)
	}
	for i, want := range []string{"created", "updated", "created"} {
		if got := result.Entries[i]; got.Index != i || got.Outcome != want {
			t.Errorf("entry %d = %+v, want %s", i, got, want)
		}
	}
	first := env.store.profileEntries[result.Entries[0].EntryID]
	second := env.store.profileEntries[result.Entries[2].EntryID]
	if second.SortOrder != first.SortOrder+1 || result.Entries[1].EntryID != entry.EntryID || len(result.Entries[2].HighlightIDs) != 2 {
		t.Errorf("sort orders %d, %d, result %+v", first.SortOrder, second.SortOrder, result)
	}
	if len(env.store.profileRevisions) != revisions+1 || result.Revision == nil {
		t.Fatalf("revisions = %d, want %d", len(env.store.profileRevisions), revisions+1)
	}
	if rev := env.store.profileRevisions[result.Revision.ID]; rev.CreatedBy != domain.CreatedByAgent || rev.APITokenID == nil {
		t.Errorf("revision = %+v", rev)
	}
}

func TestBatchUpsertOfUnchangedEntriesAppendsNoRevision(t *testing.T) {
	env := newWriteEnv(t, Options{})
	entry := newWrittenEntry(t, env)
	rows := env.profileRows()
	result, err := env.batch(batchInput(updateItem(entry.EntryID, 1, keptWorkData, "")))
	if err != nil || result.Revision != nil || result.Entries[0].Outcome != "unchanged" || env.profileRows() != rows {
		t.Errorf("result = %+v, %v", result, err)
	}
}

func TestBatchUpsertAccepts200Entries(t *testing.T) {
	env := newWriteEnv(t, Options{})
	items := strings.Split(strings.Repeat(createItem(workSectionID, keptWorkData)+"\n", 200), "\n")[:200]
	result, err := env.batch(batchInput(items...))
	if err != nil || len(result.Entries) != 200 {
		t.Errorf("batch = %d entries, %v", len(result.Entries), err)
	}
}

func TestBatchUpsertRefusals(t *testing.T) {
	const unknown = "01960a3e-8000-7a00-8000-000000000999"
	env := newWriteEnv(t, Options{})
	a, b := newWrittenEntry(t, env), newWrittenEntry(t, env)
	good := createItem(workSectionID, keptWorkData)
	many := strings.Split(strings.Repeat(good+"\n", 201), "\n")[:201]

	for name, tc := range map[string]struct {
		input, code string
		details     []string
	}{
		"no entries key":   {`{"schema_version":1}`, "invalid_input", []string{"- entries"}},
		"empty entries":    {batchInput(), "invalid_input", []string{"- entries"}},
		"201 entries":      {batchInput(many...), "invalid_input", []string{"- entries"}},
		"entries not list": {`{"schema_version":1,"entries":{}}`, "invalid_input", []string{"- entries"}},
		"basics":           {`{"schema_version":1,"basics":{}}`, "invalid_input", []string{"- basics.expected_version"}},
		"undeclared ref":   {batchInput(good, `{"section_ref":"x","data":{}}`), "invalid_input", []string{"1 entries.section_ref"}},
		"item not object":  {batchInput(good, `7`), "invalid_input", []string{"1 entries"}},
		"missing data":     {batchInput(`{"section_id":"` + workSectionID + `"}`), "invalid_input", []string{"0 entries.data"}},
		"bad removed id": {
			batchInput(updateItem(a.EntryID, 1, keptWorkData, `,"remove_highlight_ids":["x"]`)),
			"invalid_input", []string{"0 entries.remove_highlight_ids[0]"},
		},
		// The shape of every item is checked before duplicates.
		"shape before duplicates": {
			batchInput(updateItem(a.EntryID, 1, keptWorkData, ""), updateItem(a.EntryID, 1, keptWorkData, ""), `{"data":{}}`),
			"invalid_input", []string{"2 entries.section_id"},
		},
		"repeated entry": {
			batchInput(updateItem(a.EntryID, 1, keptWorkData, ""), updateItem(strings.ToUpper(a.EntryID), 1, keptWorkData, "")),
			"invalid_input", []string{"1 entries.entry_id"},
		},
		"repeated highlight": {
			batchInput(good, updateItem(a.EntryID, 1, keptWorkData, `,"remove_highlight_ids":["`+unknown+`","`+unknown+`"]`)),
			"invalid_input", []string{"1 entries.remove_highlight_ids[1]"},
		},
		"all unknown ids, ahead of stale versions": {
			batchInput(
				updateItem(unknown, 1, keptWorkData, ""),
				updateItem(a.EntryID, 9, keptWorkData, `,"remove_highlight_ids":["`+unknown+`"]`),
				createItem(unknown, keptWorkData),
			),
			"not_found", []string{"0 entries.entry_id", "1 entries.remove_highlight_ids[0]", "2 entries.section_id"},
		},
		"all stale versions, ahead of bad data": {
			batchInput(createItem(workSectionID, `{}`), updateItem(a.EntryID, 2, keptWorkData, ""), updateItem(b.EntryID, 3, keptWorkData, "")),
			"conflict", []string{"1 entries.expected_version", "2 entries.expected_version"},
		},
		"bad date": {
			batchInput(good, createItem(workSectionID, `{"name":"A","position":"B","startDate":"May 2024"}`)),
			"invalid_input", []string{"1 entries.data.startDate"},
		},
		"blank highlight": {
			batchInput(good, createItem(workSectionID, `{"name":"A","position":"B","startDate":"2020","highlights":[{"text":"a"},{"text":" "}]}`)),
			"invalid_input", []string{"1 entries.data.highlights[1].text"},
		},
		"unsupported field": {
			batchInput(good, createItem(workSectionID, `{"nope":1}`)),
			"unsupported_field", []string{"1 entries.data.nope"},
		},
		"wrong flag": {
			batchInput(`{"section_id":"` + workSectionID + `","data":` + keptWorkData + `,"is_featured":true}`),
			"invalid_input", []string{"0 entries.is_featured"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env.t = t
			env.wantBatchError(tc.input, tc.code, tc.details...)
		})
	}
}

type failingSecondEntry struct {
	*fakeStore
	creates int
}

func (f *failingSecondEntry) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return f.fakeStore.InTx(ctx, func(tx domain.Tx) error { return fn(&secondEntryFailsTx{Tx: tx, owner: f}) })
}

type secondEntryFailsTx struct {
	domain.Tx
	owner *failingSecondEntry
}

func (t *secondEntryFailsTx) CreateProfileEntry(ctx context.Context, e domain.ProfileEntry) error {
	t.owner.creates++
	if t.owner.creates == 2 {
		return errors.New("disk full")
	}
	return t.Tx.CreateProfileEntry(ctx, e)
}

func TestBatchUpsertRollsBackWhenApplyingFailsPartway(t *testing.T) {
	env := newWriteEnv(t, Options{})
	failing := &failingSecondEntry{fakeStore: env.store}
	env.app.store = failing
	rows := env.profileRows()

	item := createItem(workSectionID, keptWorkData)
	if _, err := env.batch(keyed("k1", batchInput(item, item))); err == nil || failing.creates != 2 {
		t.Fatalf("batch = %v after %d creates, want the second to fail", err, failing.creates)
	}
	if env.profileRows() != rows {
		t.Errorf("rows = %s, want %s", env.profileRows(), rows)
	}
}

func TestBatchUpsertKeyAndRate(t *testing.T) {
	env := newWriteEnv(t, Options{WriteRate: 4})
	item := createItem(workSectionID, keptWorkData)
	env.wantBatchError(keyed("k1", batchInput(item, createItem(workSectionID, `{}`))), "invalid_input", "1 entries.data.name")

	first, err := env.batch(keyed("k1", batchInput(item, item)))
	if err != nil {
		t.Fatal(err)
	}
	rows := env.profileRows()
	again, err := env.batch(keyed("k1", batchInput(item, item)))
	if err != nil || !reflect.DeepEqual(again, first) || env.profileRows() != rows {
		t.Errorf("replay = %+v, %v, want %+v", again, err, first)
	}
	env.wantBatchError(keyed("k1", batchInput(item)), "idempotency_key_reused")
	// Four calls used the allowance, so the fifth is refused before its input is read.
	env.wantBatchError(`[]`, "rate_limited", "- ")
}

const (
	talkData  = `{"title":"Pipelines on a Budget","highlights":[{"text":"Presented to 80 engineers."}]}`
	unknownID = "01960a3e-8000-7a00-8000-000000000999"
)

// newSectionEnv is newWriteEnv with the seeded Work section at version 1, as storage holds it.
func newSectionEnv(t *testing.T) *saveEnv {
	t.Helper()
	env := newWriteEnv(t, Options{})
	work := env.store.profileSections[workSectionID]
	work.Version = 1
	env.store.profileSections[workSectionID] = work
	return env
}

func sectionInput(sections []string, entries ...string) string {
	return `{"schema_version":1,"sections":[` + strings.Join(sections, ",") + `],"entries":[` + strings.Join(entries, ",") + `]}`
}

func createSectionItem(ref, title string) string {
	return `{"ref":"` + ref + `","title":"` + title + `"}`
}

func renameItem(sectionID string, version int, title string) string {
	return `{"section_id":"` + sectionID + `","expected_version":` + strconv.Itoa(version) + `,"title":"` + title + `"}`
}

func refItem(ref, data string) string {
	return `{"section_ref":"` + ref + `","data":` + data + `}`
}

// fillSections adds live sections until the member has n.
func (e *saveEnv) fillSections(n int) {
	for i := len(e.store.profileSections); i < n; i++ {
		id := domain.NewID()
		e.store.profileSections[id] = domain.ProfileSection{
			ID: id, UserID: e.userID(), Slug: "filler-" + strconv.Itoa(i), Title: "Filler",
			EntryType: domain.EntryTypeGeneric, SortOrder: i, IsCustom: true, Version: 1,
		}
	}
}

func (e *saveEnv) userID() string { return e.store.profileSections[workSectionID].UserID }

// profile-write.v1 section 8.1.
func TestBatchUpsertCreatesASectionAndItsEntries(t *testing.T) {
	env := newSectionEnv(t)
	revisions := len(env.store.profileRevisions)
	input := keyed("import-1", sectionInput(
		[]string{createSectionItem("talks", "Conference Talks"), createSectionItem("more", "Conference Talks")},
		refItem("talks", talkData), refItem("more", talkData), refItem("talks", talkData),
	))

	raw, err := env.app.BatchUpsertProfileEntries(t.Context(), env.auth, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	var result domain.BatchWriteResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Sections) != 2 || len(result.Entries) != 3 {
		t.Fatalf("result = %s", raw)
	}
	for i, want := range []domain.SectionResult{
		{Index: 0, Ref: "talks", Slug: "conference-talks", Version: 1, Outcome: "created"},
		{Index: 1, Ref: "more", Slug: "conference-talks-2", Version: 1, Outcome: "created"},
	} {
		got := result.Sections[i]
		stored := env.store.profileSections[got.SectionID]
		want.SectionID = stored.ID
		if got != want || stored.Title != "Conference Talks" || stored.EntryType != domain.EntryTypeGeneric ||
			!stored.IsCustom || stored.IsHidden || stored.SortOrder != i+1 {
			t.Errorf("section %d = %+v, stored %+v", i, got, stored)
		}
	}
	talks, more := result.Sections[0].SectionID, result.Sections[1].SectionID
	for i, want := range []struct {
		section string
		order   int
	}{{talks, 0}, {more, 0}, {talks, 1}} {
		got := env.store.profileEntries[result.Entries[i].EntryID]
		if got.SectionID != want.section || result.Entries[i].SectionID != want.section ||
			got.SortOrder != want.order || got.EntryType != domain.EntryTypeGeneric {
			t.Errorf("entry %d = %+v", i, got)
		}
	}
	if len(env.store.profileRevisions) != revisions+1 || result.Revision == nil {
		t.Fatalf("revisions = %d, want %d", len(env.store.profileRevisions), revisions+1)
	}
	if snapshot := string(env.store.profileRevisions[result.Revision.ID].SnapshotJSON); !strings.Contains(snapshot, "conference-talks-2") {
		t.Errorf("the revision misses the new section: %s", snapshot)
	}

	rows, sections := env.profileRows(), len(env.store.profileSections)
	again, err := env.app.BatchUpsertProfileEntries(t.Context(), env.auth, []byte(input))
	if err != nil || string(again) != string(raw) || env.profileRows() != rows || len(env.store.profileSections) != sections {
		t.Errorf("replay = %s, %v, want %s", again, err, raw)
	}
}

func TestBatchUpsertRenamesSections(t *testing.T) {
	env := newSectionEnv(t)
	before := env.store.profileSections[workSectionID]

	result, err := env.batch(sectionInput(
		[]string{renameItem(strings.ToUpper(workSectionID), 1, "  Experience ")},
		createItem(workSectionID, keptWorkData),
	))
	if err != nil {
		t.Fatal(err)
	}
	want := domain.SectionResult{SectionID: workSectionID, Slug: "work", Version: 2, Outcome: "updated"}
	if len(result.Sections) != 1 || result.Sections[0] != want || result.Revision == nil {
		t.Fatalf("result = %+v", result)
	}
	renamed := before
	renamed.Title, renamed.Version = "Experience", 2
	if got := env.store.profileSections[workSectionID]; !reflect.DeepEqual(got, renamed) {
		t.Errorf("section = %+v, want %+v", got, renamed)
	}

	rows := env.profileRows()
	same, err := env.batch(sectionInput([]string{renameItem(workSectionID, 2, "Experience")}))
	if err != nil || same.Revision != nil || same.Sections[0].Outcome != "unchanged" || same.Sections[0].Version != 2 ||
		len(same.Entries) != 0 || same.Entries == nil || env.profileRows() != rows {
		t.Errorf("equal title = %+v, %v", same, err)
	}
}

func TestBatchUpsertSectionRefusals(t *testing.T) {
	env := newSectionEnv(t)
	entry := newWrittenEntry(t, env)
	deleted := env.now
	env.store.profileSections["01960a3e-8000-7a00-8000-000000000777"] = domain.ProfileSection{
		ID: "01960a3e-8000-7a00-8000-000000000777", UserID: env.userID(), Slug: "gone", DeletedAt: &deleted, Version: 1,
	}
	env.store.profileSections["01960a3e-8000-7a00-8000-000000000888"] = domain.ProfileSection{
		ID: "01960a3e-8000-7a00-8000-000000000888", UserID: domain.NewID(), Slug: "theirs", Version: 1,
	}
	create := createSectionItem("talks", "Talks")

	for name, tc := range map[string]struct {
		input, code string
		details     []string
	}{
		"stale rename": {sectionInput([]string{renameItem(workSectionID, 9, "Experience")}), "conflict", []string{"0 sections.expected_version"}},
		"all unknown ids, sections first, ahead of stale versions": {
			sectionInput(
				[]string{
					renameItem(workSectionID, 9, "A"),
					renameItem(unknownID, 1, "A"),
					renameItem("01960a3e-8000-7a00-8000-000000000777", 1, "A"),
					renameItem("01960a3e-8000-7a00-8000-000000000888", 1, "A"),
				},
				createItem(unknownID, keptWorkData),
			),
			"not_found", []string{"1 sections.section_id", "2 sections.section_id", "3 sections.section_id", "0 entries.section_id"},
		},
		"stale sections before stale entries": {
			sectionInput([]string{create, renameItem(workSectionID, 2, "A")}, updateItem(entry.EntryID, 5, keptWorkData, "")),
			"conflict", []string{"1 sections.expected_version", "0 entries.expected_version"},
		},
		"later bad entry": {
			sectionInput([]string{create, renameItem(workSectionID, 1, "A")}, refItem("talks", talkData), refItem("talks", `{}`)),
			"invalid_input", []string{"1 entries.data.title"},
		},
		"wrong flag on a new section": {
			sectionInput([]string{create}, `{"section_ref":"talks","display_style":"compact","data":`+talkData+`}`),
			"invalid_input", []string{"0 entries.display_style"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env.t = t
			env.wantBatchError(tc.input, tc.code, tc.details...)
		})
	}
}

// profile-write.v1 section 3.2: the cap applies to creating only.
func TestBatchUpsertSectionCap(t *testing.T) {
	env := newSectionEnv(t)
	env.fillSections(49)
	deleted := env.now
	env.store.profileSections["gone"] = domain.ProfileSection{ID: "gone", UserID: env.userID(), Slug: "gone", DeletedAt: &deleted}

	env.wantBatchError(sectionInput([]string{createSectionItem("a", "A"), createSectionItem("b", "B")}), "invalid_input", "1 sections.title")
	if _, err := env.batch(sectionInput([]string{createSectionItem("a", "A")})); err != nil {
		t.Fatalf("the 50th section = %v", err)
	}

	env.wantBatchError(sectionInput([]string{createSectionItem("b", "B")}), "invalid_input", "0 sections.title")
	// The cap is a data check, so it comes after the version check.
	env.wantBatchError(sectionInput([]string{createSectionItem("b", "B"), renameItem(workSectionID, 9, "A")}), "conflict", "1 sections.expected_version")
	result, err := env.batch(sectionInput([]string{renameItem(workSectionID, 1, "Experience")}))
	if err != nil || result.Sections[0].Outcome != "updated" {
		t.Errorf("rename at the cap = %+v, %v", result, err)
	}
}

func batchBasicsInput(version int, custom string, variants ...string) string {
	return `{"schema_version":1,"basics":{"expected_version":` + strconv.Itoa(version) +
		`,"name":"Jordan Example","title":"","email":"","phone":"","location":{},"links":[],"summary_variants":[` +
		strings.Join(variants, ",") + `],"custom":` + custom + `}}`
}

func TestBatchUpsertBasicsCustomNumbers(t *testing.T) {
	env := newWriteEnv(t, Options{})
	env.wantBatchError(batchBasicsInput(1, `{"stats":{"count":1e999}}`), "invalid_input", "- basics.custom.stats.count")

	if _, err := env.batch(batchBasicsInput(1, `{"ratio":1.50}`)); err != nil {
		t.Fatal(err)
	}
	// Number tokens are stored as written, as PUT /profile/basics stores them.
	stored := env.store.profileBasics[env.auth.User.ID]
	if got := stored.Custom["ratio"]; got != json.Number("1.50") {
		t.Errorf("ratio = %#v", got)
	}
}
