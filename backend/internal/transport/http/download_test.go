package httptransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/templates"
)

type fakeRenderer struct {
	// err, when set, fails every compile.
	err       error
	calls     int
	fonts     []domain.FontFamily
	fontsErr  error
	fontCalls int
}

func (r *fakeRenderer) RenderPDF(context.Context, domain.RenderInput) ([]byte, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	return []byte("%PDF-1.7 stored bytes"), nil
}

func (*fakeRenderer) RenderSVG(context.Context, domain.RenderInput) ([]string, error) {
	return []string{"<svg/>"}, nil
}

func (*fakeRenderer) Toolchain(context.Context) (domain.Toolchain, error) {
	return domain.Toolchain{TypstVersion: "0.15.1", FontFingerprint: "fp"}, nil
}

func (r *fakeRenderer) Fonts(context.Context) ([]domain.FontFamily, error) {
	r.fontCalls++
	if r.fontsErr != nil {
		return nil, r.fontsErr
	}
	return r.fonts, nil
}

// exportLink saves a resume titled title for a new member and returns the signed path.
func (e *authTestEnv) exportLink(t *testing.T, title string) string {
	t.Helper()
	e.renderer.fonts = []domain.FontFamily{{Family: "Source Sans 3", Source: domain.FontBundled}}
	if _, err := e.app.SyncBuiltinTemplates(t.Context(), templates.Builtins()); err != nil {
		t.Fatal(err)
	}
	ownerID, _ := e.activeMember(t, "owner")
	saved := e.saveResume(t, ownerID, `{"schema_version":1,"title":`+quote(title)+`,"content":{"sections":[]}}`)
	result, err := e.app.Export(t.Context(), app.ExportRequest{UserID: ownerID, DocumentID: saved.Document.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, path, _ := strings.Cut(result.DownloadURL, "http://app.test:8090")
	return path
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", `\r`, "\n", `\n`).Replace(s) + `"`
}

func get(handler http.Handler, target string) *httptest.ResponseRecorder {
	return do(handler, http.MethodGet, target, nil)
}

func TestDownloadServesTheStoredPDFWithTheContractHeaders(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "Acme Corp - Senior Data Engineer")

	w := get(env.handler, testBase+path)
	if w.Code != http.StatusOK || w.Body.String() != "%PDF-1.7 stored bytes" {
		t.Fatalf("GET = %d %q", w.Code, w.Body)
	}
	want := map[string]string{
		"Content-Type":            "application/pdf",
		"Content-Length":          "21",
		"Content-Disposition":     `inline; filename="Acme-Corp-Senior-Data-Engineer.pdf"`,
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		"Cache-Control":           "private, no-store",
		"Referrer-Policy":         "no-referrer",
	}
	for name, value := range want {
		if got := w.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Error("no X-Request-ID")
	}
	if len(w.Header().Values("Set-Cookie")) != 0 {
		t.Error("the download set a cookie")
	}
}

func TestDownloadFilenameCannotInjectHeaders(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "x\"; Set-Cookie: a=b; evil.pdf")
	w := get(env.handler, testBase+path)
	if w.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Disposition"); got != `inline; filename="x-Set-Cookie-ab-evilpdf.pdf"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	if w.Header().Get("Set-Cookie") != "" {
		t.Error("a title injected a header")
	}
}

func TestDownloadRejectionsAreUniform(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "Acme")
	token := strings.TrimPrefix(path, "/dl/")

	targets := []string{
		"/dl/", "/dl/a/b", "/dl/" + token + "/", "/dl/not.a.token", "/dl/" + token[:len(token)-2] + "xx",
		"/dl/" + token + "=", "/dl/%2e%2e", "/dl//" + token, "/dl/./" + token, "/dl/x/../" + token, "/dl/" + strings.Replace(token, ".", "%2e", 1) + "x",
	}
	var first string
	for _, target := range targets {
		w := get(env.handler, testBase+target)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", target, w.Code)
			continue
		}
		if first == "" {
			first = w.Body.String()
		}
		if w.Body.String() != first || first != `{"code":"not_found","message":"Download link is not valid"}`+"\n" {
			t.Errorf("GET %s body = %q", target, w.Body)
		}
		for name, value := range map[string]string{
			"Content-Type": "application/json", "Cache-Control": "no-store",
			"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
		} {
			if got := w.Header().Get(name); got != value {
				t.Errorf("GET %s: %s = %q, want %q", target, name, got, value)
			}
		}
		if strings.Contains(w.Header().Get("Content-Type"), "html") {
			t.Errorf("GET %s fell through to the SPA", target)
		}
	}
}

func TestDownloadIgnoresSessionsAndChecksMethodAndHost(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "Acme")

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead} {
		w := do(env.handler, method, testBase+path, nil)
		assertError(t, w, http.StatusMethodNotAllowed, "method_not_allowed")
		if w.Header().Get("Allow") != http.MethodGet {
			t.Errorf("%s Allow = %q", method, w.Header().Get("Allow"))
		}
	}
	assertError(t, get(env.handler, "http://evil.test"+path), http.StatusMisdirectedRequest, "misdirected_request")

	r := httptest.NewRequest(http.MethodGet, testBase+path, nil)
	r.AddCookie(&http.Cookie{Name: "chitragupta_session", Value: "garbage"})
	w := httptest.NewRecorder()
	env.handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("a bad session cookie blocked the download: %d", w.Code)
	}
}

func TestDownloadTokenNeverReachesTheLogs(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "Acme")
	token := strings.TrimPrefix(path, "/dl/")
	env.logs.Reset()
	get(env.handler, testBase+path)
	get(env.handler, testBase+"/dl/"+token+"tampered")
	if env.logs.Len() == 0 {
		t.Fatal("nothing was logged")
	}
	if strings.Contains(env.logs.String(), token[:20]) {
		t.Errorf("the log holds the token: %s", env.logs)
	}
	if !strings.Contains(env.logs.String(), `"route":"/dl/"`) {
		t.Errorf("route not logged as the prefix: %s", env.logs)
	}
}

func TestDownloadAnswersBusyWhileEveryTransferSlotIsTaken(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	path := env.exportLink(t, "Acme")
	slots := make([]func(), 0, app.DefaultDownloadSlots)
	for range app.DefaultDownloadSlots {
		file, err := env.app.Download(t.Context(), strings.TrimPrefix(path, "/dl/"))
		if err != nil {
			t.Fatal(err)
		}
		slots = append(slots, file.Release)
	}
	w := get(env.handler, testBase+path)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(w.Body.String(), `"code":"busy"`) || strings.Contains(w.Body.String(), "Renderer") {
		t.Errorf("busy download = %d %v %s", w.Code, w.Header(), w.Body)
	}
	for _, release := range slots {
		release()
	}
	if w := get(env.handler, testBase+path); w.Code != http.StatusOK {
		t.Errorf("after release = %d", w.Code)
	}
}
