package httptransport

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

// activeMember enrolls a member past the password gate and returns their ID and session cookie.
func (e *authTestEnv) activeMember(t *testing.T, username string) (string, *http.Cookie) {
	t.Helper()
	user, temporary, err := e.app.CreateMemberWithTemporaryPassword(t.Context(), username, false)
	if err != nil {
		t.Fatal(err)
	}
	cookie := e.login(t, username, temporary)
	w := doJSON(e.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"`+temporary+`","new_password":"member-new-password-1"}`, sameOrigin, cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change-password = %d %s", w.Code, w.Body)
	}
	return user.ID, cookie
}

// saveResume saves as userID the way the agent does.
func (e *authTestEnv) saveResume(t *testing.T, userID, args string) domain.SaveResumeResult {
	t.Helper()
	ctx := t.Context()
	_, plaintext, err := e.app.CreateAPIToken(ctx, userID, app.CreateTokenInput{Name: "Agent", Scopes: []string{"documents:write"}})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := e.app.AuthenticateAPIToken(ctx, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := e.app.SaveResume(ctx, auth, []byte(args))
	if err != nil {
		t.Fatal(err)
	}
	var result domain.SaveResumeResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDocumentRoutesListAndRead(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), templates.Builtins()); err != nil {
		t.Fatal(err)
	}
	ownerID, owner := env.activeMember(t, "owner")
	_, other := env.activeMember(t, "other")

	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/documents", "", nil, owner)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"documents":[]}` {
		t.Fatalf("empty list = %d %s", w.Code, w.Body)
	}

	saved := env.saveResume(t, ownerID, `{"schema_version":1,"title":"Private Title","jd_text":"<b>SECRET JD</b>","content":{"sections":[]}}`)
	id := saved.Document.ID

	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/documents", "", nil, owner)
	var list domain.DocumentList
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list = %d %s", w.Code, w.Body)
	}
	if len(list.Documents) != 1 || list.Documents[0].ID != id || list.Documents[0].Title != "Private Title" ||
		strings.Contains(w.Body.String(), "SECRET JD") {
		t.Errorf("list = %s", w.Body)
	}

	for _, query := range []string{"", "?version=1"} {
		w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/documents/"+id+query, "", nil, owner)
		var view domain.DocumentView
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK {
			t.Fatalf("get %q = %d %s", query, w.Code, w.Body)
		}
		var content struct {
			Document struct {
				Title string `json:"title"`
			} `json:"document"`
		}
		if err := json.Unmarshal(view.Revision.Content, &content); err != nil {
			t.Fatal(err)
		}
		if view.Document.JDText != "<b>SECRET JD</b>" || view.Revision.Version != 1 || len(view.Revisions) != 1 ||
			content.Document.Title != "Private Title" || len(view.Revision.Theme) == 0 {
			t.Errorf("get %q = %s", query, w.Body)
		}
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}

	admin := env.login(t, "admin", "admin-secret-password")
	tests := []struct {
		name, path string
		cookies    []*http.Cookie
		status     int
		code       string
		field      string
	}{
		{"signed out list", "", nil, http.StatusUnauthorized, "unauthorized", ""},
		{"signed out get", "/" + id, nil, http.StatusUnauthorized, "unauthorized", ""},
		{"admin list", "", []*http.Cookie{admin}, http.StatusForbidden, "forbidden", ""},
		{"admin get", "/" + id, []*http.Cookie{admin}, http.StatusForbidden, "forbidden", ""},
		{"another member", "/" + id, []*http.Cookie{other}, http.StatusNotFound, "not_found", ""},
		{"unknown id", "/" + domain.NewID(), []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"not an id", "/nope", []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"unknown version", "/" + id + "?version=9", []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"version blank", "/" + id + "?version=", []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"version zero", "/" + id + "?version=0", []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"version text", "/" + id + "?version=abc", []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"version fraction", "/" + id + "?version=1.5", []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"unknown query", "/" + id + "?rev=1", []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "rev"},
	}
	for _, tt := range tests {
		w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/documents"+tt.path, "", nil, tt.cookies...)
		var body APIError
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %s", tt.name, w.Body)
		}
		field := ""
		if len(body.Details) > 0 {
			field = body.Details[0].Field
		}
		// REST 404 carries no details (errors.v1 section 2).
		if tt.status == http.StatusNotFound && strings.Contains(w.Body.String(), "details") {
			t.Errorf("%s has details: %s", tt.name, w.Body)
		}
		if w.Code != tt.status || body.Code != tt.code || field != tt.field {
			t.Errorf("%s = %d %s, want %d %s on %q", tt.name, w.Code, w.Body, tt.status, tt.code, tt.field)
		}
		if strings.Contains(w.Body.String(), "Private Title") || strings.Contains(w.Body.String(), "SECRET JD") {
			t.Errorf("%s reveals content: %s", tt.name, w.Body)
		}
	}
	if strings.Contains(env.logs.String(), "SECRET JD") || strings.Contains(env.logs.String(), "Private Title") {
		t.Error("document text reached the logs")
	}
}

func TestDocumentRoutesAcceptThemeChoicesAndReturnThem(t *testing.T) {
	env := newBrowserEnv(t, nil)
	owner := newBrowserMember(t, env, "owner")
	themed := func(body, extra string) string { return "{" + extra + body[1:] }

	id := owner.save(t, "", themed(owner.live("k1"), `"theme_overrides":{"page":{"paper":"a4"}},`), http.StatusCreated).Document.ID
	owner.save(t, "/"+id+"/revisions", themed(owner.appendBody("k2", 1, 1), `"template_version":1,"theme_overrides":{},`), http.StatusOK)
	owner.save(t, "/"+id+"/copy", themed(owner.copyBody("k3"), `"template_version":1,`), http.StatusCreated)

	status, body := owner.post("", themed(owner.live("k4"), `"template_version":1,`))
	wantError(t, "template_version on create", status, body, http.StatusBadRequest, "invalid_input", "template_version")
	status, body = owner.post("/"+id+"/revisions", themed(owner.appendBody("k5", 2, 2), `"template_version":99,`))
	wantError(t, "unknown template_version", status, body, http.StatusNotFound, "not_found", "")
	status, body = owner.post("", themed(owner.live("k6"), `"theme_overrides":{"fonts":{"body":"Gone"}},`))
	wantError(t, "missing font", status, body, http.StatusBadRequest, "invalid_input", "theme_overrides.fonts.body")

	w := doJSON(env.handler, http.MethodGet, documentsPath+"/"+id+"?version=1", "", nil, owner.cookie)
	for _, want := range []string{`"latest_version":1`, `"theme_overrides":{}`, `"theme_overrides":{"page":{"paper":"a4"}}`,
		`"template_default_theme":{`, `"toolchain_stale":false`} {
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("get = %d %s, want %s", w.Code, w.Body, want)
		}
	}
	w = doJSON(env.handler, http.MethodGet, documentsPath, "", nil, owner.cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"latest_version":1`) {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
}
