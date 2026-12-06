// Package httptransport is the inbound HTTP adapter: routing and middleware.
package httptransport

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"

	"github.com/rnair86/chitragupta/backend/internal/transport/http/web"
)

type Config struct {
	BaseURL        *url.URL
	TrustedProxies []netip.Prefix
	Version        string
	Logger         *slog.Logger
}

func NewHandler(cfg Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Status string `json:"status"`
		}{"ok"})
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Status       string `json:"status"`
			BuildVersion string `json:"build_version"`
		}{"ok", cfg.Version})
	})
	// Reserved so unknown API and MCP paths never fall through to the SPA.
	for _, pattern := range []string{"/api", "/api/", "/mcp", "/mcp/"} {
		mux.HandleFunc(pattern, notFound)
	}
	mux.Handle("/", spaHandler())

	return logRequests(cfg.Logger, mux, cfg.TrustedProxies, checkHost(cfg.BaseURL, limitBody(mux)))
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "not found")
}

func spaHandler() http.Handler {
	index, err := fs.ReadFile(web.Dist, "dist/index.html")
	if err != nil {
		panic(err) // embedded at build time
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
