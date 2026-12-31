package httptransport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const previewPath = testBase + "/api/v1/documents/preview"

// preview is the member's live draft as a preview request.
func (m browserMember) preview(draftID, extra string) string {
	body := m.live("unused")
	body = strings.Replace(body, `"request_key":"unused"`, fmt.Sprintf(`"draft_id":%q%s`, draftID, extra), 1)
	return strings.Replace(body, `"jd_text":"SECRET JD",`, "", 1)
}

type previewAnswer struct {
	Pages                []string       `json:"pages"`
	PageCount            int            `json:"page_count"`
	Theme                map[string]any `json:"theme"`
	TemplateDefaultTheme map[string]any `json:"template_default_theme"`
	Template             struct {
		ID         string `json:"id"`
		BuiltinKey string `json:"builtin_key"`
		Name       string `json:"name"`
		Version    int    `json:"version"`
	} `json:"template"`
}

func TestPreviewRouteReturnsPagesAndWritesNothing(t *testing.T) {
	env := newBrowserEnv(t, nil)
	m := newBrowserMember(t, env, "previewer")
	w := doJSON(env.handler, http.MethodPost, previewPath, m.preview("d", ""), sameOrigin, m.cookie)
	var got previewAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", w.Code, w.Body)
	}
	if got.PageCount != 1 || len(got.Pages) != 1 || got.Pages[0] != "<svg/>" || got.Theme["theme_version"] == nil ||
		got.TemplateDefaultTheme["theme_version"] == nil || got.Template.BuiltinKey != "resume-classic" ||
		got.Template.Version < 1 || got.Template.ID == "" || got.Template.Name == "" {
		t.Errorf("answer = %+v", got)
	}
	if w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v", w.Header())
	}
	if n := m.revisionCount(t); n != 0 {
		t.Errorf("preview saved %d revisions", n)
	}
}

func TestPreviewRouteRefusals(t *testing.T) {
	env := newBrowserEnv(t, nil)
	m := newBrowserMember(t, env, "previewer")
	other := newBrowserMember(t, env, "other")
	saved := other.save(t, "", other.live("k1"), http.StatusCreated)
	admin := env.login(t, "admin", "admin-secret-password")
	env.createMember(t, "gated", "temporary-password-1", true)
	gated := env.login(t, "gated", "temporary-password-1")

	valid := m.preview("d", "")
	onDoc := func(extra string) string {
		return m.preview("d", `,"document_id":"`+saved.Document.ID+`"`+extra)
	}
	for name, tt := range map[string]struct {
		body    string
		headers map[string]string
		cookie  *http.Cookie
		status  int
		code    string
		field   string
	}{
		"anonymous":        {valid, sameOrigin, nil, 401, "unauthorized", ""},
		"gated":            {valid, sameOrigin, gated, 403, "forbidden", "must_change_password"},
		"admin":            {valid, sameOrigin, admin, 403, "forbidden", ""},
		"cross-origin":     {valid, map[string]string{"Origin": "http://evil.test"}, m.cookie, 403, "forbidden", ""},
		"other member":     {valid, map[string]string{"Origin": testBase, memberHeaderName: other.id}, m.cookie, 409, "conflict", "member"},
		"document alone":   {onDoc(""), sameOrigin, m.cookie, 400, "invalid_input", "base_version"},
		"template alone":   {m.preview("d", `,"template_version":1`), sameOrigin, m.cookie, 400, "invalid_input", "template_version"},
		"jd_text":          {m.preview("d", `,"jd_text":"x"`), sameOrigin, m.cookie, 400, "invalid_input", "jd_text"},
		"unavailable font": {m.preview("d", `,"theme_overrides":{"fonts":{"body":"Nope"}}`), sameOrigin, m.cookie, 400, "invalid_input", "theme_overrides.fonts.body"},
		"foreign document": {onDoc(`,"base_version":1`), sameOrigin, m.cookie, 404, "not_found", ""},
		"stale source":     {strings.Replace(valid, "SECRET PROJECT", "Old name", 1), sameOrigin, m.cookie, 409, "conflict", "content.sections[0].entries[0]"},
	} {
		var cookies []*http.Cookie
		if tt.cookie != nil {
			cookies = append(cookies, tt.cookie)
		}
		w := doJSON(env.handler, http.MethodPost, previewPath, tt.body, tt.headers, cookies...)
		wantError(t, name, w.Code, w.Body.String(), tt.status, tt.code, tt.field)
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q", name, got)
		}
	}
}

// stalledWriter is a slow reader: its body write blocks until release is closed.
type stalledWriter struct {
	*httptest.ResponseRecorder
	writing chan struct{}
	release chan struct{}
	// allowed is how far ahead the write deadline was when it was set.
	allowed time.Duration
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	close(w.writing)
	<-w.release
	return w.ResponseRecorder.Write(p)
}

func (w *stalledWriter) SetWriteDeadline(deadline time.Time) error {
	w.allowed = time.Until(deadline)
	return nil
}

func TestPreviewRouteHoldsItsSlotWhileWriting(t *testing.T) {
	env := newBrowserEnv(t, nil)
	m := newBrowserMember(t, env, "previewer")
	stall := func(draftID string) (*stalledWriter, chan struct{}) {
		w := &stalledWriter{ResponseRecorder: httptest.NewRecorder(), writing: make(chan struct{}), release: make(chan struct{})}
		r := httptest.NewRequest(http.MethodPost, previewPath, strings.NewReader(m.preview(draftID, "")))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", testBase)
		r.Header.Set(memberHeaderName, m.id)
		r.AddCookie(m.cookie)
		served := make(chan struct{})
		go func() {
			defer close(served)
			env.handler.ServeHTTP(w, r)
		}()
		<-w.writing
		return w, served
	}
	first, firstDone := stall("a")
	second, secondDone := stall("b")

	w := doJSON(env.handler, http.MethodPost, previewPath, m.preview("c", ""), sameOrigin, m.cookie)
	wantError(t, "over the cap", w.Code, w.Body.String(), http.StatusServiceUnavailable, "busy", "")
	if w.Header().Get("Retry-After") == "" {
		t.Error("busy without Retry-After")
	}

	// A draft that is already writing keeps its slot, so a newer preview of it needs a second one.
	w = doJSON(env.handler, http.MethodPost, previewPath, m.preview("a", ""), sameOrigin, m.cookie)
	wantError(t, "same draft while writing", w.Code, w.Body.String(), http.StatusServiceUnavailable, "busy", "")

	close(first.release)
	close(second.release)
	<-firstDone
	<-secondDone
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Errorf("stalled previews = %d, %d", first.Code, second.Code)
	}
	if first.allowed > 30*time.Second || first.allowed < 29*time.Second {
		t.Errorf("write deadline %v ahead, want 30s", first.allowed)
	}
	if w := doJSON(env.handler, http.MethodPost, previewPath, m.preview("c", ""), sameOrigin, m.cookie); w.Code != http.StatusOK {
		t.Errorf("after the writes finished = %d %s", w.Code, w.Body)
	}
}
