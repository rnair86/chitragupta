package mcptransport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	mcptransport "github.com/rnair86/chitragupta/backend/internal/transport/mcp"
)

type testMCPEnv struct {
	app          *app.App
	store        *sqlite.Store
	handler      http.Handler
	logs         *bytes.Buffer
	alice        domain.User
	bob          domain.User
	admin        domain.User
	aliceSession domain.Session
	bobSession   domain.Session
	renderer     *fakeRenderer
}

func newTestMCPEnv(t *testing.T, opts ...mcptransport.Option) *testMCPEnv {
	t.Helper()
	return newTestMCPEnvWith(t, app.Options{}, opts...)
}

func newTestMCPEnvWith(t *testing.T, appOpts app.Options, opts ...mcptransport.Option) *testMCPEnv {
	t.Helper()
	ctx := t.Context()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "mcp.db"), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	renderer := &fakeRenderer{fonts: []domain.FontFamily{{Family: "Source Sans 3", Source: domain.FontBundled}}}
	appOpts.Renderer, appOpts.BaseURL = renderer, "http://app.test"
	application := app.NewWithOptions(store, argon2.New(), appOpts)
	if err := application.LoadSigningKey(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "admin-secret-password"
	}); err != nil {
		t.Fatal(err)
	}
	admin, err := store.UserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	alice, _, err := application.CreateMemberWithTemporaryPassword(ctx, "alice", false)
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := application.CreateMemberWithTemporaryPassword(ctx, "bob", false)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := mcptransport.NewHandler(mcptransport.Config{
		App:     application,
		Logger:  logger,
		Version: "test",
		RequestIDFromContext: func(context.Context) string {
			return "test-req-id"
		},
	}, opts...)

	return &testMCPEnv{
		app:      application,
		store:    store,
		handler:  handler,
		logs:     &logs,
		alice:    alice,
		bob:      bob,
		admin:    admin,
		renderer: renderer,
	}
}

// activateBrowserFixtures clears the browser password gate and adds active sessions for the two
// fixture members. Only tests whose setup uses the browser profile write methods call this; the
// shared env keeps alice and bob gated so MCP auth tests still exercise a gated member.
func (e *testMCPEnv) activateBrowserFixtures(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	err := e.store.InTx(ctx, func(tx domain.Tx) error {
		for _, member := range []struct {
			user    domain.User
			token   string
			session *domain.Session
		}{
			{e.alice, "alice-session-" + e.alice.ID, &e.aliceSession},
			{e.bob, "bob-session-" + e.bob.ID, &e.bobSession},
		} {
			current, err := tx.UserByID(ctx, member.user.ID)
			if err != nil {
				return err
			}
			if err := tx.UpdateUserPassword(ctx, member.user.ID, current.PasswordHash, false); err != nil {
				return err
			}
			sess := domain.Session{
				ID: domain.NewID(), UserID: member.user.ID, TokenHash: member.token,
				ExpiresAt: now.Add(time.Hour), CreatedAt: now,
			}
			if err := tx.CreateSession(ctx, sess); err != nil {
				return err
			}
			*member.session = sess
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func postMCP(handler http.Handler, token string, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://app.test/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`

func TestMCPAuthAndMethodRejections(t *testing.T) {
	env := newTestMCPEnv(t)
	ctx := t.Context()

	// Non-POST methods return 405 method_not_allowed with Allow: POST (HEAD has empty body).
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodHead} {
		req := httptest.NewRequest(method, "http://app.test/mcp", nil)
		w := httptest.NewRecorder()
		env.handler.ServeHTTP(w, req)
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /mcp status = %d, want 405", method, w.Code)
		}
		if got := w.Header().Get("Allow"); got != "POST" {
			t.Errorf("%s /mcp Allow = %q, want POST", method, got)
		}
		if method == http.MethodHead {
			if w.Body.Len() != 0 {
				t.Errorf("HEAD /mcp body = %q, want empty", w.Body.String())
			}
		} else if !strings.Contains(w.Body.String(), `"method_not_allowed"`) {
			t.Errorf("%s /mcp body = %s, want method_not_allowed", method, w.Body.String())
		}
	}

	// Missing auth, malformed auth, cookie-only auth, unknown token -> identical 401 unauthorized.
	loginRes, err := env.app.Login(ctx, "127.0.0.1", "admin", "admin-secret-password")
	if err != nil {
		t.Fatal(err)
	}
	for name, headers := range map[string]map[string]string{
		"missing auth":   nil,
		"basic auth":     {"Authorization": "Basic abc"},
		"empty bearer":   {"Authorization": "Bearer "},
		"cookie only":    {"Cookie": "chitragupta_session=" + loginRes.Token},
		"unknown token":  {"Authorization": "Bearer cgt_unknown_token_value"},
		"non-cgt bearer": {"Authorization": "Bearer " + loginRes.Token},
	} {
		w := postMCP(env.handler, "", initBody, headers)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, w.Code)
		}
		if !strings.Contains(w.Body.String(), `"code":"unauthorized"`) {
			t.Errorf("%s: body = %s, want unauthorized", name, w.Body.String())
		}
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Errorf("%s: Cache-Control = %q, want no-store", name, cc)
		}
	}

	// Valid member token (even with must_change_password=true) succeeds without Origin/Sec-Fetch-Site.
	storedAlice, err := env.store.UserByID(ctx, env.alice.ID)
	if err != nil || !storedAlice.MustChangePassword {
		t.Fatalf("fixture member must stay password-gated for this check: %+v, %v", storedAlice, err)
	}
	tok, plaintext, err := env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{
		Name:   "Read Token",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w := postMCP(env.handler, plaintext, initBody, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("valid token initialize = %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"protocolVersion"`) {
		t.Fatalf("unexpected initialize response: %s", w.Body.String())
	}

	// Revoked token -> 401.
	if err := env.app.RevokeAPIToken(ctx, env.alice.ID, tok.ID); err != nil {
		t.Fatal(err)
	}
	w = postMCP(env.handler, plaintext, initBody, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d, want 401", w.Code)
	}

	// Expired token -> 401.
	expPlain, expHash, err := domain.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateAPIToken(ctx, domain.APIToken{
			ID:        domain.NewID(),
			UserID:    env.alice.ID,
			Name:      "Expired",
			TokenHash: expHash,
			Scopes:    []domain.TokenScope{domain.ScopeRead},
			ExpiresAt: &past,
			CreatedAt: past.Add(-time.Hour),
		})
	}); err != nil {
		t.Fatal(err)
	}
	if w := postMCP(env.handler, expPlain, initBody, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d, want 401", w.Code)
	}

	// Disabled user -> 401.
	disabledPlain, disabledHash, err := domain.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	disabledAt := time.Now().UTC().Add(-time.Hour)
	disabledUser := domain.User{
		ID:           domain.NewID(),
		Username:     "disableduser",
		PasswordHash: "phc:unused",
		Role:         domain.RoleUser,
		DisabledAt:   &disabledAt,
		CreatedAt:    disabledAt,
	}
	if err := env.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, disabledUser); err != nil {
			return err
		}
		return tx.CreateAPIToken(ctx, domain.APIToken{
			ID:        domain.NewID(),
			UserID:    disabledUser.ID,
			Name:      "Disabled User Token",
			TokenHash: disabledHash,
			Scopes:    []domain.TokenScope{domain.ScopeRead},
			CreatedAt: disabledAt,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if w := postMCP(env.handler, disabledPlain, initBody, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("disabled user token status = %d, want 401", w.Code)
	}

	// Streaming body overflow (MaxBytesReader without Content-Length) -> 413 invalid_input.
	_, activePlain, err := env.app.CreateAPIToken(ctx, env.alice.ID, app.CreateTokenInput{
		Name:   "Active",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}
	oversized := strings.NewReader(strings.Repeat("x", (1<<20)+10))
	req := httptest.NewRequest(http.MethodPost, "http://app.test/mcp", oversized)
	req.ContentLength = -1 // simulate chunked / missing Content-Length
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+activePlain)
	w = httptest.NewRecorder()
	req.Body = http.MaxBytesReader(w, io.NopCloser(oversized), 1<<20)
	env.handler.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), `"invalid_input"`) {
		t.Fatalf("streaming overflow = %d %s, want 413 invalid_input", w.Code, w.Body.String())
	}

	// JSON-RPC batch arrays are rejected with 400 invalid_input (no header and 2025-03-26).
	const batchBody = `[{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}]`
	for name, hdrs := range map[string]map[string]string{
		"batch no protocol header": nil,
		"batch 2025-03-26":         {"Mcp-Protocol-Version": "2025-03-26"},
	} {
		bw := postMCP(env.handler, activePlain, batchBody, hdrs)
		if bw.Code != http.StatusBadRequest || !strings.Contains(bw.Body.String(), `"invalid_input"`) {
			t.Errorf("%s: status=%d body=%s, want 400 invalid_input", name, bw.Code, bw.Body.String())
		}
		if ct := bw.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("%s: Content-Type=%q, want application/json", name, ct)
		}
	}

	// Authenticated SDK/transport rejections return errors.v1 JSON without echoing request bytes.
	for name, tc := range map[string]struct {
		body    string
		headers map[string]string
		wantSt  int
	}{
		"empty body":           {body: "", wantSt: http.StatusBadRequest},
		"malformed json":       {body: `{SECRET-FRAGMENT`, wantSt: http.StatusBadRequest},
		"bad content-type":     {body: initBody, headers: map[string]string{"Content-Type": "text/plain"}, wantSt: http.StatusBadRequest},
		"bad accept":           {body: initBody, headers: map[string]string{"Accept": "application/json"}, wantSt: http.StatusBadRequest},
		"bad protocol version": {body: initBody, headers: map[string]string{"Mcp-Protocol-Version": "1999-01-01"}, wantSt: http.StatusBadRequest},
	} {
		rw := postMCP(env.handler, activePlain, tc.body, tc.headers)
		if rw.Code != tc.wantSt {
			t.Errorf("%s: status=%d, want %d (body=%s)", name, rw.Code, tc.wantSt, rw.Body.String())
		}
		if ct := rw.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("%s: Content-Type=%q, want application/json", name, ct)
		}
		if !strings.Contains(rw.Body.String(), `"code":"invalid_input"`) {
			t.Errorf("%s: body=%s, want invalid_input JSON envelope", name, rw.Body.String())
		}
		if strings.Contains(rw.Body.String(), "SECRET-FRAGMENT") {
			t.Errorf("%s: echoed request body fragment: %s", name, rw.Body.String())
		}
	}

	// Unknown tool name must never be logged verbatim (prevent log amplification / injection).
	hugeUnknownTool := "UNTRUSTED_" + strings.Repeat("Z", 500)
	_ = postMCP(env.handler, activePlain, `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"`+hugeUnknownTool+`","arguments":{}}}`, nil)

	// Logs must never contain raw Bearer tokens, cookies, or untrusted unknown tool names.
	logText := env.logs.String()
	for _, secret := range []string{plaintext, expPlain, disabledPlain, activePlain, loginRes.Token, hugeUnknownTool} {
		if strings.Contains(logText, secret) {
			t.Fatalf("MCP logs leaked secret/untrusted string %q: %s", secret, logText)
		}
	}
	if !strings.Contains(logText, `"tool":"(unknown)"`) {
		t.Fatalf("expected unknown tool to be logged as (unknown), got:\n%s", logText)
	}
	// Logs must record request_id, user_id, api_token_id, rpc_method, outcome, and duration.
	var sawInit bool
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec["rpc_method"] == "initialize" && rec["user_id"] == env.alice.ID && rec["api_token_id"] == tok.ID && rec["request_id"] == "test-req-id" {
			sawInit = true
		}
	}
	if !sawInit {
		t.Fatalf("expected structured MCP initialize log record with user_id/api_token_id/request_id, got:\n%s", logText)
	}
}
