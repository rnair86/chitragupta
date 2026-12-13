package httptransport

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type apiTokenDTO struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Scopes     []string `json:"scopes"`
	ExpiresAt  *string  `json:"expires_at"`
	LastUsedAt *string  `json:"last_used_at"`
	CreatedAt  string   `json:"created_at"`
}

type listTokensDTO struct {
	Tokens                 []apiTokenDTO `json:"tokens"`
	ProfileTokenTTLSeconds int           `json:"profile_token_ttl_seconds"`
}

type createTokenDTO struct {
	Token     apiTokenDTO `json:"token"`
	Plaintext string      `json:"plaintext"`
}

func TestTokenRoutesAuthRoleGateAndCrossOrigin(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := t.Context()

	// Unauthenticated -> 401
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := doJSON(env.handler, method, testBase+"/api/v1/tokens", `{"name":"x","scopes":["read"]}`, sameOrigin)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s status = %d, body = %s", method, w.Code, w.Body)
		}
	}

	// Admin -> 403 without minting
	admin := env.login(t, "admin", "admin-secret-password")
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, admin)
	if w.Code != http.StatusForbidden {
		t.Fatalf("admin GET status = %d, body = %s", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/tokens", `{"name":"admin","scopes":["read"]}`, sameOrigin, admin)
	if w.Code != http.StatusForbidden {
		t.Fatalf("admin POST status = %d, body = %s", w.Code, w.Body)
	}

	// Gated member -> 403 with must_change_password
	_, tempPass, err := env.app.CreateMemberWithTemporaryPassword(ctx, "gatedtok", false)
	if err != nil {
		t.Fatal(err)
	}
	gated := env.login(t, "gatedtok", tempPass)
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, gated)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"must_change_password"`) {
		t.Fatalf("gated GET status = %d, body = %s", w.Code, w.Body)
	}

	// Active member with bad Origin on POST and DELETE -> 403
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
		`{"current_password":"`+tempPass+`","new_password":"member-new-password-1"}`, sameOrigin, gated)
	if w.Code != http.StatusNoContent {
		t.Fatalf("change-password = %d %s", w.Code, w.Body)
	}
	badOrigin := map[string]string{"Origin": "http://evil.example"}
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/tokens", `{"name":"x","scopes":["read"]}`, badOrigin, gated)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d, body = %s", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodDelete, testBase+"/api/v1/tokens/01960a3e-c000-7e00-8000-000000000501", "", badOrigin, gated)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin DELETE status = %d, body = %s", w.Code, w.Body)
	}
}

func TestTokenRoutesLifecycleValidationAndIsolation(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ctx := t.Context()

	createActiveMember := func(username, password string) *http.Cookie {
		t.Helper()
		_, tempPass, err := env.app.CreateMemberWithTemporaryPassword(ctx, username, false)
		if err != nil {
			t.Fatal(err)
		}
		cookie := env.login(t, username, tempPass)
		w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/auth/change-password",
			`{"current_password":"`+tempPass+`","new_password":"`+password+`"}`, sameOrigin, cookie)
		if w.Code != http.StatusNoContent {
			t.Fatalf("change-password %s = %d %s", username, w.Code, w.Body)
		}
		return cookie
	}

	alice := createActiveMember("alice", "alice-secret-password")
	bob := createActiveMember("bob", "bob-secret-password")

	// Empty list reports configured profile_token_ttl_seconds (86400 default).
	w := doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, alice)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /tokens = %d %s", w.Code, w.Body)
	}
	var listResp listTokensDTO
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Tokens) != 0 || listResp.ProfileTokenTTLSeconds != 86400 {
		t.Fatalf("initial GET /tokens = %+v", listResp)
	}

	// Create Tailoring token (documents:write implies read, no expiry).
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/tokens",
		`{"name":"Claude Code - Workstation","scopes":["documents:write"]}`, sameOrigin, alice)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /tokens = %d %s", w.Code, w.Body)
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	var created createTokenDTO
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Plaintext, "cgt_") {
		t.Fatalf("plaintext %q missing cgt_ prefix", created.Plaintext)
	}
	if !slices.Equal(created.Token.Scopes, []string{"read", "documents:write"}) {
		t.Fatalf("scopes = %v, want [read documents:write]", created.Token.Scopes)
	}
	if created.Token.ExpiresAt != nil {
		t.Fatalf("expected nil expires_at, got %v", *created.Token.ExpiresAt)
	}

	// Create profile:write token with omitted expiry -> defaults to 24h.
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/tokens",
		`{"name":"Importer","scopes":["profile:write"]}`, sameOrigin, alice)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST profile:write = %d %s", w.Code, w.Body)
	}
	var createdImp createTokenDTO
	if err := json.Unmarshal(w.Body.Bytes(), &createdImp); err != nil {
		t.Fatal(err)
	}
	if createdImp.Token.ExpiresAt == nil {
		t.Fatal("expected expires_at for profile:write token")
	}
	createdAt, _ := time.Parse(time.RFC3339, createdImp.Token.CreatedAt)
	expiresAt, _ := time.Parse(time.RFC3339, *createdImp.Token.ExpiresAt)
	if expiresAt.Sub(createdAt) != 24*time.Hour {
		t.Fatalf("profile:write expiry delta = %v, want 24h", expiresAt.Sub(createdAt))
	}

	// Validation errors -> 400 invalid_input (including int64 duration overflow inputs).
	for label, body := range map[string]string{
		"excessive profile ttl":   `{"name":"Too Long","scopes":["profile:write"],"expires_in_seconds":86401}`,
		"unknown scope":           `{"name":"Bad Scope","scopes":["read","admin"]}`,
		"empty scopes":            `{"name":"No Scope","scopes":[]}`,
		"empty name":              `{"name":"   ","scopes":["read"]}`,
		"non-positive expiry":     `{"name":"Zero","scopes":["read"],"expires_in_seconds":0}`,
		"negative expiry":         `{"name":"Negative","scopes":["read"],"expires_in_seconds":-1}`,
		"over 365 days":           `{"name":"Too Many Days","scopes":["read"],"expires_in_seconds":31536001}`,
		"overflow positive 18e9":  `{"name":"Overflow1","scopes":["read"],"expires_in_seconds":18446744074}`,
		"overflow positive 2^55":  `{"name":"Overflow2","scopes":["read"],"expires_in_seconds":36028797018967568}`,
		"overflow negative -2^55": `{"name":"Overflow3","scopes":["read"],"expires_in_seconds":-36028797018960368}`,
	} {
		w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/tokens", body, sameOrigin, alice)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_input"`) {
			t.Errorf("%s: status=%d body=%s, want 400 invalid_input", label, w.Code, w.Body)
		}
	}

	// List returns metadata only (no plaintext), and isolates Bob.
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, alice)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /tokens alice = %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), created.Plaintext) || strings.Contains(w.Body.String(), domain.HashAPIToken(created.Plaintext)) {
		t.Fatalf("GET /tokens leaked plaintext or hash: %s", w.Body)
	}
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, bob)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /tokens bob = %d %s", w.Code, w.Body)
	}
	var bobList listTokensDTO
	if err := json.Unmarshal(w.Body.Bytes(), &bobList); err != nil {
		t.Fatal(err)
	}
	if len(bobList.Tokens) != 0 {
		t.Fatalf("bob saw tokens: %+v", bobList.Tokens)
	}

	// Bob cannot revoke Alice's token -> 404.
	w = doJSON(env.handler, http.MethodDelete, testBase+"/api/v1/tokens/"+created.Token.ID, "", sameOrigin, bob)
	if w.Code != http.StatusNotFound {
		t.Fatalf("bob revoke = %d %s, want 404", w.Code, w.Body)
	}

	// Active token authenticates before revocation.
	if _, err := env.app.AuthenticateAPIToken(ctx, created.Plaintext); err != nil {
		t.Fatalf("AuthenticateAPIToken before revoke = %v, want nil", err)
	}

	// Alice revokes her token -> 204; second revoke -> 404; list drops it; credential is rejected.
	w = doJSON(env.handler, http.MethodDelete, testBase+"/api/v1/tokens/"+created.Token.ID, "", sameOrigin, alice)
	if w.Code != http.StatusNoContent {
		t.Fatalf("alice revoke = %d %s, want 204", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodDelete, testBase+"/api/v1/tokens/"+created.Token.ID, "", sameOrigin, alice)
	if w.Code != http.StatusNotFound {
		t.Fatalf("alice second revoke = %d %s, want 404", w.Code, w.Body)
	}
	w = doJSON(env.handler, http.MethodGet, testBase+"/api/v1/tokens", "", nil, alice)
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Tokens) != 1 || listResp.Tokens[0].ID != createdImp.Token.ID {
		t.Fatalf("alice list after revoke = %+v, want only importer token", listResp.Tokens)
	}
	if _, err := env.app.AuthenticateAPIToken(ctx, created.Plaintext); err == nil {
		t.Fatal("AuthenticateAPIToken after revoke succeeded, want unauthorized error")
	}
	stored, err := env.store.APITokenByHash(ctx, domain.HashAPIToken(created.Plaintext))
	if err != nil || stored.RevokedAt == nil {
		t.Fatalf("expected revoked row on digest lookup, got (%+v, %v)", stored, err)
	}
}
