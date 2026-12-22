package app

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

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
		"bad field":     {input: entryInput(workSectionID, `{"name":"A"}`), code: "invalid_input", field: "data.position"},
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
