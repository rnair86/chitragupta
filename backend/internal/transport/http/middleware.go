package httptransport

import (
	"crypto/rand"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const maxBodyBytes = 1 << 20

type errorBody struct {
	Code    string           `json:"code"`
	Message string           `json:"message"`
	Details []map[string]any `json:"details,omitempty"`
}

// writeError writes the error body shared by REST and MCP for rejections made outside the API framework.
func writeError(w http.ResponseWriter, status int, code, message string, details ...map[string]any) {
	writeJSON(w, status, errorBody{Code: code, Message: message, Details: details})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// logRequests logs the route pattern, never the path: paths can carry credentials such as download tokens.
func logRequests(logger *slog.Logger, mux *http.ServeMux, trusted []netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		// Asked up front so requests rejected before routing still log their route.
		_, route := mux.Handler(r)
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(recorder, r)

		logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("request_id", id),
			slog.String("method", r.Method),
			slog.String("route", route),
			slog.Int("status", recorder.status),
			slog.Duration("duration", time.Since(start)),
			slog.String("client_ip", clientIP(r, trusted)),
		)
	})
}

// hostMatcher compares host and port with the scheme's default port made explicit.
func hostMatcher(base *url.URL) func(host string) bool {
	defaultPort := "80"
	if base.Scheme == "https" {
		defaultPort = "443"
	}
	canonical := func(hostport string) string {
		u := url.URL{Host: hostport}
		port := u.Port()
		if port == "" {
			port = defaultPort
		}
		return strings.ToLower(net.JoinHostPort(u.Hostname(), port))
	}
	want := canonical(base.Host)
	return func(host string) bool { return canonical(host) == want }
}

func checkHost(base *url.URL, next http.Handler) http.Handler {
	matches := hostMatcher(base)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" && r.URL.Path != "/ready" && !matches(r.Host) {
			writeError(w, http.StatusMisdirectedRequest, "misdirected_request", "Host does not match this server")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if underPrefix(r.URL.Path, "/api/v1") || underPrefix(r.URL.Path, "/mcp") {
			if r.ContentLength > maxBodyBytes {
				writeError(w, http.StatusRequestEntityTooLarge, "invalid_input", "request body is larger than 1 MB")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func underPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// clientIP trusts X-Forwarded-For only from a trusted peer, and then takes the rightmost untrusted address.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	peerAddr := peer.Addr().Unmap()
	isTrusted := func(addr netip.Addr) bool {
		return slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(addr) })
	}
	if !isTrusted(peerAddr) {
		return peerAddr.String()
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		addr, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil {
			break
		}
		if addr = addr.Unmap(); !isTrusted(addr) {
			return addr.String()
		}
	}
	return peerAddr.String()
}
