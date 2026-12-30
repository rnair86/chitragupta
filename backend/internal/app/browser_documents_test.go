package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type browserEnv struct {
	*saveEnv
	session  domain.Session
	renderer *fakeRenderer
}

func newBrowserEnv(t *testing.T) *browserEnv {
	t.Helper()
	env := &browserEnv{saveEnv: newSaveEnv(t, Options{WriteRate: 1})}
	env.renderer = env.app.renderer.(*fakeRenderer)
	env.session = domain.Session{
		ID: domain.NewID(), UserID: env.auth.User.ID, TokenHash: "session-hash", ExpiresAt: env.now.Add(time.Hour),
	}
	env.store.sessions[env.session.ID] = env.session
	return env
}

const (
	expectedContact = `{"name":"Jordan Example","email":"","phone":"","location":{},"links":[],"custom":{}}`
	liveEntryData   = `{"name":"Example Robotics","position":"Engineer","startDate":"2022-03","highlights":[` +
		`{"id":"` + highlightOne + `","text":"First."},{"id":"` + highlightTwo + `","text":"Second."}]}`
)

// liveContent is a draft that reads everything from the profile newSaveEnv seeds.
func liveContent() string {
	return `"content":{"basics":{"refresh_contact":true,"expected_contact":` + expectedContact +
		`,"refresh_introduction":true,"expected_introduction":{"headline":"Data Engineer"}},` +
		`"sections":[{"section_id":"` + workSectionID + `","refresh_title":true,"expected_section_title":"Work","entries":[` +
		`{"entry_id":"` + workEntryID + `","refresh":true,"expected_entry":{"display_style":"full","is_featured":false,"data":` +
		liveEntryData + `}}]}]}`
}

// keptContent is a draft that carries everything from its base revision.
func keptContent() string {
	return `"content":{"basics":{"refresh_contact":false,"refresh_introduction":false},` +
		`"sections":[{"section_id":"` + workSectionID + `","refresh_title":false,"entries":[` +
		`{"entry_id":"` + workEntryID + `","refresh":false}]}]}`
}

func liveBody(key, extra string) string {
	return `{"request_key":"` + key + `","title":"Acme",` + extra + liveContent() + `}`
}

func appendBody(key string, base, expected int, extra string) string {
	return fmt.Sprintf(`{"request_key":%q,"base_version":%d,"expected_version":%d,"title":"Acme",%s%s}`,
		key, base, expected, extra, keptContent())
}

func (e *browserEnv) create(body string) (domain.SaveResumeResult, error) {
	return e.app.CreateBrowserResume(e.t.Context(), e.session, []byte(body))
}

func (e *browserEnv) copy(documentID, body string) (domain.SaveResumeResult, error) {
	return e.app.CopyBrowserResume(e.t.Context(), e.session, documentID, []byte(body))
}

func (e *browserEnv) append(documentID, body string) (domain.SaveResumeResult, error) {
	return e.app.AppendBrowserResume(e.t.Context(), e.session, documentID, []byte(body))
}

func must(t *testing.T) func(domain.SaveResumeResult, error) domain.SaveResumeResult {
	return func(result domain.SaveResumeResult, err error) domain.SaveResumeResult {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
}

// refused requires err to carry code on field ("" for a bare sentinel) and nothing to be written.
func (e *browserEnv) refused(before any, err error, sentinel error, field string) {
	e.t.Helper()
	if !errors.Is(err, sentinel) {
		e.t.Errorf("err = %v, want %v", err, sentinel)
	}
	if field != "" {
		var de *domain.Error
		if !errors.As(err, &de) || len(de.Details) == 0 || de.Details[0].Field != field {
			e.t.Errorf("err = %v, want field %s", err, field)
		}
	}
	if !reflect.DeepEqual(e.store.storedState(), before) {
		e.t.Error("a refused save wrote rows")
	}
}

func (e *browserEnv) revision(documentID string, version int) domain.DocumentRevision {
	return e.store.revisions[documentVersionKey{documentID, version}]
}

func TestCreateBrowserResume(t *testing.T) {
	env := newBrowserEnv(t)
	got := must(t)(env.create(liveBody("k1", `"company":"Acme Corp","jd_text":"Hiring.",`)))

	doc, rev := env.store.documents[got.Document.ID], env.revision(got.Document.ID, 1)
	if got.Outcome != domain.OutcomeCreated || got.Document.Version != 1 || got.Document.Title != "Acme" ||
		got.Document.Company != "Acme Corp" || got.Document.Template.BuiltinKey == nil {
		t.Errorf("result = %+v", got)
	}
	if got.Revision.CreatedBy != domain.CreatedByUser || got.Revision.APITokenID != nil || got.Revision.APITokenName != nil ||
		got.Revision.SourceProfileRevisionID == nil {
		t.Errorf("revision = %+v", got.Revision)
	}
	wantTheme, _ := domain.CanonicalTheme([]byte(themeA))
	if doc.JDText != "Hiring." || doc.UserID != env.auth.User.ID || doc.ThemeOverridesJSON != "{}" ||
		rev.RequestKey != "k1" || len(rev.RequestHash) != 64 || rev.ThemeOverridesJSON != "{}" ||
		rev.ThemeSnapshotJSON != wantTheme || !strings.Contains(rev.ContentJSON, `"text":"Second."`) {
		t.Errorf("stored = %+v %+v", doc, rev)
	}

	// Browser saves do not spend the member's WRITE_RATE allowance.
	must(t)(env.create(liveBody("k2", "")))
}

func TestCreateBrowserResumeWithoutProfileRevision(t *testing.T) {
	env := newBrowserEnv(t)
	env.store.profileRevisions = map[string]domain.ProfileRevision{}
	got := must(t)(env.create(liveBody("k1", "")))
	if got.Revision.SourceProfileRevisionID != nil {
		t.Errorf("source = %v", *got.Revision.SourceProfileRevisionID)
	}
}

func TestAppendBrowserResumeCarriesStoredText(t *testing.T) {
	env := newBrowserEnv(t)
	first := must(t)(env.create(liveBody("k1", `"jd_text":"Hiring.",`)))
	id := first.Document.ID

	entry := env.store.profileEntries[workEntryID]
	entry.Data = map[string]any{"name": "Changed", "position": "Changed", "startDate": "2022-03"}
	entry.DeletedAt = &env.now
	env.store.profileEntries[workEntryID] = entry

	got := must(t)(env.append(id, appendBody("k2", 1, 1, "")))
	rev := env.revision(id, 2)
	if got.Outcome != domain.OutcomeAppended || got.Document.Version != 2 || got.Revision.Version != 2 ||
		got.Revision.SourceProfileRevisionID != nil {
		t.Errorf("result = %+v", got)
	}
	if rev.ContentJSON != env.revision(id, 1).ContentJSON {
		t.Errorf("carried content changed:\n%s\n%s", env.revision(id, 1).ContentJSON, rev.ContentJSON)
	}
	if doc := env.store.documents[id]; doc.JDText != "Hiring." {
		t.Errorf("jd_text = %q, want it kept", doc.JDText)
	}

	must(t)(env.append(id, appendBody("k3", 2, 2, `"jd_text":"",`)))
	if doc := env.store.documents[id]; doc.JDText != "" {
		t.Errorf("jd_text = %q, want it cleared", doc.JDText)
	}
}

// restyle moves a document head to a second template version with its own overrides, as a later
// change on the head would.
func (e *browserEnv) restyle(documentID string) {
	e.t.Helper()
	doc := e.store.documents[documentID]
	latest := e.store.templateVersions[templateVersionKey{doc.TemplateID, 1}]
	latest.Version, latest.DefaultThemeJSON = 2, themeB
	e.store.templateVersions[templateVersionKey{doc.TemplateID, 2}] = latest
	doc.TemplateVersion, doc.ThemeOverridesJSON = 2, `{"page":{"paper":"a4"}}`
	e.store.documents[documentID] = doc
}

func TestAppendBrowserResumeTemplateAndTheme(t *testing.T) {
	for name, tt := range map[string]struct {
		base, version int
		overrides     string
	}{
		"normal save keeps the head":   {base: 2, version: 2, overrides: `{"page":{"paper":"a4"}}`},
		"stale save takes the base":    {base: 1, version: 1, overrides: "{}"},
		"stale legacy base falls back": {base: 1, version: 1, overrides: `{"page":{"paper":"a4"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			id := must(t)(env.create(liveBody("k1", `"jd_text":"Old.",`))).Document.ID
			env.restyle(id)
			must(t)(env.append(id, appendBody("k2", 1, 1, `"jd_text":"Head.",`)))
			if name == "stale legacy base falls back" {
				legacy := env.revision(id, 1)
				legacy.ThemeOverridesJSON = ""
				env.store.revisions[documentVersionKey{id, 1}] = legacy
			}

			must(t)(env.append(id, appendBody("k3", tt.base, 2, "")))
			doc, rev := env.store.documents[id], env.revision(id, 3)
			if doc.TemplateVersion != tt.version || rev.TemplateVersion != tt.version ||
				doc.ThemeOverridesJSON != tt.overrides || rev.ThemeOverridesJSON != tt.overrides || doc.JDText != "Head." {
				t.Errorf("head = %+v\nrevision = %+v", doc, rev)
			}
			want := env.revision(id, tt.base).ThemeSnapshotJSON
			if tt.base == 2 {
				want, _ = domain.MergeThemeWithFonts(themeB, tt.overrides, domain.BundledFontFamilies, false)
			}
			if rev.ThemeSnapshotJSON != want {
				t.Errorf("theme = %s, want %s", rev.ThemeSnapshotJSON, want)
			}
		})
	}
}

func TestCopyBrowserResume(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		env := newBrowserEnv(t)
		id := must(t)(env.create(liveBody("k1", `"company":"C","jd_text":"Old.",`))).Document.ID
		if legacy {
			rev := env.revision(id, 1)
			rev.ThemeOverridesJSON = ""
			env.store.revisions[documentVersionKey{id, 1}] = rev
		}
		env.restyle(id)
		source, baseRev := env.store.documents[id], env.revision(id, 1)

		got := must(t)(env.copy(id, `{"request_key":"k2","base_version":1,"title":"Beta",`+keptContent()+`}`))
		doc, rev := env.store.documents[got.Document.ID], env.revision(got.Document.ID, 1)
		overrides := "{}"
		if legacy {
			overrides = source.ThemeOverridesJSON
		}
		if got.Outcome != domain.OutcomeCopied || got.Document.ID == id || got.Document.Version != 1 ||
			doc.Company != "" || doc.JDText != "" || got.Revision.SourceProfileRevisionID != nil {
			t.Errorf("legacy=%v result = %+v", legacy, got)
		}
		if doc.TemplateVersion != 1 || rev.TemplateVersion != 1 || rev.ThemeSnapshotJSON != baseRev.ThemeSnapshotJSON ||
			doc.ThemeOverridesJSON != overrides || rev.ThemeOverridesJSON != overrides {
			t.Errorf("legacy=%v head = %+v\nrevision = %+v", legacy, doc, rev)
		}
		if !reflect.DeepEqual(env.store.documents[id], source) || env.revision(id, 2).ID != "" {
			t.Errorf("legacy=%v the source document changed", legacy)
		}
	}
}

func TestBrowserSaveReplaysItsRequestKey(t *testing.T) {
	env := newBrowserEnv(t)
	id := must(t)(env.create(liveBody("k1", ""))).Document.ID
	body := appendBody("k2", 1, 1, "")
	first := must(t)(env.append(id, body))
	agent, _ := env.mustSave(`{"schema_version":1,"document_id":"` + id + `","expected_version":2,` + selectWork("") + `}`)

	before := env.store.storedState()
	again := must(t)(env.append(id, body))
	if again.Outcome != domain.OutcomeAppended || again.Document.Version != agent.Document.Version ||
		!reflect.DeepEqual(again.Revision, first.Revision) {
		t.Errorf("replay = %+v, first = %+v", again, first)
	}
	if !reflect.DeepEqual(env.store.storedState(), before) {
		t.Error("a replay wrote rows")
	}

	for name, call := range map[string]func() error{
		"changed body": func() error { _, err := env.append(id, strings.Replace(body, "Acme", "Other", 1)); return err },
		"other operation": func() error {
			_, err := env.create(liveBody("k2", ""))
			return err
		},
	} {
		err := call()
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "idempotency_key_reused" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if !reflect.DeepEqual(env.store.storedState(), before) {
		t.Error("a reused key wrote rows")
	}
}

func TestBrowserSaveKeysBelongToOneMember(t *testing.T) {
	env := newBrowserEnv(t)
	mine := must(t)(env.create(liveBody("k1", "")))

	other := domain.User{ID: domain.NewID(), Username: "other", Role: domain.RoleUser}
	session := domain.Session{ID: domain.NewID(), UserID: other.ID, TokenHash: "other-hash", ExpiresAt: env.now.Add(time.Hour)}
	env.store.users[other.ID], env.store.sessions[session.ID] = other, session
	body := `{"request_key":"k1","title":"Mine","content":{"basics":{"refresh_contact":true,"expected_contact":` +
		`{"name":"","email":"","phone":"","location":{},"links":[],"custom":{}},"refresh_introduction":true,` +
		`"expected_introduction":{"headline":""}},"sections":[]}}`
	theirs, err := env.app.CreateBrowserResume(t.Context(), session, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if theirs.Document.ID == mine.Document.ID || env.store.documents[theirs.Document.ID].UserID != other.ID {
		t.Errorf("result = %+v", theirs)
	}
}

func TestBrowserSaveRechecksTheSession(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(env *browserEnv)
		want   error
		code   string
	}{
		"signed out": {change: func(env *browserEnv) { delete(env.store.sessions, env.session.ID) }, want: domain.ErrUnauthorized},
		"expired":    {change: func(env *browserEnv) { env.now = env.now.Add(2 * time.Hour) }, want: domain.ErrUnauthorized},
		"disabled": {change: func(env *browserEnv) {
			user := env.store.users[env.auth.User.ID]
			user.DisabledAt = &env.now
			env.store.users[user.ID] = user
		}, want: domain.ErrUnauthorized},
		"password gate": {change: func(env *browserEnv) {
			user := env.store.users[env.auth.User.ID]
			user.MustChangePassword = true
			env.store.users[user.ID] = user
		}, code: "forbidden"},
		"admin": {change: func(env *browserEnv) {
			user := env.store.users[env.auth.User.ID]
			user.Role = domain.RoleAdmin
			env.store.users[user.ID] = user
		}, want: domain.ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			must(t)(env.create(liveBody("k1", "")))
			tt.change(env)
			before := env.store.storedState()
			// Even a replay is refused: the credential is checked before the request key.
			_, err := env.create(liveBody("k1", ""))
			if tt.code != "" {
				var de *domain.Error
				if !errors.As(err, &de) || de.Code != tt.code {
					t.Errorf("err = %v, want %s", err, tt.code)
				}
				return
			}
			env.refused(before, err, tt.want, "")
		})
	}
}

func TestBrowserSaveTargetAndVersionChecks(t *testing.T) {
	env := newBrowserEnv(t)
	id := must(t)(env.create(liveBody("k1", ""))).Document.ID
	must(t)(env.append(id, appendBody("k2", 1, 1, "")))

	letter := domain.NewID()
	env.store.documents[letter] = domain.Document{ID: letter, UserID: env.auth.User.ID, Kind: domain.DocumentCoverLetter, Version: 1}
	foreign := domain.NewID()
	env.store.documents[foreign] = domain.Document{ID: foreign, UserID: domain.NewID(), Kind: domain.DocumentResume, Version: 1}
	entry := env.store.profileEntries[workEntryID]
	entry.Data = map[string]any{"name": "Changed"}
	env.store.profileEntries[workEntryID] = entry

	refresh := func(base, expected int) string {
		return fmt.Sprintf(`{"request_key":"k9","base_version":%d,"expected_version":%d,"title":"Acme",%s}`, base, expected, liveContent())
	}
	copyBody := func(base int) string {
		return fmt.Sprintf(`{"request_key":"k9","base_version":%d,"title":"Acme",%s}`, base, keptContent())
	}
	before := env.store.storedState()
	for name, tt := range map[string]struct {
		call  func() (domain.SaveResumeResult, error)
		want  error
		field string
	}{
		"append foreign":       {func() (domain.SaveResumeResult, error) { return env.append(foreign, refresh(9, 9)) }, domain.ErrNotFound, "document_id"},
		"copy unknown":         {func() (domain.SaveResumeResult, error) { return env.copy("nope", copyBody(1)) }, domain.ErrNotFound, "document_id"},
		"append cover letter":  {func() (domain.SaveResumeResult, error) { return env.append(letter, refresh(9, 9)) }, domain.ErrInvalidInput, "document_id"},
		"copy cover letter":    {func() (domain.SaveResumeResult, error) { return env.copy(letter, copyBody(1)) }, domain.ErrInvalidInput, "document_id"},
		"stale head":           {func() (domain.SaveResumeResult, error) { return env.append(id, refresh(9, 1)) }, domain.ErrConflict, "expected_version"},
		"missing append base":  {func() (domain.SaveResumeResult, error) { return env.append(id, refresh(9, 2)) }, domain.ErrNotFound, ""},
		"missing copy base":    {func() (domain.SaveResumeResult, error) { return env.copy(id, copyBody(9)) }, domain.ErrNotFound, ""},
		"changed profile text": {func() (domain.SaveResumeResult, error) { return env.append(id, refresh(2, 2)) }, domain.ErrConflict, "content.sections[0].entries[0]"},
		"bad body":             {func() (domain.SaveResumeResult, error) { return env.append(id, `{}`) }, domain.ErrInvalidInput, "request_key"},
		"bad create body":      {func() (domain.SaveResumeResult, error) { return env.create(`{}`) }, domain.ErrInvalidInput, "request_key"},
		"bad copy body":        {func() (domain.SaveResumeResult, error) { return env.copy(id, `{}`) }, domain.ErrInvalidInput, "request_key"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := tt.call()
			env.t = t
			env.refused(before, err, tt.want, tt.field)
		})
	}
}

func TestBrowserSaveConflictsOnSoftDeletedSources(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(env *browserEnv)
		field  string
	}{
		"entry": {func(env *browserEnv) {
			entry := env.store.profileEntries[workEntryID]
			entry.DeletedAt = &env.now
			env.store.profileEntries[workEntryID] = entry
		}, "content.sections[0].entries[0]"},
		"section": {func(env *browserEnv) {
			section := env.store.profileSections[workSectionID]
			section.DeletedAt = &env.now
			env.store.profileSections[workSectionID] = section
		}, "content.sections[0].title"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			tt.change(env)
			before := env.store.storedState()
			_, err := env.create(liveBody("k1", ""))
			env.refused(before, err, domain.ErrConflict, tt.field)
		})
	}
}

// Draft IDs are accepted in either case; stored rows are lowercase.
func TestBrowserSaveFindsUppercaseIDs(t *testing.T) {
	env := newBrowserEnv(t)
	body := strings.Replace(liveBody("k1", ""), `"entry_id":"`+workEntryID, `"entry_id":"`+strings.ToUpper(workEntryID), 1)
	must(t)(env.create(body))
}

func TestBrowserSaveReportsStoreFailures(t *testing.T) {
	for name, call := range map[string]func(env *browserEnv, id string) error{
		"restore": func(env *browserEnv, id string) error {
			_, err := env.restore(id, "1", restoreBody("k9", 1))
			return err
		},
		"create": func(env *browserEnv, _ string) error { _, err := env.create(liveBody("k9", "")); return err },
		"copy": func(env *browserEnv, id string) error {
			_, err := env.copy(id, `{"request_key":"k9","base_version":1,"title":"Acme",`+keptContent()+`}`)
			return err
		},
		"append": func(env *browserEnv, id string) error {
			_, err := env.append(id, appendBody("k9", 1, 1, ""))
			return err
		},
		"replay": func(env *browserEnv, _ string) error { _, err := env.create(liveBody("k1", "")); return err },
	} {
		t.Run(name, func(t *testing.T) {
			for failAt := 1; ; failAt++ {
				env := newBrowserEnv(t)
				id := must(t)(env.create(liveBody("k1", ""))).Document.ID
				env.store.faults = &faults{failAt: failAt}
				before := env.store.storedState()
				err := call(env, id)
				if len(env.store.faults.calls) < failAt {
					if err != nil {
						t.Fatalf("unfailed call = %v", err)
					}
					return
				}
				failed := env.store.faults.calls[failAt-1]
				// Template reads drop the cause on purpose, so a missing row is never a 404.
				if err == nil || !strings.Contains(err.Error(), errInjected.Error()) {
					t.Errorf("failing %s (call %d) = %v", failed, failAt, err)
				}
				if !reflect.DeepEqual(env.store.storedState(), before) {
					t.Errorf("failing %s wrote rows", failed)
				}
			}
		})
	}
}

func TestBrowserSaveRejectsAnUnreadableBaseRevision(t *testing.T) {
	env := newBrowserEnv(t)
	id := must(t)(env.create(liveBody("k1", ""))).Document.ID
	rev := env.revision(id, 1)
	rev.ContentJSON = "not json"
	env.store.revisions[documentVersionKey{id, 1}] = rev
	if _, err := env.append(id, appendBody("k2", 1, 1, "")); err == nil {
		t.Fatal("want an error")
	}
}

func TestAppendBrowserResumeReorderOnly(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile("../../../docs/contracts/fixtures/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	env := newBrowserEnv(t)
	id := "01960a40-2000-7000-8000-000000000801"
	base := must(t)(env.create(liveBody("seed", "")))
	doc := env.store.documents[base.Document.ID]
	rev := env.revision(base.Document.ID, 1)
	doc.ID, rev.DocumentID = id, id
	var content domain.ResumeContent
	if err := json.Unmarshal(read("resume-content.v1/create.json"), &content); err != nil {
		t.Fatal(err)
	}
	stored, err := content.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	rev.ContentJSON = string(stored)
	env.store.documents[id], env.store.revisions[documentVersionKey{id, 1}] = doc, rev

	got := must(t)(env.append(id, string(read("browser_documents/reorder-only.request.json"))))
	if got.Outcome != domain.OutcomeAppended || got.Revision.Version != 2 || got.Revision.SourceProfileRevisionID != nil {
		t.Errorf("result = %+v", got)
	}
	var want domain.ResumeContent
	if err := json.Unmarshal(read("browser_documents/reorder-only.content.json"), &want); err != nil {
		t.Fatal(err)
	}
	wantJSON, err := want.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if saved := env.revision(id, 2).ContentJSON; saved != string(wantJSON) {
		t.Errorf("content =\n%s\nwant\n%s", saved, wantJSON)
	}
}

func restoreBody(key string, expected int) string {
	return fmt.Sprintf(`{"request_key":%q,"expected_version":%d}`, key, expected)
}

func (e *browserEnv) restore(documentID, version, body string) (domain.SaveResumeResult, error) {
	return e.app.RestoreBrowserResume(e.t.Context(), e.session, documentID, version, []byte(body))
}

// threeVersions saves a resume whose later versions differ from version 1 in head metadata,
// selection, template version, theme and job description.
func (e *browserEnv) threeVersions() string {
	e.t.Helper()
	id := must(e.t)(e.create(liveBody("k1", `"company":"First Co","role":"First Role","jd_text":"Old.",`))).Document.ID
	e.restyle(id)
	must(e.t)(e.append(id, appendBody("k2", 1, 1, `"jd_text":"Head.",`)))
	must(e.t)(e.append(id, `{"request_key":"k3","base_version":2,"expected_version":2,"title":"Third",`+
		`"content":{"basics":{"refresh_contact":false,"refresh_introduction":false},"sections":[]}}`))
	return id
}

func TestRestoreBrowserResume(t *testing.T) {
	env := newBrowserEnv(t)
	id := env.threeVersions()
	first := env.revision(id, 1)

	got := must(t)(env.restore(id, "1", restoreBody("k4", 3)))
	doc, rev := env.store.documents[id], env.revision(id, 4)

	if got.Outcome != domain.OutcomeRestored || got.Document.Version != 4 || got.Revision.Version != 4 ||
		got.Revision.CreatedBy != domain.CreatedByUser || got.Revision.APITokenID != nil {
		t.Errorf("result = %+v", got)
	}
	if rev.ContentJSON != first.ContentJSON || rev.ContentSchemaVersion != first.ContentSchemaVersion ||
		rev.TemplateID != first.TemplateID || rev.TemplateVersion != 1 || rev.ThemeSnapshotJSON != first.ThemeSnapshotJSON ||
		rev.ThemeOverridesJSON != "{}" || rev.SourceProfileRevisionID != first.SourceProfileRevisionID ||
		rev.RequestKey != "k4" || len(rev.RequestHash) != 64 {
		t.Errorf("revision = %+v\nwant a copy of %+v", rev, first)
	}
	if doc.Title != "Acme" || doc.Company != "First Co" || doc.Role != "First Role" || doc.TemplateVersion != 1 ||
		doc.ThemeOverridesJSON != "{}" || doc.JDText != "Head." || got.Document.Template.Version != 1 {
		t.Errorf("head = %+v", doc)
	}
}

func TestRestoreBrowserResumeThemeOverridesFallBackToHead(t *testing.T) {
	env := newBrowserEnv(t)
	id := env.threeVersions()
	legacy := env.revision(id, 1)
	legacy.ThemeOverridesJSON = ""
	env.store.revisions[documentVersionKey{id, 1}] = legacy
	head := env.store.documents[id].ThemeOverridesJSON

	must(t)(env.restore(id, "1", restoreBody("k4", 3)))
	if doc, rev := env.store.documents[id], env.revision(id, 4); head == "{}" || doc.ThemeOverridesJSON != head ||
		rev.ThemeOverridesJSON != head || rev.ThemeSnapshotJSON != legacy.ThemeSnapshotJSON {
		t.Errorf("head = %+v\nrevision = %+v", doc, rev)
	}
}

func TestRestoreBrowserResumeReplaysItsRequestKey(t *testing.T) {
	env := newBrowserEnv(t)
	id := env.threeVersions()
	first := must(t)(env.restore(id, "1", restoreBody("k4", 3)))
	must(t)(env.append(id, appendBody("k5", 4, 4, "")))

	before := env.store.storedState()
	again := must(t)(env.restore(id, "1", restoreBody("k4", 3)))
	if again.Outcome != domain.OutcomeRestored || again.Document.Version != 5 || !reflect.DeepEqual(again.Revision, first.Revision) {
		t.Errorf("replay = %+v, first = %+v", again, first)
	}
	for name, call := range map[string]func() (domain.SaveResumeResult, error){
		"other version": func() (domain.SaveResumeResult, error) { return env.restore(id, "2", restoreBody("k4", 3)) },
		"changed body":  func() (domain.SaveResumeResult, error) { return env.restore(id, "1", restoreBody("k4", 5)) },
		"save key":      func() (domain.SaveResumeResult, error) { return env.restore(id, "1", restoreBody("k1", 5)) },
	} {
		_, err := call()
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "idempotency_key_reused" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if !reflect.DeepEqual(env.store.storedState(), before) {
		t.Error("a replay or reused key wrote rows")
	}
}

func TestRestoreBrowserResumeRefusals(t *testing.T) {
	env := newBrowserEnv(t)
	id := env.threeVersions()
	letter := domain.NewID()
	env.store.documents[letter] = domain.Document{ID: letter, UserID: env.auth.User.ID, Kind: domain.DocumentCoverLetter, Version: 1}
	foreign := domain.NewID()
	env.store.documents[foreign] = domain.Document{ID: foreign, UserID: domain.NewID(), Kind: domain.DocumentResume, Version: 1}

	before := env.store.storedState()
	for name, tt := range map[string]struct {
		id, version, body string
		want              error
		field             string
	}{
		"bad body":        {id, "1", `{}`, domain.ErrInvalidInput, "request_key"},
		"foreign":         {foreign, "9", restoreBody("k9", 9), domain.ErrNotFound, "document_id"},
		"unknown":         {"nope", "1", restoreBody("k9", 3), domain.ErrNotFound, "document_id"},
		"cover letter":    {letter, "9", restoreBody("k9", 9), domain.ErrInvalidInput, "document_id"},
		"stale head":      {id, "9", restoreBody("k9", 2), domain.ErrConflict, "expected_version"},
		"missing version": {id, "9", restoreBody("k9", 3), domain.ErrNotFound, ""},
		"not a version":   {id, "one", restoreBody("k9", 3), domain.ErrNotFound, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := env.restore(tt.id, tt.version, tt.body)
			env.t = t
			env.refused(before, err, tt.want, tt.field)
		})
	}

	env.t = t
	delete(env.store.sessions, env.session.ID)
	before = env.store.storedState()
	_, err := env.restore(id, "1", restoreBody("k9", 3))
	env.refused(before, err, domain.ErrUnauthorized, "")
}

func TestRestoreBrowserResumeRejectsAnUnusableRevision(t *testing.T) {
	for name, change := range map[string]func(*domain.DocumentRevision){
		"unknown content schema": func(r *domain.DocumentRevision) { r.ContentSchemaVersion = 2 },
		"unreadable content":     func(r *domain.DocumentRevision) { r.ContentJSON = "not json" },
	} {
		t.Run(name, func(t *testing.T) {
			env := newBrowserEnv(t)
			id := env.threeVersions()
			rev := env.revision(id, 1)
			change(&rev)
			env.store.revisions[documentVersionKey{id, 1}] = rev
			before := env.store.storedState()

			_, err := env.restore(id, "1", restoreBody("k4", 3))
			// A broken stored row is an internal error, never a client one.
			var de *domain.Error
			if err == nil || errors.As(err, &de) || errors.Is(err, domain.ErrNotFound) {
				t.Errorf("err = %v", err)
			}
			if !reflect.DeepEqual(env.store.storedState(), before) {
				t.Error("a refused restore wrote rows")
			}
		})
	}
}

// addThemeVersion gives the document's template a second version whose default theme is themeB.
func (e *browserEnv) addThemeVersion(documentID string) {
	e.t.Helper()
	id := e.store.documents[documentID].TemplateID
	next := e.store.templateVersions[templateVersionKey{id, 1}]
	next.Version, next.DefaultThemeJSON = 2, themeB
	e.store.templateVersions[templateVersionKey{id, 2}] = next
}

const (
	customFont = "Newsreader"
	withAccent = `{"colors":{"accent":"#000000"}}`
	withCustom = `{"fonts":{"body":"Newsreader"}}`
)

func overridesField(json string) string { return `"theme_overrides":` + json + `,` }

// wantLook requires a revision's stored look to be overrides applied to defaults.
func (e *browserEnv) wantLook(documentID string, version, templateVersion int, defaults, overrides string) {
	e.t.Helper()
	doc, rev := e.store.documents[documentID], e.revision(documentID, version)
	want, err := domain.MergeThemeWithFonts(defaults, overrides, append(domain.BundledFontFamilies, customFont), false)
	if err != nil {
		e.t.Fatal(err)
	}
	if doc.TemplateVersion != templateVersion || rev.TemplateVersion != templateVersion ||
		doc.ThemeOverridesJSON != overrides || rev.ThemeOverridesJSON != overrides || rev.ThemeSnapshotJSON != want {
		e.t.Errorf("v%d: template %d/%d overrides %s/%s\ntheme %s\n want %s", version, doc.TemplateVersion,
			rev.TemplateVersion, doc.ThemeOverridesJSON, rev.ThemeOverridesJSON, rev.ThemeSnapshotJSON, want)
	}
}

func TestBrowserSaveAppliesThemeOverridesAndTemplateVersion(t *testing.T) {
	env := newBrowserEnv(t)
	env.renderer.fonts = append(env.renderer.fonts, domain.FontFamily{Family: customFont, Source: domain.FontCustom})
	id := must(t)(env.create(liveBody("k1", overridesField(withCustom)))).Document.ID
	env.wantLook(id, 1, 1, themeA, withCustom)
	env.addThemeVersion(id)

	must(t)(env.append(id, appendBody("k2", 1, 1, "")))
	env.wantLook(id, 2, 1, themeA, withCustom)
	must(t)(env.append(id, appendBody("k3", 2, 2, overridesField(withAccent))))
	env.wantLook(id, 3, 1, themeA, withAccent)
	upgraded := must(t)(env.append(id, appendBody("k4", 3, 3, `"template_version":2,`)))
	env.wantLook(id, 4, 2, themeB, withAccent)
	must(t)(env.append(id, appendBody("k5", 4, 4, overridesField("{}"))))
	env.wantLook(id, 5, 2, themeB, "{}")

	// A stale save starts from its base, and what it supplies wins.
	must(t)(env.append(id, appendBody("k6", 1, 5, `"template_version":2,`)))
	env.wantLook(id, 6, 2, themeB, withCustom)
	must(t)(env.append(id, appendBody("k7", 1, 6, overridesField("{}"))))
	env.wantLook(id, 7, 1, themeA, "{}")

	copied := must(t)(env.copy(id, `{"request_key":"k8","base_version":1,"title":"Beta","template_version":2,`+keptContent()+`}`))
	env.wantLook(copied.Document.ID, 1, 2, themeB, withCustom)
	copied = must(t)(env.copy(id, `{"request_key":"k9","base_version":1,"title":"Beta",`+overridesField(withAccent)+keptContent()+`}`))
	env.wantLook(copied.Document.ID, 1, 1, themeA, withAccent)

	replayed := must(t)(env.append(id, appendBody("k4", 3, 3, `"template_version":2,`)))
	if replayed.Revision.ID != upgraded.Revision.ID || replayed.Revision.Version != 4 {
		t.Errorf("replay = %+v, want %+v", replayed.Revision, upgraded.Revision)
	}
}

func TestBrowserSaveRefusesBadThemeChoices(t *testing.T) {
	env := newBrowserEnv(t)
	env.renderer.fonts = append(env.renderer.fonts, domain.FontFamily{Family: customFont, Source: domain.FontCustom})
	id := must(t)(env.create(liveBody("k1", overridesField(withCustom)))).Document.ID
	env.addThemeVersion(id)

	before := env.store.storedState()
	_, err := env.append(id, appendBody("k2", 1, 1, `"template_version":3,`))
	env.refused(before, err, domain.ErrNotFound, "template_version")
	_, err = env.create(liveBody("k2", overridesField(`{"fonts":{"heading":"Gone"}}`)))
	env.refused(before, err, domain.ErrInvalidInput, "theme_overrides.fonts.heading")

	env.renderer.fonts = env.renderer.fonts[:len(env.renderer.fonts)-1]
	for name, save := range map[string]func() (domain.SaveResumeResult, error){
		"append": func() (domain.SaveResumeResult, error) { return env.append(id, appendBody("k2", 1, 1, "")) },
		"copy": func() (domain.SaveResumeResult, error) {
			return env.copy(id, `{"request_key":"k2","base_version":1,"title":"Beta",`+keptContent()+`}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := save()
			env.refused(before, err, domain.ErrInvalidInput, "theme.fonts.body")
		})
	}
	// Restore brings back a frozen look without checking it; export refuses it instead.
	must(t)(env.app.RestoreBrowserResume(t.Context(), env.session, id, "1", []byte(`{"request_key":"k3","expected_version":1}`)))

	doc := env.store.documents[id]
	doc.ThemeOverridesJSON = `{"colors":{"accent":"red"}}`
	env.store.documents[id] = doc
	before = env.store.storedState()
	_, err = env.append(id, appendBody("k4", 2, 2, `"template_version":2,`))
	env.refused(before, err, domain.ErrInvalidInput, "theme_overrides")
}

func TestBrowserSaveReplaysWithoutTheFontList(t *testing.T) {
	env := newBrowserEnv(t)
	first := must(t)(env.create(liveBody("k1", "")))
	env.renderer.fontsErr = errors.New("typst is gone")

	replayed := must(t)(env.create(liveBody("k1", "")))
	if replayed.Revision.ID != first.Revision.ID {
		t.Errorf("replay = %+v", replayed.Revision)
	}
	before := env.store.storedState()
	_, err := env.create(liveBody("k2", ""))
	env.refused(before, err, env.renderer.fontsErr, "")
}

func TestSaveResumeChecksInheritedFonts(t *testing.T) {
	env := newBrowserEnv(t)
	env.renderer.fonts = append(env.renderer.fonts, domain.FontFamily{Family: customFont, Source: domain.FontCustom})
	id := must(t)(env.create(liveBody("k1", overridesField(withCustom)))).Document.ID
	save := func(version int) error {
		_, err := env.app.SaveResume(t.Context(), env.auth, []byte(fmt.Sprintf(
			`{"schema_version":1,"document_id":%q,"expected_version":%d,"title":"Acme",%s}`, id, version, selectWork(""))))
		env.now = env.now.Add(time.Minute)
		return err
	}
	env.now = env.now.Add(time.Minute)
	if err := save(1); err != nil {
		t.Fatalf("custom font refused: %v", err)
	}
	env.renderer.fonts = env.renderer.fonts[:len(env.renderer.fonts)-1]
	before := env.store.storedState()
	env.refused(before, save(2), domain.ErrInvalidInput, "theme.fonts.body")
}

func TestSaveResumeReplaysWithoutTheFontList(t *testing.T) {
	env := newSaveEnv(t, Options{})
	renderer := env.app.renderer.(*fakeRenderer)
	input := createInput(`"idempotency_key":"once",`)
	_, first := env.mustSave(input)
	renderer.fontsErr = errors.New("typst is gone")

	if _, replayed := env.mustSave(input); string(replayed) != string(first) {
		t.Errorf("replay = %s", replayed)
	}
	before := env.store.storedState()
	_, _, err := env.save(createInput(`"idempotency_key":"twice",`))
	if !errors.Is(err, renderer.fontsErr) || !reflect.DeepEqual(env.store.storedState(), before) {
		t.Errorf("new save without fonts = %v", err)
	}
}
