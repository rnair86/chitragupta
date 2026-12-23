package httptransport

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/app"
)

func TestMCPMountedBehindHostCrossOriginAndBearerAuth(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := t.Context()

	member, tempPass, err := env.app.CreateMemberWithTemporaryPassword(ctx, "mcpmember", false)
	if err != nil {
		t.Fatal(err)
	}
	cookie := env.login(t, "mcpmember", tempPass)

	_, token, err := env.app.CreateAPIToken(ctx, member.ID, app.CreateTokenInput{
		Name:   "MCP Mount Test",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}

	const initPayload = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"mount-test","version":"1.0"}}}`

	callMCP := func(method, url string, body string, headers map[string]string, c *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if c != nil {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		env.handler.ServeHTTP(w, req)
		return w
	}

	// 1. Mismatched Host -> 421 with no-store.
	w := callMCP(http.MethodPost, "http://evil.test/mcp", initPayload, map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusMisdirectedRequest || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("wrong host: status=%d cc=%q body=%s", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	}

	// 2. Wrong Origin -> 403 forbidden.
	w = callMCP(http.MethodPost, testBase+"/mcp", initPayload, map[string]string{
		"Origin":        "http://evil.example",
		"Authorization": "Bearer " + token,
	}, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"forbidden"`) {
		t.Fatalf("wrong origin: status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. GET /mcp -> 405 with Allow: POST.
	w = callMCP(http.MethodGet, testBase+"/mcp", "", map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET /mcp: status=%d Allow=%q body=%s", w.Code, w.Header().Get("Allow"), w.Body.String())
	}

	// 4. Cookie-only auth -> 401 unauthorized.
	w = callMCP(http.MethodPost, testBase+"/mcp", initPayload, sameOrigin, cookie)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"unauthorized"`) {
		t.Fatalf("cookie-only /mcp: status=%d body=%s", w.Code, w.Body.String())
	}

	// 5. Non-browser request (no Origin, no Sec-Fetch-Site) with valid Bearer -> 200 OK.
	w = callMCP(http.MethodPost, testBase+"/mcp", initPayload, map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"protocolVersion"`) {
		t.Fatalf("non-browser initialize: status=%d body=%s", w.Code, w.Body.String())
	}

	// 6. Approved Origin with valid Bearer -> 200 OK on get_profile.
	const getProfilePayload = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_profile","arguments":{"view":"summary"}}}`
	w = callMCP(http.MethodPost, testBase+"/mcp", getProfilePayload, map[string]string{
		"Origin":        testBase,
		"Authorization": "Bearer " + token,
	}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"view":"summary"`) {
		t.Fatalf("approved origin get_profile: status=%d body=%s", w.Code, w.Body.String())
	}

	// 7. A body over 1 MB, such as an oversized batch, is refused before MCP runs.
	batch := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"batch_upsert_profile_entries","arguments":{"schema_version":1,"entries":[{"data":{"name":"` +
		strings.Repeat("x", maxBodyBytes) + `"}}]}}}`
	w = callMCP(http.MethodPost, testBase+"/mcp", batch, map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), `"invalid_input"`) {
		t.Fatalf("oversized batch: status=%d body=%s", w.Code, w.Body.String())
	}
}
