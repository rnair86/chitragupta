package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type authTestEnv struct {
	handler  http.Handler
	store    *sqlite.Store
	app      *app.App
	hasher   domain.PasswordHasher
	logs     *bytes.Buffer
	renderer *fakeRenderer
}

func newAuthTestEnv(t *testing.T, cookieSecure bool, loginRate int, trusted []netip.Prefix) *authTestEnv {
	t.Helper()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "chitragupta.db")
	store, err := sqlite.Open(ctx, dbPath, sqlite.Options{Version: "v0.1.0"})
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	hasher := argon2.New()
	renderer := &fakeRenderer{}
	application := app.NewWithOptions(store, hasher, app.Options{
		SessionTTL: 720 * time.Hour,
		LoginRate:  loginRate,
		Renderer:   renderer,
		BaseURL:    "http://app.test:8090",
	})
	if err := application.LoadSigningKey(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "admin-secret-password"
	}); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := NewHandler(Config{
		BaseURL:        &url.URL{Scheme: "http", Host: "app.test:8090"},
		TrustedProxies: trusted,
		Version:        "v0.1.0",
		Logger:         logger,
		App:            application,
		CookieSecure:   cookieSecure,
		Ready:          store.Ready,
		extraAPIRoutes: registerTestUserOnlyRoute,
	})
	return &authTestEnv{
		handler:  handler,
		store:    store,
		app:      application,
		hasher:   hasher,
		logs:     &logs,
		renderer: renderer,
	}
}

func registerTestUserOnlyRoute(api huma.API, guards *sessionGuards) {
	type userOnlyOutput struct {
		Body struct {
			Username string `json:"username"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "test-user-only",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/_test/user-only",
		Middlewares: huma.Middlewares{guards.requireSession(false, domain.RoleUser)},
	}, func(ctx context.Context, _ *struct{}) (*userOnlyOutput, error) {
		auth, _ := authSessionFromContext(ctx)
		out := &userOnlyOutput{}
		out.Body.Username = auth.User.Username
		return out, nil
	})
}

func (e *authTestEnv) createMember(t *testing.T, username, password string, mustChange bool) {
	t.Helper()
	ctx := t.Context()
	hash, err := e.hasher.Hash(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	err = e.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateUser(ctx, domain.User{
			ID:                 domain.NewID(),
			Username:           username,
			PasswordHash:       hash,
			Role:               domain.RoleUser,
			MustChangePassword: mustChange,
			CreatedAt:          time.Now().UTC(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func doJSON(handler http.Handler, method, target, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var rBody io.Reader
	if body != "" {
		rBody = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rBody)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAuthLoginMeLogoutAndCookieFlags(t *testing.T) {
	for _, secure := range []bool{false, true} {
		name := "cookie_secure=false"
		if secure {
			name = "cookie_secure=true"
		}
		t.Run(name, func(t *testing.T) {
			env := newAuthTestEnv(t, secure, 10, nil)

			w := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
				`{"username":"admin","password":"admin-secret-password"}`,
				map[string]string{"Origin": "http://app.test:8090"})
			if w.Code != http.StatusOK {
				t.Fatalf("login status = %d, body = %s", w.Code, w.Body)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
			c := findCookie(w, sessionCookieName)
			if c == nil || c.Value == "" {
				t.Fatalf("missing %s cookie", sessionCookieName)
			}
			if c.Path != "/" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != secure {
				t.Errorf("cookie flags = %+v, want Path=/ HttpOnly SameSite=Lax Secure=%v", c, secure)
			}

			var me struct {
				ID                 string `json:"id"`
				Username           string `json:"username"`
				Role               string `json:"role"`
				MustChangePassword bool   `json:"must_change_password"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil {
				t.Fatal(err)
			}
			if me.ID == "" || me.Username != "admin" || me.Role != "admin" || me.MustChangePassword {
				t.Errorf("login body = %+v", me)
			}

			// GET /auth/me with cookie succeeds.
			wMe := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/auth/me", "", nil, c)
			if wMe.Code != http.StatusOK {
				t.Fatalf("/auth/me status = %d, body = %s", wMe.Code, wMe.Body)
			}

			// POST /auth/logout clears cookie and revokes session.
			wOut := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/logout", "",
				map[string]string{"Origin": "http://app.test:8090"}, c)
			if wOut.Code != http.StatusNoContent {
				t.Fatalf("/auth/logout status = %d, body = %s", wOut.Code, wOut.Body)
			}
			cleared := findCookie(wOut, sessionCookieName)
			if cleared == nil || cleared.MaxAge >= 0 || cleared.Secure != secure || !cleared.HttpOnly {
				t.Errorf("cleared cookie = %+v", cleared)
			}

			// Reusing revoked cookie returns 401.
			wAfter := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/auth/me", "", nil, c)
			assertError(t, wAfter, http.StatusUnauthorized, "unauthorized")
		})
	}
}

func TestUserOnlyRouteAndMustChangePasswordGate(t *testing.T) {
	env := newAuthTestEnv(t, false, 10, nil)
	env.createMember(t, "member", "member-secret-password", false)
	env.createMember(t, "gated", "gated-secret-password", true)

	// Admin gets 403 on user-only route.
	wAdmin := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"admin","password":"admin-secret-password"}`, nil)
	adminCookie := findCookie(wAdmin, sessionCookieName)
	wAdminCall := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/_test/user-only", "", nil, adminCookie)
	assertError(t, wAdminCall, http.StatusForbidden, "forbidden")

	// Regular user gets 200 on user-only route.
	wUser := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"member","password":"member-secret-password"}`, nil)
	userCookie := findCookie(wUser, sessionCookieName)
	wUserCall := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/_test/user-only", "", nil, userCookie)
	if wUserCall.Code != http.StatusOK {
		t.Fatalf("member user-only status = %d, body = %s", wUserCall.Code, wUserCall.Body)
	}

	// Gated user (must_change_password=true) can call /auth/me, but gets 403 gate on user-only route.
	wGated := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"gated","password":"gated-secret-password"}`, nil)
	gatedCookie := findCookie(wGated, sessionCookieName)
	if wMe := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/auth/me", "", nil, gatedCookie); wMe.Code != http.StatusOK {
		t.Fatalf("gated /auth/me status = %d", wMe.Code)
	}
	wGatedCall := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/_test/user-only", "", nil, gatedCookie)
	assertError(t, wGatedCall, http.StatusForbidden, "forbidden")
	var gateBody APIError
	_ = json.Unmarshal(wGatedCall.Body.Bytes(), &gateBody)
	if len(gateBody.Details) != 1 || gateBody.Details[0].Field != "must_change_password" {
		t.Errorf("gate details = %+v, want field must_change_password", gateBody.Details)
	}
}

func TestCrossOriginAndValidationAndThrottleErrors(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	env := newAuthTestEnv(t, false, 2, trusted)

	// Cross-site POST rejected with 403 forbidden and no cookie.
	wCross := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"admin","password":"admin-secret-password"}`,
		map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"})
	assertError(t, wCross, http.StatusForbidden, "forbidden")
	if findCookie(wCross, sessionCookieName) != nil {
		t.Error("cross-site login issued a cookie")
	}

	// Malformed JSON -> 400 invalid_input without details.
	wBadJSON := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login", `{"username":`, nil)
	assertError(t, wBadJSON, http.StatusBadRequest, "invalid_input")
	var badJSONBody APIError
	_ = json.Unmarshal(wBadJSON.Body.Bytes(), &badJSONBody)
	if len(badJSONBody.Details) != 0 {
		t.Errorf("malformed JSON details = %+v, want omitted", badJSONBody.Details)
	}

	// Huma 422 validation error (uppercase username) remapped to 400 invalid_input with field.
	wUpper := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"Admin","password":"admin-secret-password"}`, nil)
	assertError(t, wUpper, http.StatusBadRequest, "invalid_input")
	var upperBody APIError
	_ = json.Unmarshal(wUpper.Body.Bytes(), &upperBody)
	if len(upperBody.Details) == 0 || upperBody.Details[0].Field != "username" {
		t.Errorf("uppercase username details = %+v, want field username", upperBody.Details)
	}

	// Unknown JSON field rejected as 400 invalid_input with field set.
	wUnknown := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		`{"username":"admin","password":"admin-secret-password","extra":true}`, nil)
	assertError(t, wUnknown, http.StatusBadRequest, "invalid_input")

	// Wrong method on known route -> 405 method_not_allowed with Allow header.
	wMethod := doJSON(env.handler, http.MethodGet, "http://app.test:8090/api/v1/auth/login", "", nil)
	assertError(t, wMethod, http.StatusMethodNotAllowed, "method_not_allowed")
	if !strings.Contains(wMethod.Header().Get("Allow"), http.MethodPost) {
		t.Errorf("Allow = %q, want POST", wMethod.Header().Get("Allow"))
	}

	// Runtime docs/openapi pages are disabled.
	for _, p := range []string{"/docs", "/openapi.json", "/api/v1/docs", "/api/v1/openapi.json", "/schemas/APIError.json"} {
		w := doJSON(env.handler, http.MethodGet, "http://app.test:8090"+p, "", nil)
		// Missing paths with a file extension 404 like the API (CHIT-47); the rest get the SPA page.
		if strings.HasPrefix(p, "/api/v1/") || strings.HasSuffix(p, ".json") {
			assertError(t, w, http.StatusNotFound, "not_found")
		} else if strings.Contains(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("runtime doc route %s returned JSON %d", p, w.Code)
		}
	}

	// Throttle via trusted proxy X-Forwarded-For returns 429 rate_limited + Retry-After + details.
	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "http://app.test:8090/api/v1/auth/login",
			strings.NewReader(`{"username":"admin","password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100.77")
		req.RemoteAddr = "10.0.0.5:12345"
		w := httptest.NewRecorder()
		env.handler.ServeHTTP(w, req)
		if i < 2 {
			assertError(t, w, http.StatusUnauthorized, "unauthorized")
			continue
		}
		assertError(t, w, http.StatusTooManyRequests, "rate_limited")
		if w.Header().Get("Retry-After") == "" {
			t.Error("missing Retry-After header on 429")
		}
		var rlBody APIError
		_ = json.Unmarshal(w.Body.Bytes(), &rlBody)
		if len(rlBody.Details) != 1 || rlBody.Details[0].RetryAfterS == nil || *rlBody.Details[0].RetryAfterS < 1 {
			t.Errorf("429 details = %+v, want retry_after_s", rlBody.Details)
		}
	}

	// Streamed oversized body (>1 MB, ContentLength=-1) returns 413 invalid_input.
	reqBig := httptest.NewRequest(http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"`+strings.Repeat("a", maxBodyBytes+10)+`"}`))
	reqBig.Header.Set("Content-Type", "application/json")
	reqBig.ContentLength = -1
	wBig := httptest.NewRecorder()
	env.handler.ServeHTTP(wBig, reqBig)
	assertError(t, wBig, http.StatusRequestEntityTooLarge, "invalid_input")

	// Cross-site POST with oversized declared Content-Length returns 403 (cross-origin before 413) with no-store.
	wCrossBig := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		strings.Repeat("a", maxBodyBytes+10),
		map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"})
	assertError(t, wCrossBig, http.StatusForbidden, "forbidden")
	if got := wCrossBig.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("403 Cache-Control = %q, want no-store", got)
	}

	// Non-JSON Content-Type is remapped to 400 invalid_input (never 415).
	reqText := httptest.NewRequest(http.MethodPost, "http://app.test:8090/api/v1/auth/login", strings.NewReader("plain"))
	reqText.Header.Set("Content-Type", "text/plain")
	wText := httptest.NewRecorder()
	env.handler.ServeHTTP(wText, reqText)
	assertError(t, wText, http.StatusBadRequest, "invalid_input")

	// Missing required fields preserve field names in details[] and omit $schema.
	wMissing := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/login", `{}`, nil)
	assertError(t, wMissing, http.StatusBadRequest, "invalid_input")
	if strings.Contains(wMissing.Body.String(), "$schema") {
		t.Errorf("error body leaked $schema: %s", wMissing.Body)
	}
	var missingBody APIError
	_ = json.Unmarshal(wMissing.Body.Bytes(), &missingBody)
	if len(missingBody.Details) != 2 {
		t.Errorf("missing fields details = %+v, want 2 field errors", missingBody.Details)
	}

	// Logout without cookie returns 401 unauthorized.
	wNoCookieOut := doJSON(env.handler, http.MethodPost, "http://app.test:8090/api/v1/auth/logout", "", nil)
	assertError(t, wNoCookieOut, http.StatusUnauthorized, "unauthorized")

	// Empty password returns 401 unauthorized (not 400) from a fresh IP.
	reqEmpty := httptest.NewRequest(http.MethodPost, "http://app.test:8090/api/v1/auth/login",
		strings.NewReader(`{"username":"nobody","password":""}`))
	reqEmpty.Header.Set("Content-Type", "application/json")
	reqEmpty.RemoteAddr = "198.51.100.200:5000"
	wEmpty := httptest.NewRecorder()
	env.handler.ServeHTTP(wEmpty, reqEmpty)
	assertError(t, wEmpty, http.StatusUnauthorized, "unauthorized")
}

func TestOpenAPISpecExcludesTestRoutes(t *testing.T) {
	spec, err := OpenAPISpec()
	if err != nil {
		t.Fatalf("OpenAPISpec: %v", err)
	}
	text := string(spec)
	if !strings.Contains(text, `"/api/v1/auth/login"`) || !strings.Contains(text, `"/api/v1/auth/me"`) || !strings.Contains(text, `"/api/v1/auth/logout"`) {
		t.Errorf("OpenAPI spec missing expected auth routes")
	}
	if strings.Contains(text, "_test") {
		t.Errorf("OpenAPI spec must not include test-only routes")
	}
	if strings.Contains(text, `"$schema"`) {
		t.Errorf("OpenAPI spec must not advertise $schema links")
	}
}
