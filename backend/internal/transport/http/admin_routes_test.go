package httptransport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"
)

const testBase = "http://app.test:8090"

var sameOrigin = map[string]string{"Origin": testBase}

func (e *authTestEnv) login(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	w := doJSON(e.handler, http.MethodPost, testBase+"/api/v1/auth/login",
		`{"username":"`+username+`","password":"`+password+`"}`, sameOrigin)
	if w.Code != http.StatusOK {
		t.Fatalf("login %s status = %d, body = %s", username, w.Code, w.Body)
	}
	c := findCookie(w, sessionCookieName)
	if c == nil {
		t.Fatalf("login %s issued no cookie", username)
	}
	return c
}

type userDTO struct {
	ID                 string  `json:"id"`
	Username           string  `json:"username"`
	Role               string  `json:"role"`
	MustChangePassword bool    `json:"must_change_password"`
	CanEditTemplates   bool    `json:"can_edit_templates"`
	DisabledAt         *string `json:"disabled_at"`
	CreatedAt          string  `json:"created_at"`
}

func TestAdminCreateUserReturnsTemporaryPasswordOnce(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	admin := env.login(t, "admin", "admin-secret-password")

	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users",
		`{"username":"demo","can_edit_templates":true}`, sameOrigin, admin)
	if w.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var created struct {
		User              userDTO `json:"user"`
		TemporaryPassword string  `json:"temporary_password"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.User.Username != "demo" || created.User.Role != "user" || !created.User.MustChangePassword ||
		!created.User.CanEditTemplates || created.User.DisabledAt != nil || created.User.ID == "" || created.User.CreatedAt == "" {
		t.Errorf("created user = %+v", created.User)
	}
	if len(created.TemporaryPassword) < 12 {
		t.Fatalf("temporary password too short: %d", len(created.TemporaryPassword))
	}
	for _, r := range created.TemporaryPassword {
		if r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r)) {
			t.Fatalf("temporary password has non letter/digit %q", r)
		}
	}
	if strings.Contains(env.logs.String(), created.TemporaryPassword) {
		t.Error("temporary password was logged")
	}

	// The member signs in with it and is gated.
	member := env.login(t, "demo", created.TemporaryPassword)
	me := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, member)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"must_change_password":true`) {
		t.Errorf("/auth/me = %d %s", me.Code, me.Body)
	}

	// The list never exposes a hash or password and orders by creation.
	list := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, admin)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", list.Code, list.Body)
	}
	if strings.Contains(list.Body.String(), "password_hash") || strings.Contains(list.Body.String(), created.TemporaryPassword) {
		t.Errorf("list leaks credentials: %s", list.Body)
	}
	var listed struct {
		Users []userDTO `json:"users"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Users) != 2 || listed.Users[0].Username != "admin" || listed.Users[1].Username != "demo" {
		t.Errorf("listed users = %+v", listed.Users)
	}
}

func TestAdminCreateUserFailures(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	admin := env.login(t, "admin", "admin-secret-password")
	create := func(body string) *httptest.ResponseRecorder {
		return doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users", body, sameOrigin, admin)
	}

	if w := create(`{"username":"demo"}`); w.Code != http.StatusCreated {
		t.Fatalf("first create = %d %s", w.Code, w.Body)
	}

	dup := create(`{"username":"demo"}`)
	assertError(t, dup, http.StatusConflict, "conflict")
	var dupBody APIError
	_ = json.Unmarshal(dup.Body.Bytes(), &dupBody)
	if len(dupBody.Details) != 1 || dupBody.Details[0].Field != "username" || dupBody.Message != "That username is already taken" {
		t.Errorf("duplicate body = %+v", dupBody)
	}
	if strings.Contains(dup.Body.String(), "temporary_password") {
		t.Error("duplicate response carried a password")
	}

	for name, body := range map[string]string{
		"uppercase":     `{"username":"Demo"}`,
		"too short":     `{"username":"ab"}`,
		"missing":       `{}`,
		"unknown field": `{"username":"fresh","role":"admin"}`,
	} {
		t.Run(name, func(t *testing.T) {
			assertError(t, create(body), http.StatusBadRequest, "invalid_input")
		})
	}

	// A rejected request created nothing.
	list := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, admin)
	if strings.Contains(list.Body.String(), `"fresh"`) {
		t.Error("request with an unknown field created a user")
	}
}

func TestAdminRoutesAreAdminOnlyAndGated(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.createMember(t, "member", "member-secret-password", false)
	env.createMember(t, "gated", "gated-secret-password", true)

	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous list = %d, want 401", w.Code)
	}
	if w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users", `{"username":"x1x"}`, sameOrigin); w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous create = %d, want 401", w.Code)
	}

	for _, who := range []struct{ name, password string }{{"member", "member-secret-password"}, {"gated", "gated-secret-password"}} {
		c := env.login(t, who.name, who.password)
		assertError(t, doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, c), http.StatusForbidden, "forbidden")
		assertError(t, doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users", `{"username":"intruder"}`, sameOrigin, c), http.StatusForbidden, "forbidden")
	}
	admin := env.login(t, "admin", "admin-secret-password")
	if strings.Contains(doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, admin).Body.String(), "intruder") {
		t.Error("a non-admin created a user")
	}

	// Cross-site create is rejected before it can mint a credential.
	cross := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users", `{"username":"csrf"}`,
		map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}, admin)
	assertError(t, cross, http.StatusForbidden, "forbidden")
}

func TestGateExemptRoutesWorkForTemporaryPasswordSession(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.createMember(t, "gated", "gated-secret-password", true)
	c := env.login(t, "gated", "gated-secret-password")

	gate := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/_test/user-only", "", nil, c)
	assertError(t, gate, http.StatusForbidden, "forbidden")
	var gateBody APIError
	_ = json.Unmarshal(gate.Body.Bytes(), &gateBody)
	if len(gateBody.Details) != 1 || gateBody.Details[0].Field != "must_change_password" {
		t.Errorf("gate details = %+v, want field must_change_password", gateBody.Details)
	}
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, c); w.Code != http.StatusOK {
		t.Errorf("/auth/me = %d", w.Code)
	}

	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"gated-secret-password","new_password":"a-brand-new-password"}`, sameOrigin, c)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change-password = %d %s", w.Code, w.Body)
	}
	// The same session now passes the gate.
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/_test/user-only", "", nil, c); w.Code != http.StatusOK {
		t.Errorf("user-only after change = %d %s", w.Code, w.Body)
	}
	if w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/logout", "", sameOrigin, c); w.Code != http.StatusNoContent {
		t.Errorf("logout = %d", w.Code)
	}
}

func TestChangePasswordRevokesOtherSessionsKeepsCurrent(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.createMember(t, "member", "member-secret-password", false)
	current := env.login(t, "member", "member-secret-password")
	other := env.login(t, "member", "member-secret-password")
	admin := env.login(t, "admin", "admin-secret-password")

	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"member-secret-password","new_password":"a-brand-new-password"}`, sameOrigin, current)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change-password = %d %s", w.Code, w.Body)
	}
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, current); w.Code != http.StatusOK {
		t.Errorf("current session after change = %d, want 200", w.Code)
	}
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, other); w.Code != http.StatusUnauthorized {
		t.Errorf("other session after change = %d, want 401", w.Code)
	}
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, admin); w.Code != http.StatusOK {
		t.Errorf("admin session after member change = %d, want 200", w.Code)
	}
	// Old password no longer signs in; the new one does.
	old := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/login",
		`{"username":"member","password":"member-secret-password"}`, sameOrigin)
	if old.Code != http.StatusUnauthorized {
		t.Errorf("old password login = %d, want 401", old.Code)
	}
	env.login(t, "member", "a-brand-new-password")
}

func TestChangePasswordValidation(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.createMember(t, "member", "member-secret-password", true)
	c := env.login(t, "member", "member-secret-password")

	cases := map[string]struct{ body, field string }{
		"wrong current": {`{"current_password":"nope-nope-nope","new_password":"a-brand-new-password"}`, "current_password"},
		"short new":     {`{"current_password":"member-secret-password","new_password":"short"}`, "new_password"},
		"same":          {`{"current_password":"member-secret-password","new_password":"member-secret-password"}`, "new_password"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password", tc.body, sameOrigin, c)
			assertError(t, w, http.StatusBadRequest, "invalid_input")
			var body APIError
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if len(body.Details) != 1 || body.Details[0].Field != tc.field {
				t.Errorf("details = %+v, want field %s", body.Details, tc.field)
			}
		})
	}
	// A wrong current password is 400, never 401, and the session stays valid and gated.
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, c); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"must_change_password":true`) {
		t.Errorf("session after rejected changes = %d %s", w.Code, w.Body)
	}

	// Missing both fields, and unauthenticated.
	assertError(t, doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password", `{}`, sameOrigin, c), http.StatusBadRequest, "invalid_input")
	anon := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"x","new_password":"a-brand-new-password"}`, sameOrigin)
	assertError(t, anon, http.StatusUnauthorized, "unauthorized")
}

func TestAdminCanChangeOwnPassword(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	admin := env.login(t, "admin", "admin-secret-password")
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"admin-secret-password","new_password":"a-brand-new-password"}`, sameOrigin, admin)
	if w.Code != http.StatusNoContent {
		t.Fatalf("admin change-password = %d %s", w.Code, w.Body)
	}
	env.login(t, "admin", "a-brand-new-password")
}

func TestLogoutWorksWhileGated(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.createMember(t, "gated", "gated-secret-password", true)
	c := env.login(t, "gated", "gated-secret-password")

	if w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/logout", "", sameOrigin, c); w.Code != http.StatusNoContent {
		t.Fatalf("gated logout = %d %s", w.Code, w.Body)
	}
	if w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/auth/me", "", nil, c); w.Code != http.StatusUnauthorized {
		t.Errorf("session after logout = %d, want 401", w.Code)
	}
}

func TestCreateUserRejectsKeysThatOnlyMatchCaseInsensitively(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	admin := env.login(t, "admin", "admin-secret-password")

	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/admin/users", `{"Username":"casey"}`, sameOrigin, admin)
	assertError(t, w, http.StatusBadRequest, "invalid_input")
	if strings.Contains(doJSON(env.handler, http.MethodGet, testBase+"/api/v1/admin/users", "", nil, admin).Body.String(), `"casey"`) {
		t.Error("a case-variant key created a user")
	}
}
