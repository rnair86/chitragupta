package httptransport

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const fontsPath = testBase + "/api/v1/fonts"

func TestFontsRouteReturnsTheRenderersFamilies(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner := env.activeMember(t, "owner")
	env.renderer.fonts = []domain.FontFamily{
		{Family: "Bundled Sans", Source: domain.FontBundled},
		{Family: "Custom Serif", Source: domain.FontCustom},
	}

	w := doJSON(env.handler, http.MethodGet, fontsPath, "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /fonts = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var body struct {
		Fonts []domain.FontFamily `json:"fonts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if len(body.Fonts) != 2 || body.Fonts[0] != env.renderer.fonts[0] || body.Fonts[1] != env.renderer.fonts[1] {
		t.Errorf("fonts = %+v, want %+v", body.Fonts, env.renderer.fonts)
	}
	if env.renderer.fontCalls != 1 {
		t.Errorf("renderer Fonts called %d times, want 1", env.renderer.fontCalls)
	}
}

func TestFontsRouteReturnsAnEmptyListNotNull(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	env.renderer.fonts = nil
	_, owner := env.activeMember(t, "owner")

	w := doJSON(env.handler, http.MethodGet, fontsPath, "", nil, owner)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"fonts":[]}` {
		t.Errorf("GET /fonts with no families = %d %s", w.Code, w.Body)
	}
}

func TestFontsRouteRejections(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	ownerID, owner := env.activeMember(t, "owner")
	otherID, _ := env.activeMember(t, "other")
	admin := env.login(t, "admin", "admin-secret-password")
	env.createMember(t, "gated", "gated-secret-password", true)
	gated := env.login(t, "gated", "gated-secret-password")

	tests := []struct {
		name    string
		headers map[string]string
		cookies []*http.Cookie
		status  int
		code    string
		field   string
	}{
		{"anonymous", nil, nil, http.StatusUnauthorized, "unauthorized", ""},
		{"password gated", nil, []*http.Cookie{gated}, http.StatusForbidden, "forbidden", "must_change_password"},
		{"admin", nil, []*http.Cookie{admin}, http.StatusForbidden, "forbidden", ""},
		{"missing member header", map[string]string{memberHeaderName: omitMember}, []*http.Cookie{owner},
			http.StatusConflict, "conflict", "member"},
		{"mismatched member header", map[string]string{memberHeaderName: otherID}, []*http.Cookie{owner},
			http.StatusConflict, "conflict", "member"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := doJSON(env.handler, http.MethodGet, fontsPath, "", tt.headers, tt.cookies...)
			var body APIError
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", w.Body, err)
			}
			field := ""
			if len(body.Details) > 0 {
				field = body.Details[0].Field
			}
			if w.Code != tt.status || body.Code != tt.code || field != tt.field {
				t.Errorf("GET /fonts = %d %s, want %d %s on %q", w.Code, w.Body, tt.status, tt.code, tt.field)
			}
		})
	}

	// A matching header for another valid member still fails the comparison.
	if ownerID == otherID {
		t.Fatal("the two test members share an ID")
	}
	if env.renderer.fontCalls != 0 {
		t.Errorf("rejected requests called renderer Fonts %d times", env.renderer.fontCalls)
	}
}

func TestFontsRouteMapsErrorsTo500(t *testing.T) {
	env := newAuthTestEnv(t, false, 50, nil)
	_, owner := env.activeMember(t, "owner")
	for _, tt := range []struct {
		name string
		err  error
		code string
	}{
		{"uncategorised", errors.New("font discovery failed"), "internal_error"},
		{"render failure", domain.RenderFailed(domain.RenderMissingBinary), domain.CodeRenderFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env.renderer.fontsErr = tt.err
			w := doJSON(env.handler, http.MethodGet, fontsPath, "", nil, owner)
			var body APIError
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", w.Body, err)
			}
			if w.Code != http.StatusInternalServerError || body.Code != tt.code {
				t.Errorf("GET /fonts = %d %s, want 500 %s", w.Code, w.Body, tt.code)
			}
			if strings.Contains(w.Body.String(), "font discovery failed") {
				t.Errorf("error body leaked the internal cause: %s", w.Body)
			}
		})
	}
}
