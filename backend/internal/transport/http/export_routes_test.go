package httptransport

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

type exportBody struct {
	DownloadURL string `json:"download_url"`
	ExpiresAt   string `json:"expires_at"`
}

// exportEnv returns an env with one owner who has saved a two-revision resume.
func exportEnv(t *testing.T) (env *authTestEnv, docID string, owner *http.Cookie, ownerID string) {
	t.Helper()
	env = newAuthTestEnv(t, false, 50, nil)
	env.renderer.fonts = []domain.FontFamily{{Family: "Source Sans 3", Source: domain.FontBundled}}
	if _, err := env.app.SyncBuiltinTemplates(t.Context(), templates.Builtins()); err != nil {
		t.Fatal(err)
	}
	ownerID, owner = env.activeMember(t, "owner")
	saved := env.saveResume(t, ownerID, `{"schema_version":1,"title":"Acme","content":{"sections":[]}}`)
	env.saveResume(t, ownerID, `{"schema_version":1,"document_id":"`+saved.Document.ID+`","expected_version":1,"title":"Acme","content":{"sections":[]}}`)
	return env, saved.Document.ID, owner, ownerID
}

func TestExportReturnsASignedLinkForTheSavedRevision(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	for _, tt := range []struct{ name, body, version string }{
		{"empty body is the latest", "", "2"},
		{"empty object is the latest", `{}`, "2"},
		{"explicit older version", `{"version":1}`, "1"},
	} {
		w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", tt.body, sameOrigin, owner)
		var out exportBody
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", tt.name, w.Code, w.Body)
		}
		if !strings.HasPrefix(out.DownloadURL, "http://app.test:8090/dl/") || out.ExpiresAt == "" {
			t.Errorf("%s body = %s", tt.name, w.Body)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s Cache-Control = %q", tt.name, got)
		}
		_, path, _ := strings.Cut(out.DownloadURL, "http://app.test:8090")
		if d := get(env.handler, testBase+path); d.Code != http.StatusOK || d.Body.String() != "%PDF-1.7 stored bytes" {
			t.Errorf("%s download = %d %q", tt.name, d.Code, d.Body)
		}
	}
	// Three exports of two revisions compile each revision once.
	if env.renderer.calls != 2 {
		t.Errorf("compiles = %d, want 2", env.renderer.calls)
	}
}

func TestExportRejections(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	_, other := env.activeMember(t, "other")
	admin := env.login(t, "admin", "admin-secret-password")
	tests := []struct {
		name, path, body string
		cookies          []*http.Cookie
		status           int
		code, field      string
	}{
		{"signed out", id, `{}`, nil, http.StatusUnauthorized, "unauthorized", ""},
		{"admin", id, `{}`, []*http.Cookie{admin}, http.StatusForbidden, "forbidden", ""},
		{"another member", id, `{}`, []*http.Cookie{other}, http.StatusNotFound, "not_found", ""},
		{"unknown document", domain.NewID(), `{}`, []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"not an id", "nope", `{}`, []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"unknown version", id, `{"version":9}`, []*http.Cookie{owner}, http.StatusNotFound, "not_found", ""},
		{"version zero", id, `{"version":0}`, []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"version text", id, `{"version":"1"}`, []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"version fraction", id, `{"version":1.5}`, []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "version"},
		{"unknown field", id, `{"include_file":true}`, []*http.Cookie{owner}, http.StatusBadRequest, "invalid_input", "include_file"},
	}
	for _, tt := range tests {
		w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+tt.path+"/export", tt.body, sameOrigin, tt.cookies...)
		var body APIError
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %s", tt.name, w.Body)
		}
		field := ""
		if len(body.Details) > 0 {
			field = body.Details[0].Field
		}
		if tt.status == http.StatusNotFound && strings.Contains(w.Body.String(), "details") {
			t.Errorf("%s has details: %s", tt.name, w.Body)
		}
		if w.Code != tt.status || body.Code != tt.code || field != tt.field {
			t.Errorf("%s = %d %s, want %d %s on %q", tt.name, w.Code, w.Body, tt.status, tt.code, tt.field)
		}
	}
	if env.renderer.calls != 0 {
		t.Errorf("rejected requests compiled %d times", env.renderer.calls)
	}
}

func TestExportRefusesACrossOriginPostWithoutRendering(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`,
		map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}, owner)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"forbidden"`) {
		t.Errorf("cross-origin = %d %s", w.Code, w.Body)
	}
	if env.renderer.calls != 0 {
		t.Errorf("a cross-origin POST compiled %d times", env.renderer.calls)
	}
}

func TestExportAnswersRateLimitedAndBusyWithRetryAfter(t *testing.T) {
	env, id, owner, ownerID := exportEnv(t)
	env.renderer.err = domain.Busy(7)
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`, sameOrigin, owner)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "7" ||
		!strings.Contains(w.Body.String(), `"code":"busy"`) || !strings.Contains(w.Body.String(), `"retry_after_s":7`) {
		t.Errorf("busy = %d %v %s", w.Code, w.Header(), w.Body)
	}

	for env.app.AllowRender(t.Context(), ownerID) == nil {
	}
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`, sameOrigin, owner)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" ||
		!strings.Contains(w.Body.String(), `"code":"rate_limited"`) || !strings.Contains(w.Body.String(), `"retry_after_s"`) {
		t.Errorf("rate limited = %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestExportRefusesAnUncachedRevisionWithAMissingFont(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	env.renderer.fonts = []domain.FontFamily{{Family: "Lato", Source: domain.FontBundled}}
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`, sameOrigin, owner)
	var body APIError
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("export = %d %s", w.Code, w.Body)
	}
	if w.Code != http.StatusInternalServerError || body.Code != domain.CodeRenderFailed ||
		body.Message != "The document could not be rendered" || len(body.Details) != 1 ||
		body.Details[0].Category != string(domain.RenderMissingFont) ||
		body.Details[0].Message != `font family "Source Sans 3" is not available` {
		t.Errorf("missing font = %d %s", w.Code, w.Body)
	}
	if env.renderer.calls != 0 {
		t.Errorf("missing font compiled %d times", env.renderer.calls)
	}

	// The refusal stored nothing: restoring the font compiles on the next export.
	env.renderer.fonts = []domain.FontFamily{{Family: "Source Sans 3", Source: domain.FontBundled}}
	w = doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`, sameOrigin, owner)
	if w.Code != http.StatusOK || env.renderer.calls != 1 {
		t.Errorf("after restoring the font: %d %s, compiles %d", w.Code, w.Body, env.renderer.calls)
	}
}

func TestExportServesAStoredArtifactAfterItsFrozenFontIsRemoved(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	first := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{"version":2}`, sameOrigin, owner)
	if first.Code != http.StatusOK || env.renderer.calls != 1 {
		t.Fatalf("first export = %d %s, compiles %d", first.Code, first.Body, env.renderer.calls)
	}
	env.renderer.fonts = nil
	second := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{"version":2}`, sameOrigin, owner)
	var out exportBody
	if second.Code != http.StatusOK || json.Unmarshal(second.Body.Bytes(), &out) != nil || out.DownloadURL == "" {
		t.Fatalf("stored export = %d %s", second.Code, second.Body)
	}
	_, path, _ := strings.Cut(out.DownloadURL, "http://app.test:8090")
	if d := get(env.handler, testBase+path); d.Code != http.StatusOK || d.Body.String() != "%PDF-1.7 stored bytes" {
		t.Errorf("download = %d %q", d.Code, d.Body)
	}
	if env.renderer.calls != 1 {
		t.Errorf("stored export compiled again: %d calls", env.renderer.calls)
	}
}

func TestExportAnswersARenderFailureWithOnlyItsCategory(t *testing.T) {
	env, id, owner, _ := exportEnv(t)
	env.renderer.err = domain.RenderFailed(domain.RenderTimeout)
	w := doJSON(env.handler, http.MethodPost, testBase+"/api/v1/documents/"+id+"/export", `{}`, sameOrigin, owner)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":"render_failed"`) ||
		!strings.Contains(w.Body.String(), `"category":"timeout"`) {
		t.Errorf("render failure = %d %s", w.Code, w.Body)
	}
}
