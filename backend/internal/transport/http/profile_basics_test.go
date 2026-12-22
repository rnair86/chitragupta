package httptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const basicsPath = testBase + "/api/v1/profile/basics"

type errorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details []struct {
		Field   string `json:"field"`
		Index   *int   `json:"index"`
		Message string `json:"message"`
	} `json:"details"`
}

func activeMember(t *testing.T, env *authTestEnv, username string) (domain.User, *http.Cookie) {
	t.Helper()
	user, tempPass, err := env.app.CreateMemberWithTemporaryPassword(t.Context(), username, false)
	if err != nil {
		t.Fatal(err)
	}
	cookie := env.login(t, username, tempPass)
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"`+tempPass+`","new_password":"member-password-123"}`, sameOrigin, cookie)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change-password = %d %s", w.Code, w.Body)
	}
	return user, cookie
}

func basicsBody(expected int, name string) string {
	return `{"expected_version":` + strconv.Itoa(expected) + `,"name":"` + name + `","title":" Data Engineer ","email":"jordan@example.com","phone":"",` +
		`"location":{"city":"Springfield","region":"IL","countryCode":"us"},` +
		`"links":[{"label":"Portfolio","url":"https://example.com/jordan"}],` +
		`"summary_variants":[{"name":"Default","headline":"Builds pipelines","summary":"First.\r\n\r\nSecond."}],` +
		`"custom":{"seeking":"Senior roles","monogram":"JE","big":9007199254740991,"tiny":1e-400}}`
}

func decodeBasics(t *testing.T, body []byte) profileDTO {
	t.Helper()
	var wrapper profileDTO
	if err := json.Unmarshal([]byte(`{"basics":`+string(body)+`}`), &wrapper); err != nil {
		t.Fatalf("decoding basics: %v: %s", err, body)
	}
	return wrapper
}

func TestPutBasicsSavesReloadsAndRecordsTheStartingProfileAndOneRevision(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	user, cookie := activeMember(t, env, "basicsput")

	w := doJSON(env.handler, http.MethodPut, basicsPath, basicsBody(0, "Jordan Example"), sameOrigin, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if !strings.Contains(w.Body.String(), `"big":9007199254740991`) || !strings.Contains(w.Body.String(), `"tiny":1e-400`) {
		t.Errorf("custom numbers not returned as written: %s", w.Body)
	}
	saved := decodeBasics(t, w.Body.Bytes()).Basics
	if saved.Version != 1 || saved.Title != "Data Engineer" || saved.Location.CountryCode != "US" ||
		len(saved.SummaryVariants) != 1 || saved.SummaryVariants[0].Summary != "First.\n\nSecond." || len(saved.SummaryVariants[0].ID) != 36 {
		t.Fatalf("saved basics = %+v", saved)
	}

	// Reload shows the value.
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, cookie)
	var reloaded profileDTO
	if err := json.Unmarshal(w.Body.Bytes(), &reloaded); err != nil {
		t.Fatal(err)
	}
	if reloaded.Basics.Name != "Jordan Example" || reloaded.Basics.Version != 1 {
		t.Fatalf("reload = %+v", reloaded.Basics)
	}
	first, err := env.store.LatestProfileRevision(t.Context(), user.ID)
	if err != nil || first.Version != 2 || first.CreatedBy != "user" {
		t.Fatalf("revision after first save = %+v, %v (version 1 is the starting profile)", first, err)
	}

	// Saving the same content again (with the variant id the server assigned) appends nothing.
	again := strings.Replace(basicsBody(1, "Jordan Example"), `"name":"Default"`, `"id":"`+saved.SummaryVariants[0].ID+`","name":"Default"`, 1)
	w = doJSON(env.handler, http.MethodPut, basicsPath, again, sameOrigin, cookie)
	if w.Code != http.StatusOK || decodeBasics(t, w.Body.Bytes()).Basics.Version != 1 {
		t.Fatalf("identical PUT = %d %s, want 200 at version 1", w.Code, w.Body)
	}
	if latest, _ := env.store.LatestProfileRevision(t.Context(), user.ID); latest.ID != first.ID {
		t.Errorf("identical save appended revision %d", latest.Version)
	}

	// A stale version is the shared 409 envelope and changes nothing.
	w = doJSON(env.handler, http.MethodPut, basicsPath, basicsBody(0, "Someone Else"), sameOrigin, cookie)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale PUT = %d %s", w.Code, w.Body)
	}
	var env409 errorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env409); err != nil {
		t.Fatal(err)
	}
	if env409.Code != "conflict" || len(env409.Details) != 1 || env409.Details[0].Field != "expected_version" || env409.Details[0].Index != nil {
		t.Errorf("409 body = %s", w.Body)
	}
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, cookie)
	if !strings.Contains(w.Body.String(), `"name":"Jordan Example"`) || !strings.Contains(w.Body.String(), `"version":1`) {
		t.Errorf("stale save changed basics: %s", w.Body)
	}
	if latest, _ := env.store.LatestProfileRevision(t.Context(), user.ID); latest.ID != first.ID {
		t.Errorf("stale save appended revision %d", latest.Version)
	}
}

func TestPutBasicsValidationEnvelope(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, cookie := activeMember(t, env, "basicsbad")
	valid := basicsBody(0, "Jordan Example")
	cases := []struct {
		name  string
		body  string
		field string
		index int // -1 for no index
	}{
		{"relative link url", strings.Replace(valid, `"links":[{"label":"Portfolio","url":"https://example.com/jordan"}]`,
			`"links":[{"label":"Portfolio","url":"https://example.com/jordan"},{"label":"Home","url":"/me"}]`, 1), "links.url", 1},
		{"missing link label", strings.Replace(valid, `"links":[{"label":"Portfolio","url":"https://example.com/jordan"}]`,
			`"links":[{"label":"Portfolio","url":"https://example.com/jordan"},{"url":"https://example.com"}]`, 1), "links.label", 1},
		{"unknown field", strings.Replace(valid, `"phone":""`, `"phone":"","nickname":"JJ"`, 1), "nickname", -1},
		{"missing phone", strings.Replace(valid, `"phone":"",`, ``, 1), "phone", -1},
		{"wrong type", strings.Replace(valid, `"name":"Jordan Example"`, `"name":7`, 1), "name", -1},
		{"custom integer too big", strings.Replace(valid, `"big":9007199254740991`, `"big":9007199254740993`, 1), "custom.big", -1},
		{"custom not an object", strings.Replace(valid, `"custom":{"seeking":"Senior roles","monogram":"JE","big":9007199254740991,"tiny":1e-400}`, `"custom":[1]`, 1), "custom", -1},
		{"email shape", strings.Replace(valid, `"jordan@example.com"`, `"jordan"`, 1), "email", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := doJSON(env.handler, http.MethodPut, basicsPath, tc.body, sameOrigin, cookie)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s", w.Code, w.Body)
			}
			var e errorEnvelope
			if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
				t.Fatal(err)
			}
			if e.Code != "invalid_input" || len(e.Details) == 0 {
				t.Fatalf("body = %s", w.Body)
			}
			d := e.Details[0]
			gotIndex := -1
			if d.Index != nil {
				gotIndex = *d.Index
			}
			if d.Field != tc.field || gotIndex != tc.index || d.Message == "" {
				t.Errorf("detail = %+v (index %d), want field %q index %d; body %s", d, gotIndex, tc.field, tc.index, w.Body)
			}
		})
	}
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/profile", "", nil, cookie)
	if !strings.Contains(w.Body.String(), `"version":0`) {
		t.Errorf("an invalid save was stored: %s", w.Body)
	}
}

func TestPutBasicsGuards(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	body := basicsBody(0, "Jordan Example")
	if w := doJSON(env.handler, http.MethodPut, basicsPath, body, sameOrigin); w.Code != http.StatusUnauthorized {
		t.Errorf("no session = %d %s", w.Code, w.Body)
	}
	admin := env.login(t, "admin", "admin-secret-password")
	if w := doJSON(env.handler, http.MethodPut, basicsPath, body, sameOrigin, admin); w.Code != http.StatusForbidden {
		t.Errorf("admin = %d %s", w.Code, w.Body)
	}
	_, cookie := activeMember(t, env, "basicsguard")
	w := doJSON(env.handler, http.MethodPut, basicsPath, body,
		map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}, cookie)
	if w.Code != http.StatusForbidden {
		t.Errorf("cross-site = %d %s", w.Code, w.Body)
	}
}

// hookStore lets a test change data or the user row read inside the app's write transaction,
// modelling a concurrent revocation, expiry, disable, gate flip or role change between the
// session middleware and the write.
type hookStore struct {
	domain.Store
	armed  bool
	before func(domain.Store)
	wrap   func(domain.Tx) domain.Tx
}

func (h *hookStore) arm(before func(domain.Store), wrap func(domain.Tx) domain.Tx) {
	h.armed, h.before, h.wrap = true, before, wrap
}

func (h *hookStore) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	if !h.armed {
		return h.Store.InTx(ctx, fn)
	}
	h.armed = false
	before, wrap := h.before, h.wrap
	h.before, h.wrap = nil, nil
	if before != nil {
		before(h.Store)
	}
	return h.Store.InTx(ctx, func(tx domain.Tx) error {
		if wrap != nil {
			tx = wrap(tx)
		}
		return fn(tx)
	})
}

type overrideUserTx struct {
	domain.Tx
	userID  string
	alter   func(*domain.User)
	missing bool
}

func (t overrideUserTx) UserByID(ctx context.Context, id string) (domain.User, error) {
	if id == t.userID && t.missing {
		return domain.User{}, domain.ErrNotFound
	}
	u, err := t.Tx.UserByID(ctx, id)
	if err == nil && id == t.userID {
		t.alter(&u)
	}
	return u, err
}

func newHookedAuthEnv(t *testing.T) (*authTestEnv, *hookStore) {
	t.Helper()
	var hook *hookStore
	env := newAuthTestEnvWithStore(t, false, 50, nil, func(base domain.Store) domain.Store {
		hook = &hookStore{Store: base}
		return hook
	})
	return env, hook
}

type sessionAfterMiddlewareCase struct {
	name          string
	arm           func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie)
	wantStatus    int
	wantCode      string
	wantMessage   string
	wantField     string
	wantDetailMsg string
}

func sessionAfterMiddlewareCases() []sessionAfterMiddlewareCase {
	return []sessionAfterMiddlewareCase{
		{
			name: "deleted session", wantStatus: http.StatusUnauthorized, wantCode: "unauthorized", wantMessage: "Sign in to continue",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				sessionID := auth.Session.ID
				hook.arm(func(base domain.Store) {
					if err := base.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteSession(ctx, sessionID) }); err != nil {
						t.Errorf("deleting session before transaction: %v", err)
					}
				}, nil)
			},
		},
		{
			name: "expired session", wantStatus: http.StatusUnauthorized, wantCode: "unauthorized", wantMessage: "Sign in to continue",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				sessionID, past := auth.Session.ID, time.Now().UTC().Add(-time.Minute)
				hook.arm(func(base domain.Store) {
					if err := base.InTx(ctx, func(tx domain.Tx) error { return tx.UpdateSessionExpiry(ctx, sessionID, past) }); err != nil {
						t.Errorf("expiring session before transaction: %v", err)
					}
				}, nil)
			},
		},
		{
			name: "removed account", wantStatus: http.StatusUnauthorized, wantCode: "unauthorized", wantMessage: "Sign in to continue",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				userID := auth.User.ID
				hook.arm(nil, func(tx domain.Tx) domain.Tx {
					return overrideUserTx{Tx: tx, userID: userID, missing: true}
				})
			},
		},
		{
			name: "disabled account", wantStatus: http.StatusUnauthorized, wantCode: "unauthorized", wantMessage: "Sign in to continue",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				userID := auth.User.ID
				hook.arm(nil, func(tx domain.Tx) domain.Tx {
					return overrideUserTx{Tx: tx, userID: userID, alter: func(u *domain.User) {
						at := time.Now().UTC()
						u.DisabledAt = &at
					}}
				})
			},
		},
		{
			name: "must change password", wantStatus: http.StatusForbidden, wantCode: "forbidden",
			wantMessage: "Change your password to continue", wantField: "must_change_password", wantDetailMsg: "A new password is required",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				userID := auth.User.ID
				user, err := env.store.UserByID(ctx, userID)
				if err != nil {
					t.Fatal(err)
				}
				hook.arm(func(base domain.Store) {
					if err := base.InTx(ctx, func(tx domain.Tx) error {
						return tx.UpdateUserPassword(ctx, userID, user.PasswordHash, true)
					}); err != nil {
						t.Errorf("setting must_change_password before transaction: %v", err)
					}
				}, nil)
			},
		},
		{
			name: "admin role", wantStatus: http.StatusForbidden, wantCode: "forbidden", wantMessage: "You do not have access to this",
			arm: func(t *testing.T, env *authTestEnv, hook *hookStore, cookie *http.Cookie) {
				ctx := t.Context()
				auth, err := env.app.AuthenticateSession(ctx, cookie.Value)
				if err != nil {
					t.Fatal(err)
				}
				userID := auth.User.ID
				hook.arm(nil, func(tx domain.Tx) domain.Tx {
					return overrideUserTx{Tx: tx, userID: userID, alter: func(u *domain.User) { u.Role = domain.RoleAdmin }}
				})
			},
		},
	}
}

func assertSessionAfterMiddlewareOutcome(t *testing.T, w *httptest.ResponseRecorder, tc sessionAfterMiddlewareCase) {
	t.Helper()
	if w.Code != tc.wantStatus {
		t.Fatalf("status = %d %s, want %d", w.Code, w.Body, tc.wantStatus)
	}
	var got errorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding error body %s: %v", w.Body, err)
	}
	if got.Code != tc.wantCode || got.Message != tc.wantMessage {
		t.Fatalf("body = %s, want code %q message %q", w.Body, tc.wantCode, tc.wantMessage)
	}
	if tc.wantField == "" {
		if len(got.Details) != 0 {
			t.Errorf("details = %+v, want none", got.Details)
		}
		return
	}
	if len(got.Details) != 1 || got.Details[0].Field != tc.wantField || got.Details[0].Message != tc.wantDetailMsg {
		t.Errorf("details = %+v, want one on %s with %q", got.Details, tc.wantField, tc.wantDetailMsg)
	}
}

func TestPutBasicsRechecksSessionInsideTheWrite(t *testing.T) {
	env, hook := newHookedAuthEnv(t)
	for i, tc := range sessionAfterMiddlewareCases() {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			user, cookie := activeMember(t, env, fmt.Sprintf("basicsrecheck%d", i))
			tc.arm(t, env, hook, cookie)

			w := doJSON(env.handler, http.MethodPut, basicsPath, basicsBody(0, "Blocked Save"), sameOrigin, cookie)
			assertSessionAfterMiddlewareOutcome(t, w, tc)

			profile, err := env.app.GetProfile(ctx, user.ID)
			if err != nil {
				t.Fatal(err)
			}
			if profile.Basics.Version != 0 || profile.Basics.Name != "" {
				t.Errorf("basics changed: %+v", profile.Basics)
			}
			page, err := env.app.ListProfileRevisions(ctx, user.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Revisions) != 0 {
				t.Errorf("revisions = %d, want 0", len(page.Revisions))
			}
		})
	}
}
