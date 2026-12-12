package httptransport

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// newCrossOriginProtection configures Go's standard CrossOriginProtection with the normalized
// configured origin and our JSON error envelope on denial.
func newCrossOriginProtection(baseURL *url.URL) *http.CrossOriginProtection {
	cop := http.NewCrossOriginProtection()
	if baseURL != nil {
		origin := normalizedOrigin(baseURL)
		if err := cop.AddTrustedOrigin(origin); err != nil {
			panic(fmt.Errorf("configuring trusted origin %q: %w", origin, err))
		}
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "forbidden", "Cross-origin request blocked")
	}))
	return cop
}

// normalizedOrigin returns scheme://host[:port] in lowercase with the scheme's default port omitted.
func normalizedOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]"
	}
	return scheme + "://" + host
}
