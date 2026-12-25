package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

const documentsPath = testBase + "/api/v1/documents"

// browserMember is an enrolled member with one profile entry to build resumes from.
type browserMember struct {
	env                *authTestEnv
	id                 string
	cookie             *http.Cookie
	sectionID, entryID string
}

func newBrowserMember(t *testing.T, env *authTestEnv, username string) browserMember {
	t.Helper()
	m := browserMember{env: env, sectionID: domain.NewID(), entryID: domain.NewID()}
	m.id, m.cookie = env.activeMember(t, username)
	ctx := t.Context()
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileSection(ctx, domain.ProfileSection{
			ID: m.sectionID, UserID: m.id, Slug: "projects-test", Title: "Projects", EntryType: domain.EntryTypeProject, Version: 1,
		}); err != nil {
			return err
		}
		return tx.CreateProfileEntry(ctx, domain.ProfileEntry{
			ID: m.entryID, UserID: m.id, SectionID: m.sectionID, EntryType: domain.EntryTypeProject, DisplayStyle: "full",
			Version: 1, UpdatedAt: time.Now().UTC(), Data: map[string]any{"name": "SECRET PROJECT"},
		})
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m browserMember) live(key string) string {
	return fmt.Sprintf(`{"request_key":%q,"title":"Private Title","jd_text":"SECRET JD","content":{"basics":{`+
		`"refresh_contact":true,"expected_contact":{"name":"","email":"","phone":"","location":{},"links":[],"custom":{}},`+
		`"refresh_introduction":true,"expected_introduction":{"headline":""}},"sections":[{"section_id":%q,`+
		`"refresh_title":true,"expected_section_title":"Projects","entries":[{"entry_id":%q,"refresh":true,`+
		`"expected_entry":{"display_style":"full","is_featured":false,"data":{"name":"SECRET PROJECT"}}}]}]}}`,
		key, m.sectionID, m.entryID)
}

func (m browserMember) kept() string {
	return fmt.Sprintf(`"content":{"basics":{"refresh_contact":false,"refresh_introduction":false},"sections":[`+
		`{"section_id":%q,"refresh_title":false,"entries":[{"entry_id":%q,"refresh":false}]}]}`, m.sectionID, m.entryID)
}

func (m browserMember) copyBody(key string) string {
	return fmt.Sprintf(`{"request_key":%q,"base_version":1,"title":"Copy",%s}`, key, m.kept())
}

func (m browserMember) appendBody(key string, base, expected int) string {
	return fmt.Sprintf(`{"request_key":%q,"base_version":%d,"expected_version":%d,"title":"Private Title",%s}`,
		key, base, expected, m.kept())
}

func (m browserMember) post(path, body string) (int, string) {
	w := doJSON(m.env.handler, http.MethodPost, documentsPath+path, body, sameOrigin, m.cookie)
	return w.Code, w.Body.String()
}

func (m browserMember) save(t *testing.T, path, body string, status int) domain.SaveResumeResult {
	t.Helper()
	w := doJSON(m.env.handler, http.MethodPost, documentsPath+path, body, sameOrigin, m.cookie)
	var result domain.SaveResumeResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != status {
		t.Fatalf("POST %s = %d %s, want %d", path, w.Code, w.Body, status)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	return result
}

func newBrowserEnv(t *testing.T, wrap func(domain.Store) domain.Store) *authTestEnv {
	t.Helper()
	env := newAuthTestEnvWithStore(t, false, 50, nil, wrap)
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), templates.Builtins()); err != nil {
		t.Fatal(err)
	}
	return env
}

// revisionCount is how many revisions the member's documents hold, to show that nothing was written.
func (m browserMember) revisionCount(t *testing.T) int {
	t.Helper()
	documents, err := m.env.store.ListDocuments(t.Context(), m.id)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, d := range documents {
		revisions, err := m.env.store.ListDocumentRevisions(t.Context(), m.id, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		total += len(revisions)
	}
	return total
}

func wantError(t *testing.T, name string, status int, body string, wantStatus int, code, field string) {
	t.Helper()
	var apiErr APIError
	if err := json.Unmarshal([]byte(body), &apiErr); err != nil {
		t.Fatalf("%s: %s", name, body)
	}
	got := ""
	if len(apiErr.Details) > 0 {
		got = apiErr.Details[0].Field
	}
	if status != wantStatus || apiErr.Code != code || got != field {
		t.Errorf("%s = %d %s, want %d %s on %q", name, status, body, wantStatus, code, field)
	}
}

func TestBrowserDocumentRoutesSaveAndReplay(t *testing.T) {
	env := newBrowserEnv(t, nil)
	owner := newBrowserMember(t, env, "owner")

	created := owner.save(t, "", owner.live("k1"), http.StatusCreated)
	if created.Outcome != domain.OutcomeCreated || created.Document.Version != 1 || created.Revision.CreatedBy != "user" ||
		created.Revision.APITokenID != nil {
		t.Fatalf("created = %+v", created)
	}
	id := created.Document.ID

	copied := owner.save(t, "/"+id+"/copy", owner.copyBody("k2"), http.StatusCreated)
	if copied.Outcome != domain.OutcomeCopied || copied.Document.ID == id || copied.Document.Version != 1 {
		t.Errorf("copied = %+v", copied)
	}

	body := owner.appendBody("k3", 1, 1)
	appended := owner.save(t, "/"+id+"/revisions", body, http.StatusOK)
	if appended.Outcome != domain.OutcomeAppended || appended.Revision.Version != 2 || appended.Revision.SourceProfileRevisionID != nil {
		t.Fatalf("appended = %+v", appended)
	}
	env.saveResume(t, owner.id, `{"schema_version":1,"document_id":"`+id+`","expected_version":2,"content":{"sections":[]}}`)

	before := owner.revisionCount(t)
	replayed := owner.save(t, "/"+id+"/revisions", body, http.StatusOK)
	if replayed.Document.Version != 3 || replayed.Revision.Version != 2 || replayed.Revision.ID != appended.Revision.ID {
		t.Errorf("replayed = %+v", replayed)
	}
	if again := owner.save(t, "", owner.live("k1"), http.StatusCreated); again.Revision.ID != created.Revision.ID {
		t.Errorf("replayed create = %+v", again)
	}
	status, got := owner.post("/"+id+"/revisions", strings.Replace(body, "Private Title", "Changed", 1))
	wantError(t, "reused key", status, got, http.StatusConflict, "idempotency_key_reused", "")

	status, got = owner.post("/"+id+"/revisions", owner.appendBody("k4", 1, 2))
	wantError(t, "stale head", status, got, http.StatusConflict, "conflict", "expected_version")
	status, got = owner.post("/"+id+"/revisions", strings.Replace(owner.appendBody("k5", 1, 3), `"title"`, `"jd_text":"new","title"`, 1))
	wantError(t, "stale jd_text", status, got, http.StatusBadRequest, "invalid_input", "jd_text")
	if after := owner.revisionCount(t); after != before {
		t.Errorf("revisions = %d, want %d", after, before)
	}

	// Another member using the same key gets their own document.
	other := newBrowserMember(t, env, "other")
	if theirs := other.save(t, "", other.live("k1"), http.StatusCreated); theirs.Document.ID == id {
		t.Errorf("replayed across members: %+v", theirs)
	}
	for _, secret := range []string{"SECRET JD", "SECRET PROJECT", "Private Title"} {
		if strings.Contains(env.logs.String(), secret) {
			t.Errorf("%s reached the logs", secret)
		}
	}
}

func TestBrowserDocumentRoutesRefuse(t *testing.T) {
	env := newBrowserEnv(t, nil)
	owner := newBrowserMember(t, env, "owner")
	other := newBrowserMember(t, env, "other")
	id := owner.save(t, "", owner.live("seed"), http.StatusCreated).Document.ID
	admin := env.login(t, "admin", "admin-secret-password")
	env.createMember(t, "gated", "member-password-1", true)
	gated := env.login(t, "gated", "member-password-1")

	ctx := t.Context()
	letter := domain.NewID()
	head, err := env.store.DocumentByID(ctx, owner.id, id)
	if err != nil {
		t.Fatal(err)
	}
	head.ID, head.Kind = letter, domain.DocumentCoverLetter
	if err := env.store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateDocument(ctx, head) }); err != nil {
		t.Fatal(err)
	}
	before := owner.revisionCount(t)

	routes := map[string]struct {
		path func(id string) string
		body string
	}{
		"create":  {func(string) string { return "" }, owner.live("k9")},
		"copy":    {func(id string) string { return "/" + id + "/copy" }, owner.copyBody("k9")},
		"append":  {func(id string) string { return "/" + id + "/revisions" }, owner.appendBody("k9", 1, 1)},
		"restore": {func(id string) string { return "/" + id + "/revisions/1/restore" }, restoreRevisionBody("k9", 1)},
	}
	for name, route := range routes {
		send := func(label, path, body string, headers map[string]string, status int, code, field string, cookies ...*http.Cookie) {
			t.Helper()
			w := doJSON(env.handler, http.MethodPost, documentsPath+path, body, headers, cookies...)
			wantError(t, name+" "+label, w.Code, w.Body.String(), status, code, field)
			if status == http.StatusNotFound && strings.Contains(w.Body.String(), "details") {
				t.Errorf("%s %s has details: %s", name, label, w.Body)
			}
		}
		path := route.path(id)
		send("anonymous", path, route.body, sameOrigin, http.StatusUnauthorized, "unauthorized", "")
		send("admin", path, route.body, sameOrigin, http.StatusForbidden, "forbidden", "", admin)
		send("gated", path, route.body, sameOrigin, http.StatusForbidden, "forbidden", "must_change_password", gated)
		send("cross-origin", path, route.body, map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"},
			http.StatusForbidden, "forbidden", "", owner.cookie)
		send("no member", path, route.body, map[string]string{"Origin": testBase, memberHeaderName: omitMember},
			http.StatusConflict, "conflict", "member", owner.cookie)
		send("wrong member", path, route.body, map[string]string{"Origin": testBase, memberHeaderName: other.id},
			http.StatusConflict, "conflict", "member", owner.cookie)
		send("unknown field", path, `{"nope":1,`+route.body[1:], sameOrigin, http.StatusBadRequest, "invalid_input", "nope", owner.cookie)
		if name == "create" {
			continue
		}
		send("foreign", path, route.body, sameOrigin, http.StatusNotFound, "not_found", "", other.cookie)
		send("unknown", route.path(domain.NewID()), route.body, sameOrigin, http.StatusNotFound, "not_found", "", owner.cookie)
		send("malformed", route.path("nope"), route.body, sameOrigin, http.StatusNotFound, "not_found", "", owner.cookie)
		send("cover letter", route.path(letter), route.body, sameOrigin, http.StatusBadRequest, "invalid_input", "document_id", owner.cookie)
		missing, body := path, strings.Replace(route.body, `"base_version":1`, `"base_version":9`, 1)
		if name == "restore" {
			missing = strings.Replace(path, "/revisions/1/", "/revisions/9/", 1)
		}
		send("missing base", missing, body, sameOrigin, http.StatusNotFound, "not_found", "", owner.cookie)
	}

	status, got := owner.post("", strings.Replace(owner.live("k9"), owner.entryID, other.entryID, 1))
	wantError(t, "foreign entry", status, got, http.StatusNotFound, "not_found", "")
	status, got = owner.post("", strings.Replace(owner.live("k9"), `"name":"SECRET PROJECT"`, `"name":"Old"`, 1))
	wantError(t, "changed source", status, got, http.StatusConflict, "conflict", "content.sections[0].entries[0]")

	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.SoftDeleteProfileEntry(ctx, owner.id, owner.entryID, 2, time.Now().UTC())
	}); err != nil {
		t.Fatal(err)
	}
	status, got = owner.post("", owner.live("k9"))
	wantError(t, "deleted entry", status, got, http.StatusConflict, "conflict", "content.sections[0].entries[0]")
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.SoftDeleteProfileSection(ctx, owner.id, owner.sectionID, 2, time.Now().UTC())
	}); err != nil {
		t.Fatal(err)
	}
	status, got = owner.post("", owner.live("k9"))
	wantError(t, "deleted section", status, got, http.StatusConflict, "conflict", "content.sections[0].title")

	if after := owner.revisionCount(t); after != before {
		t.Errorf("revisions = %d, want %d", after, before)
	}
}

func TestBrowserDocumentRoutesRecheckTheSessionInTheWrite(t *testing.T) {
	hook := &hookStore{}
	env := newBrowserEnv(t, func(s domain.Store) domain.Store { hook.Store = s; return hook })
	owner := newBrowserMember(t, env, "owner")

	hook.arm(func(s domain.Store) {
		ctx := t.Context()
		if err := s.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteUserSessions(ctx, owner.id) }); err != nil {
			t.Fatal(err)
		}
	}, nil)
	status, got := owner.post("", owner.live("k1"))
	wantError(t, "signed out mid-request", status, got, http.StatusUnauthorized, "unauthorized", "")
	if n := owner.revisionCount(t); n != 0 {
		t.Errorf("revisions = %d", n)
	}
}

// A retry of a restore that succeeded is re-checked too, before its key can replay it.
func TestBrowserDocumentRoutesRecheckTheSessionOnARestoreReplay(t *testing.T) {
	hook := &hookStore{}
	env := newBrowserEnv(t, func(s domain.Store) domain.Store { hook.Store = s; return hook })
	owner := newBrowserMember(t, env, "owner")
	id := owner.save(t, "", owner.live("k1"), http.StatusCreated).Document.ID
	path := "/" + id + "/revisions/1/restore"
	owner.save(t, path, restoreRevisionBody("k2", 1), http.StatusOK)

	hook.arm(func(s domain.Store) {
		ctx := t.Context()
		if err := s.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteUserSessions(ctx, owner.id) }); err != nil {
			t.Fatal(err)
		}
	}, nil)
	status, got := owner.post(path, restoreRevisionBody("k2", 1))
	wantError(t, "signed out mid-replay", status, got, http.StatusUnauthorized, "unauthorized", "")
	if n := owner.revisionCount(t); n != 2 {
		t.Errorf("revisions = %d, want 2", n)
	}
}

func restoreRevisionBody(key string, expected int) string {
	return fmt.Sprintf(`{"request_key":%q,"expected_version":%d}`, key, expected)
}

func TestBrowserDocumentRoutesRestore(t *testing.T) {
	env := newBrowserEnv(t, nil)
	owner := newBrowserMember(t, env, "owner")
	other := newBrowserMember(t, env, "other")
	created := owner.save(t, "", owner.live("k1"), http.StatusCreated)
	id := created.Document.ID
	owner.save(t, "/"+id+"/revisions", strings.Replace(owner.appendBody("k2", 1, 1), `"title":"Private Title"`,
		`"title":"Second Title","jd_text":"Head JD"`, 1), http.StatusOK)

	path := "/" + id + "/revisions/1/restore"
	restored := owner.save(t, path, restoreRevisionBody("k3", 2), http.StatusOK)
	if restored.Outcome != domain.OutcomeRestored || restored.Revision.Version != 3 || restored.Document.Title != "Private Title" {
		t.Fatalf("restored = %+v", restored)
	}
	head, err := env.store.DocumentByID(t.Context(), owner.id, id)
	if err != nil || head.JDText != "Head JD" || head.Version != 3 {
		t.Errorf("head = %+v, %v", head, err)
	}

	before := owner.revisionCount(t)
	if again := owner.save(t, path, restoreRevisionBody("k3", 2), http.StatusOK); again.Revision.ID != restored.Revision.ID {
		t.Errorf("replayed = %+v", again)
	}
	status, got := owner.post(path, restoreRevisionBody("k3", 3))
	wantError(t, "reused key", status, got, http.StatusConflict, "idempotency_key_reused", "")
	status, got = owner.post(path, restoreRevisionBody("k4", 2))
	wantError(t, "stale head", status, got, http.StatusConflict, "conflict", "expected_version")
	for _, version := range []string{"9", "0", "one"} {
		status, got = owner.post("/"+id+"/revisions/"+version+"/restore", restoreRevisionBody("k4", 3))
		wantError(t, "version "+version, status, got, http.StatusNotFound, "not_found", "")
		if strings.Contains(got, "details") {
			t.Errorf("version %s has details: %s", version, got)
		}
	}
	if after := owner.revisionCount(t); after != before {
		t.Errorf("revisions = %d, want %d", after, before)
	}

	// Another member cannot restore it, even with the owner's key.
	status, got = other.post(path, restoreRevisionBody("k3", 2))
	wantError(t, "foreign replay", status, got, http.StatusNotFound, "not_found", "")
}
