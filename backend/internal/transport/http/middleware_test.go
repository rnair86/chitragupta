package httptransport

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestHostMatches(t *testing.T) {
	cases := []struct {
		base, host string
		want       bool
	}{
		{"http://app.test", "app.test", true},
		{"http://app.test", "app.test:80", true},
		{"http://app.test:80", "APP.test", true},
		{"https://app.test", "app.test:443", true},
		{"https://app.test", "app.test:80", false},
		{"http://app.test:8080", "app.test:8080", true},
		{"http://app.test:8080", "app.test", false},
		{"http://app.test", "evil.test", false},
		{"http://app.test", "app.test.evil.test", false},
		{"http://app.test", "", false},
		{"http://[::1]:8080", "[::1]:8080", true},
		{"http://[::1]", "[::1]", true},
	}
	for _, tc := range cases {
		base, err := url.Parse(tc.base)
		if err != nil {
			t.Fatal(err)
		}
		if got := hostMatcher(base)(tc.host); got != tc.want {
			t.Errorf("base %s, host %q: got %v, want %v", tc.base, tc.host, got, tc.want)
		}
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := map[string]struct {
		peer      string
		forwarded []string
		want      string
	}{
		"untrusted peer cannot spoof":   {"203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"},
		"trusted peer, one hop":         {"10.0.0.1:5000", []string{"198.51.100.1"}, "198.51.100.1"},
		"rightmost untrusted wins":      {"10.0.0.1:5000", []string{"1.1.1.1, 198.51.100.1, 10.0.0.2"}, "198.51.100.1"},
		"repeated headers are one list": {"10.0.0.1:5000", []string{"198.51.100.1", "10.0.0.2"}, "198.51.100.1"},
		"no header":                     {"10.0.0.1:5000", nil, "10.0.0.1"},
		"every hop trusted":             {"10.0.0.1:5000", []string{"10.0.0.3, 10.0.0.2"}, "10.0.0.1"},
		"garbage stops the walk":        {"10.0.0.1:5000", []string{"198.51.100.1, nonsense"}, "10.0.0.1"},
		"IPv4-mapped peer is unmapped":  {"[::ffff:10.0.0.1]:5000", []string{"198.51.100.1"}, "198.51.100.1"},
		"IPv6 peer without proxy trust": {"[2001:db8::1]:5000", []string{"198.51.100.1"}, "2001:db8::1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.peer
			for _, value := range tc.forwarded {
				r.Header.Add("X-Forwarded-For", value)
			}
			if got := clientIP(r, trusted); got != tc.want {
				t.Errorf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

// Later API and MCP handlers read the body, so a streamed one must fail while being read.
func TestLimitBodyBoundsStreamedBody(t *testing.T) {
	var readErr error
	handler := limitBody(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, readErr = io.ReadAll(r.Body)
	}))

	for _, path := range []string{"/api/v1/things", "/mcp"} {
		readErr = nil
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("a", maxBodyBytes+1)))
		r.ContentLength = -1
		handler.ServeHTTP(httptest.NewRecorder(), r)

		var tooLarge *http.MaxBytesError
		if !errors.As(readErr, &tooLarge) {
			t.Errorf("%s: read error = %v, want *http.MaxBytesError", path, readErr)
		}
	}
}
