package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/transport/http/web"
)

func newTestHandler(logs io.Writer) http.Handler {
	return NewHandler(Config{
		BaseURL: &url.URL{Scheme: "http", Host: "app.test"},
		Version: "v1.2.3",
		Logger:  slog.New(slog.NewJSONHandler(logs, nil)),
		Ready:   func(context.Context) (int, error) { return 7, nil },
	})
}

func do(handler http.Handler, method, target string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, body)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Errorf("status = %d, want %d", w.Code, status)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if body.Code != code || body.Message == "" {
		t.Errorf("body = %q, want code %q with a message", w.Body, code)
	}
}

func TestProbes(t *testing.T) {
	handler := newTestHandler(io.Discard)
	cases := map[string]string{
		"/health": `{"status":"ok"}`,
		"/ready":  `{"status":"ok","schema_version":7,"build_version":"v1.2.3"}`,
	}
	// A probe reaches the container by address, so the Host does not match APP_BASE_URL.
	for path, want := range cases {
		w := do(handler, http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s = %d %s, want 200 %s", path, w.Code, w.Body, want)
		}
	}
}

func TestReadyWithUnavailableStorage(t *testing.T) {
	var logs bytes.Buffer
	handler := NewHandler(Config{
		BaseURL: &url.URL{Scheme: "http", Host: "app.test"},
		Version: "v1.2.3",
		Logger:  slog.New(slog.NewJSONHandler(&logs, nil)),
		Ready:   func(context.Context) (int, error) { return 0, errors.New("disk-detail") },
	})

	w := do(handler, http.MethodGet, "http://app.test/ready", nil)
	want := `{"status":"unavailable","build_version":"v1.2.3"}`
	if w.Code != http.StatusServiceUnavailable || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("/ready = %d %s, want 503 %s", w.Code, w.Body, want)
	}
	if !strings.Contains(logs.String(), "disk-detail") {
		t.Errorf("the cause was not logged: %s", &logs)
	}
	if live := do(handler, http.MethodGet, "http://app.test/health", nil); live.Code != http.StatusOK {
		t.Errorf("/health = %d, want 200 while storage is down", live.Code)
	}
}

func TestSPAFallback(t *testing.T) {
	wantIndex, err := fs.ReadFile(web.Dist, "dist/index.html")
	if err != nil {
		t.Fatalf("read embedded index.html: %v", err)
	}
	handler := newTestHandler(io.Discard)
	for _, path := range []string{"/", "/profile", "/documents/abc", "/apix"} {
		w := do(handler, http.MethodGet, "http://app.test"+path, nil)
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), wantIndex) {
			t.Errorf("%s = %d, body did not match embedded index.html", path, w.Code)
		}
		if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s Content-Type = %q", path, got)
		}
	}
	w := do(handler, http.MethodPost, "http://app.test/profile", nil)
	assertError(t, w, http.StatusMethodNotAllowed, "method_not_allowed")
	if got := w.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q", got)
	}
	assertError(t, do(handler, http.MethodGet, "http://app.test/_app/immutable/missing.js", nil),
		http.StatusNotFound, "not_found")

	// A missing path that names a file must fail visibly, not resolve to the SPA page.
	for _, path := range []string{"/fonts/missing-probe.woff2", "/favicon-99.png"} {
		t.Run("missing file "+path, func(t *testing.T) {
			assertError(t, do(handler, http.MethodGet, "http://app.test"+path, nil), http.StatusNotFound, "not_found")
		})
	}
	if w := do(handler, http.MethodHead, "http://app.test/fonts/missing-probe.woff2", nil); w.Code != http.StatusNotFound {
		t.Errorf("HEAD missing file = %d, want 404", w.Code)
	}
	assertError(t, do(handler, http.MethodPost, "http://app.test/fonts/missing-probe.woff2", nil),
		http.StatusMethodNotAllowed, "method_not_allowed")
}

func TestReservedRoutes(t *testing.T) {
	handler := newTestHandler(io.Discard)
	for _, path := range []string{"/api", "/api/", "/api/v1/nope", "/api/other", "/mcp/"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(method+" "+path, func(t *testing.T) {
				assertError(t, do(handler, method, "http://app.test"+path, nil), http.StatusNotFound, "not_found")
			})
		}
	}
	// Exact /mcp rejects non-POST with 405 + Allow: POST and unauthenticated POST with 401.
	getMCP := do(handler, http.MethodGet, "http://app.test/mcp", nil)
	assertError(t, getMCP, http.StatusMethodNotAllowed, "method_not_allowed")
	if got := getMCP.Header().Get("Allow"); got != "POST" {
		t.Errorf("GET /mcp Allow = %q, want POST", got)
	}
	assertError(t, do(handler, http.MethodPost, "http://app.test/mcp", nil), http.StatusUnauthorized, "unauthorized")
}

func TestMismatchedHost(t *testing.T) {
	handler := newTestHandler(io.Discard)
	for _, path := range []string{"/", "/api/v1/nope", "/mcp"} {
		assertError(t, do(handler, http.MethodGet, "http://evil.test"+path, nil),
			http.StatusMisdirectedRequest, "misdirected_request")
	}
}

func TestOversizedBody(t *testing.T) {
	handler := newTestHandler(io.Discard)
	for _, tc := range []struct {
		path       string
		atLimitSt  int
		atLimitErr string
	}{
		{"/api/v1/nope", http.StatusNotFound, "not_found"},
		{"/mcp", http.StatusUnauthorized, "unauthorized"},
	} {
		body := strings.NewReader(strings.Repeat("a", maxBodyBytes+1))
		assertError(t, do(handler, http.MethodPost, "http://app.test"+tc.path, body),
			http.StatusRequestEntityTooLarge, "invalid_input")

		atLimit := strings.NewReader(strings.Repeat("a", maxBodyBytes))
		assertError(t, do(handler, http.MethodPost, "http://app.test"+tc.path, atLimit),
			tc.atLimitSt, tc.atLimitErr)
	}
}

func TestRequestLog(t *testing.T) {
	cases := map[string]struct {
		target string
		route  string
		status int
	}{
		"served":              {"http://app.test/api/v1/secret-path?q=secret-query", "/api/", 404},
		"rejected before mux": {"http://evil.test/mcp?q=secret-query", "/mcp", 421},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			r := httptest.NewRequest(http.MethodPost, tc.target, strings.NewReader("secret-body"))
			r.Header.Set("Authorization", "Bearer secret-token")
			r.Header.Set("Cookie", "session=secret-cookie")
			r.Header.Set("X-Request-ID", "secret-client-id")
			r.Header.Set("X-Forwarded-For", "198.51.100.1")
			r.RemoteAddr = "203.0.113.9:5000"
			w := httptest.NewRecorder()
			newTestHandler(&logs).ServeHTTP(w, r)

			if strings.Contains(logs.String(), "secret") {
				t.Errorf("log leaks request content: %s", &logs)
			}
			var record map[string]any
			if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
				t.Fatalf("want exactly one JSON record, got %q: %v", &logs, err)
			}
			id := w.Header().Get("X-Request-ID")
			if id == "" || id == "secret-client-id" {
				t.Errorf("X-Request-ID = %q, want a server-issued ID", id)
			}
			want := map[string]any{
				"request_id": id,
				"method":     "POST",
				"route":      tc.route,
				"status":     float64(tc.status),
				"client_ip":  "203.0.113.9",
			}
			for key, value := range want {
				if record[key] != value {
					t.Errorf("%s = %v, want %v", key, record[key], value)
				}
			}
			if _, ok := record["duration"]; !ok {
				t.Error("duration is missing")
			}
		})
	}
}
