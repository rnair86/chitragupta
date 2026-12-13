package httptransport

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const placeholderMarker = "<!-- chitragupta-placeholder -->"

// buildCSP builds the Content-Security-Policy header for the embedded SPA,
// hashing every inline <script> block in indexHTML.
func buildCSP(indexHTML []byte) (string, error) {
	hashes, err := inlineScriptHashes(indexHTML)
	if err != nil {
		return "", err
	}
	scriptSrc := "'self'"
	if len(hashes) > 0 {
		scriptSrc += " " + strings.Join(hashes, " ")
	}
	directives := []string{
		"default-src 'self'",
		"script-src " + scriptSrc,
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' blob:",
		"base-uri 'none'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}
	return strings.Join(directives, "; "), nil
}

func setNoSniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func inlineScriptHashes(html []byte) ([]string, error) {
	scripts, err := extractInlineScripts(html)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(scripts))
	for _, body := range scripts {
		sum := sha256.Sum256([]byte(body))
		token := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !slices.Contains(hashes, token) {
			hashes = append(hashes, token)
		}
	}
	return hashes, nil
}

// asciiLowerBytes lowercases only ASCII A-Z so byte offsets stay 1:1 with src.
func asciiLowerBytes(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// extractInlineScripts returns the normalized text content of every inline
// <script> element (those without a src attribute) in html.
func extractInlineScripts(html []byte) ([]string, error) {
	src := string(html)
	lower := asciiLowerBytes(src)
	var scripts []string

	for i := 0; i < len(src); {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			break
		}
		i += lt

		// Skip HTML comments, including abrupt closing forms <!--> and <!--->.
		if strings.HasPrefix(src[i:], "<!--") {
			i = skipHTMLComment(src, i)
			continue
		}

		// Match opening <script ...> tag.
		if !strings.HasPrefix(lower[i:], "<script") ||
			i+7 >= len(src) ||
			!isTagNameTerminator(src[i+7]) {
			i++
			continue
		}

		tagEnd, err := findTagEnd(src, i+7)
		if err != nil {
			return nil, err
		}
		attrs := src[i+7 : tagEnd]
		closeIdx := findScriptClose(lower, tagEnd+1)
		if closeIdx < 0 {
			return nil, errors.New("unclosed <script> tag in embedded index.html")
		}
		if !hasAttr(attrs, "src") {
			body := normalizeHTMLLineEndings(src[tagEnd+1 : closeIdx])
			scripts = append(scripts, body)
		}

		closeEnd := strings.IndexByte(src[closeIdx:], '>')
		if closeEnd < 0 {
			return nil, errors.New("malformed </script> tag in embedded index.html")
		}
		i = closeIdx + closeEnd + 1
	}

	return scripts, nil
}

func isTagNameTerminator(b byte) bool {
	return b == '>' || b == '/' || b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func findTagEnd(src string, start int) (int, error) {
	var quote byte
	for i := start; i < len(src); i++ {
		c := src[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i, nil
		}
	}
	return -1, fmt.Errorf("unclosed HTML tag starting near offset %d", start)
}

func findScriptClose(lower string, start int) int {
	return findRawTextClose(lower, start, "</script")
}

func findRawTextClose(lower string, start int, closeTag string) int {
	for i := start; i < len(lower); {
		idx := strings.Index(lower[i:], closeTag)
		if idx < 0 {
			return -1
		}
		pos := i + idx
		after := pos + len(closeTag)
		if after < len(lower) && isTagNameTerminator(lower[after]) {
			if strings.IndexByte(lower[after:], '>') >= 0 {
				return pos
			}
			return -1
		}
		i = pos + len(closeTag)
	}
	return -1
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

type htmlAttr struct {
	name  string
	value string
}

func parseAttrs(raw string) []htmlAttr {
	var attrs []htmlAttr
	for i := 0; i < len(raw); {
		for i < len(raw) && (isHTMLSpace(raw[i]) || raw[i] == '/') {
			i++
		}
		if i >= len(raw) {
			break
		}
		nameStart := i
		for i < len(raw) && !isHTMLSpace(raw[i]) && raw[i] != '=' && raw[i] != '/' && raw[i] != '>' {
			i++
		}
		name := strings.ToLower(raw[nameStart:i])
		for i < len(raw) && isHTMLSpace(raw[i]) {
			i++
		}
		var value string
		if i < len(raw) && raw[i] == '=' {
			i++
			for i < len(raw) && isHTMLSpace(raw[i]) {
				i++
			}
			if i < len(raw) && (raw[i] == '"' || raw[i] == '\'') {
				q := raw[i]
				i++
				valStart := i
				for i < len(raw) && raw[i] != q {
					i++
				}
				value = raw[valStart:i]
				if i < len(raw) {
					i++
				}
			} else {
				valStart := i
				for i < len(raw) && !isHTMLSpace(raw[i]) && raw[i] != '>' {
					i++
				}
				value = raw[valStart:i]
			}
		}
		if name != "" {
			attrs = append(attrs, htmlAttr{name: name, value: value})
		}
	}
	return attrs
}

func hasAttr(raw, name string) bool {
	for _, a := range parseAttrs(raw) {
		if a.name == name {
			return true
		}
	}
	return false
}

// skipHTMLComment advances past an HTML comment starting at i ("<!--"),
// handling abrupt closing forms ("<!-->" and "<!--->").
func skipHTMLComment(src string, i int) int {
	rest := src[i+4:]
	if strings.HasPrefix(rest, ">") {
		return i + 5
	}
	if strings.HasPrefix(rest, "->") {
		return i + 6
	}
	end := strings.Index(rest, "-->")
	if end < 0 {
		return len(src)
	}
	return i + 4 + end + 3
}

// normalizeHTMLLineEndings matches the HTML parser's CR/CRLF -> LF preprocessing
// used by browsers before computing inline script CSP hashes.
func normalizeHTMLLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
