// Package httptransport is the inbound HTTP adapter: routing and middleware.
package httptransport

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/transport/http/web"
	mcptransport "github.com/rnair86/chitragupta/backend/internal/transport/mcp"
)

type Config struct {
	BaseURL        *url.URL
	TrustedProxies []netip.Prefix
	Version        string
	Logger         *slog.Logger
	App            *app.App
	CookieSecure   bool
	// Ready returns the schema version, or an error while storage cannot serve requests.
	Ready func(context.Context) (int, error)
	// extraAPIRoutes is an internal hook used by package tests to mount test-only routes.
	extraAPIRoutes func(api huma.API, guards *sessionGuards)
}

func NewHandler(cfg Config) http.Handler {
	index, err := fs.ReadFile(web.Dist, "dist/index.html")
	if err != nil {
		panic(err) // embedded at build time
	}
	csp, err := buildCSP(index)
	if err != nil {
		panic(err) // invalid embedded index.html
	}
	distFS, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}

	guards := &sessionGuards{
		app:          cfg.App,
		cookieSecure: cfg.CookieSecure,
		logger:       cfg.Logger,
	}
	apiMux := http.NewServeMux()
	api := newHumaAPI(apiMux, apiDeps{cfg: cfg, guards: guards})
	if cfg.extraAPIRoutes != nil {
		cfg.extraAPIRoutes(api, guards)
	}
	crossOrigin := newCrossOriginProtection(cfg.BaseURL)
	apiHandler := noStore(crossOrigin.Handler(limitBody(apiMuxErrorWrapper(apiMux))))

	mcpHandler := noStore(crossOrigin.Handler(limitBody(mcptransport.NewHandler(mcptransport.Config{
		App:                  cfg.App,
		Logger:               cfg.Logger,
		Version:              cfg.Version,
		RequestIDFromContext: requestIDFromContext,
	}))))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Status string `json:"status"`
		}{"ok"})
	})
	mux.HandleFunc("GET /ready", readyHandler(cfg))
	mux.Handle(apiBasePath+"/", apiHandler)
	// Reserved so unknown API and MCP paths never fall through to the SPA.
	for _, pattern := range []string{"/api", "/api/"} {
		mux.Handle(pattern, noStore(http.HandlerFunc(notFound)))
	}
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", noStore(http.HandlerFunc(notFound)))
	// The whole /dl prefix is the signed-link route, so no path under it reaches the SPA.
	download := downloadHandler(cfg.App, cfg.Logger)
	mux.Handle("/dl", download)
	mux.Handle(downloadPrefix, download)
	mux.Handle("/", spaHandler(distFS, index, csp))

	routePattern := func(r *http.Request) string {
		if underPrefix(r.URL.Path, apiBasePath) {
			if _, p := apiMux.Handler(r); p != "" {
				return p
			}
			return "/api/"
		}
		_, p := mux.Handler(r)
		return p
	}

	// ServeMux would redirect an unclean path such as /dl//<token> to its cleaned form, so the whole
	// /dl prefix goes straight to the download handler, which gives every bad link one answer.
	routed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if underPrefix(r.URL.Path, "/dl") {
			download.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return logRequests(cfg.Logger, routePattern, cfg.TrustedProxies,
		checkHost(cfg.BaseURL, setNoSniff(routed)))
}

func readyHandler(cfg Config) http.HandlerFunc {
	type body struct {
		Status        string `json:"status"`
		SchemaVersion int    `json:"schema_version,omitempty"`
		BuildVersion  string `json:"build_version"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		version, err := cfg.Ready(r.Context())
		if err != nil {
			cfg.Logger.Warn("storage is not ready", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, body{Status: "unavailable", BuildVersion: cfg.Version})
			return
		}
		writeJSON(w, http.StatusOK, body{"ok", version, cfg.Version})
	}
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "No such route")
}

func spaHandler(distFS fs.FS, index []byte, csp string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This route does not accept that method")
			return
		}

		w.Header().Set("Content-Security-Policy", csp)

		cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleaned != "" && cleaned != "index.html" {
			if info, err := fs.Stat(distFS, cleaned); err == nil && !info.IsDir() {
				if strings.HasPrefix(cleaned, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFileFS(w, r, distFS, cleaned)
				return
			}
			// Only extensionless paths are client routes; a missing file must fail visibly.
			if underPrefix(r.URL.Path, "/_app") || path.Ext(cleaned) != "" {
				notFound(w, r)
				return
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(index)
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
