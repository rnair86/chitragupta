package httptransport

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	stdhtml "html"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/transport/http/web"
)

// auditHTMLForInlineExecution checks that an HTML document has no inline event
// handler attributes (on*) and no javascript: URLs in any element attribute.
func auditHTMLForInlineExecution(html []byte) []string {
	src := string(html)
	lower := asciiLowerBytes(src)
	var findings []string

	for i := 0; i < len(src); {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			break
		}
		i += lt

		if strings.HasPrefix(src[i:], "<!--") {
			i = skipHTMLComment(src, i)
			continue
		}
		if i+1 >= len(src) || src[i+1] == '/' || src[i+1] == '!' {
			end := strings.IndexByte(src[i:], '>')
			if end < 0 {
				break
			}
			i += end + 1
			continue
		}

		// Read tag name.
		nameStart := i + 1
		nameEnd := nameStart
		for nameEnd < len(src) && !isTagNameTerminator(src[nameEnd]) {
			nameEnd++
		}
		tagName := lower[nameStart:nameEnd]

		tagEnd, err := findTagEnd(src, nameEnd)
		if err != nil {
			findings = append(findings, err.Error())
			break
		}

		for _, attr := range parseAttrs(src[nameEnd:tagEnd]) {
			if strings.HasPrefix(attr.name, "on") && len(attr.name) > 2 {
				findings = append(findings, "inline event handler attribute "+attr.name+" on <"+tagName+">")
			}
			decoded := stripURLControlAndSpace(strings.ToLower(stdhtml.UnescapeString(attr.value)))
			if strings.HasPrefix(decoded, "javascript:") {
				findings = append(findings, "javascript: URL in "+attr.name+" on <"+tagName+">")
			}
		}

		// Skip raw text content of <script> and <style> elements so JS/CSS isn't scanned as tags.
		if tagName == "script" || tagName == "style" {
			closeIdx := findRawTextClose(lower, tagEnd+1, "</"+tagName)
			if closeIdx < 0 {
				findings = append(findings, "unclosed <"+tagName+"> tag")
				break
			}
			closeEnd := strings.IndexByte(src[closeIdx:], '>')
			if closeEnd < 0 {
				findings = append(findings, "malformed </"+tagName+"> tag")
				break
			}
			i = closeIdx + closeEnd + 1
			continue
		}
		i = tagEnd + 1
	}

	return findings
}

func parseCSPDirectives(header string) map[string][]string {
	out := make(map[string][]string)
	for _, part := range strings.Split(header, ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		out[fields[0]] = fields[1:]
	}
	return out
}

func TestCSP(t *testing.T) {
	index, err := fs.ReadFile(web.Dist, "dist/index.html")
	if err != nil {
		t.Fatalf("read embedded index.html: %v", err)
	}

	isPlaceholder := bytes.Contains(index, []byte(placeholderMarker))
	if os.Getenv("CHITRAGUPTA_REQUIRE_WEB_DIST") == "1" && isPlaceholder {
		t.Fatal("CHITRAGUPTA_REQUIRE_WEB_DIST=1 is set, but embedded dist/index.html is still the committed placeholder")
	}

	if findings := auditHTMLForInlineExecution(index); len(findings) > 0 {
		t.Fatalf("embedded index.html has disallowed inline handlers/URLs: %v", findings)
	}

	inlineScripts, err := extractInlineScripts(index)
	if err != nil {
		t.Fatalf("extractInlineScripts: %v", err)
	}
	if isPlaceholder {
		if len(inlineScripts) != 0 {
			t.Fatalf("placeholder index.html has %d inline scripts, want 0", len(inlineScripts))
		}
	} else {
		if len(inlineScripts) != 1 {
			t.Fatalf("built index.html has %d inline scripts, want exactly 1 SvelteKit bootstrap script", len(inlineScripts))
		}
		if !strings.Contains(inlineScripts[0], "__sveltekit_") || !strings.Contains(inlineScripts[0], "kit.start(") {
			t.Fatalf("unexpected inline script in built index.html (expected SvelteKit bootstrap)")
		}
	}

	// Compute expected hashes independently of inlineScriptHashes so a bug in
	// the production hasher cannot mask itself on both sides of the assertion.
	wantHashes := make([]string, 0, len(inlineScripts))
	for _, body := range inlineScripts {
		sum := sha256.Sum256([]byte(body))
		token := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !slices.Contains(wantHashes, token) {
			wantHashes = append(wantHashes, token)
		}
	}

	w := do(newTestHandler(io.Discard), http.MethodGet, "http://app.test/", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", w.Code)
	}

	csp := w.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("Content-Security-Policy header is missing")
	}
	directives := parseCSPDirectives(csp)

	wantStatic := map[string][]string{
		"default-src":     {"'self'"},
		"style-src":       {"'self'", "'unsafe-inline'"},
		"img-src":         {"'self'", "blob:"},
		"base-uri":        {"'none'"},
		"form-action":     {"'self'"},
		"frame-ancestors": {"'none'"},
	}
	for name, want := range wantStatic {
		if !slices.Equal(directives[name], want) {
			t.Errorf("CSP %s = %v, want %v", name, directives[name], want)
		}
	}
	if len(directives) != len(wantStatic)+1 {
		t.Errorf("unexpected CSP directives in %q (got %d, want %d)", csp, len(directives), len(wantStatic)+1)
	}

	wantScriptSrc := append([]string{"'self'"}, wantHashes...)
	if !slices.Equal(directives["script-src"], wantScriptSrc) {
		t.Errorf("CSP script-src = %v, want %v", directives["script-src"], wantScriptSrc)
	}
	if slices.Contains(directives["script-src"], "'unsafe-inline'") || slices.Contains(directives["script-src"], "'unsafe-eval'") {
		t.Errorf("CSP script-src must not allow unsafe-inline or unsafe-eval: %v", directives["script-src"])
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestCSPInlineScriptsAndAuditor(t *testing.T) {
	t.Run("no inline scripts produces self only", func(t *testing.T) {
		html := []byte(`<!doctype html><script src="/app.js"></script><!-- <script>ignored()</script> -->`)
		csp, err := buildCSP(html)
		if err != nil {
			t.Fatalf("buildCSP: %v", err)
		}
		directives := parseCSPDirectives(csp)
		if !slices.Equal(directives["script-src"], []string{"'self'"}) {
			t.Errorf("script-src = %v, want ['self']", directives["script-src"])
		}
	})

	t.Run("normalizes CRLF identically to LF", func(t *testing.T) {
		lf, err := inlineScriptHashes([]byte("<script>a();\nb();</script>"))
		if err != nil {
			t.Fatalf("LF: %v", err)
		}
		crlf, err := inlineScriptHashes([]byte("<script>a();\r\nb();</script>"))
		if err != nil {
			t.Fatalf("CRLF: %v", err)
		}
		if !slices.Equal(lf, crlf) || len(lf) != 1 {
			t.Errorf("LF=%v CRLF=%v, want identical single hash", lf, crlf)
		}
	})

	t.Run("unclosed script tag returns error", func(t *testing.T) {
		if _, err := buildCSP([]byte("<script>oops()")); err == nil {
			t.Fatal("expected error for unclosed <script>")
		}
	})

	t.Run("preserves byte offsets after non-ASCII uppercase characters", func(t *testing.T) {
		html := []byte("<!doctype html><p>İstanbul</p><SCRIPT>boot();</SCRIPT>")
		hashes, err := inlineScriptHashes(html)
		if err != nil {
			t.Fatalf("inlineScriptHashes: %v", err)
		}
		want, err := inlineScriptHashes([]byte("<script>boot();</script>"))
		if err != nil {
			t.Fatalf("want: %v", err)
		}
		if !slices.Equal(hashes, want) {
			t.Errorf("hashes = %v, want %v", hashes, want)
		}
	})

	t.Run("auditor flags inline event handlers, abrupt comments, and control-char javascript URLs", func(t *testing.T) {
		bad := []byte(`<!--><script>const x = 1;</script id="x"><!---><a href="java&#9;script&#58;alert(1)" onclick="evil()">x</a>`)
		findings := auditHTMLForInlineExecution(bad)
		if len(findings) != 2 {
			t.Fatalf("findings = %v, want 2", findings)
		}
		hashes, err := inlineScriptHashes(bad)
		if err != nil {
			t.Fatalf("inlineScriptHashes: %v", err)
		}
		if len(hashes) != 1 {
			t.Fatalf("hashes after abrupt comment = %v, want 1", hashes)
		}
	})
}

func stripURLControlAndSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
