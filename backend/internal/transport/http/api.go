package httptransport

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

const apiBasePath = "/api/v1"

// apiDeps carries the transport dependencies needed to mount Huma routes.
type apiDeps struct {
	cfg    Config
	guards *sessionGuards
}

func newHumaAPI(mux *http.ServeMux, deps apiDeps) huma.API {
	initHumaErrorModel()

	humaCfg := huma.DefaultConfig("Chitragupta API", "1.0.0")
	// Runtime docs, OpenAPI and schema pages are disabled; specs are generated offline.
	humaCfg.OpenAPIPath = ""
	humaCfg.DocsPath = ""
	humaCfg.SchemasPath = ""
	humaCfg.Transformers = nil
	humaCfg.CreateHooks = nil
	humaCfg.RejectUnknownQueryParameters = true

	api := humago.New(mux, humaCfg)
	registerAuthRoutes(api, deps)
	registerAdminRoutes(api, deps)
	registerProfileRoutes(api, deps)
	registerProfileBasicsRoutes(api, deps)
	registerProfileSectionRoutes(api, deps)
	registerProfileReorderRoutes(api, deps)
	registerProfileEntryRoutes(api, deps)
	registerHistoryRoutes(api, deps)
	registerTokenRoutes(api, deps)
	registerDocumentRoutes(api, deps)
	registerPreviewRoutes(api, deps)
	registerFontRoutes(api, deps)
	return api
}

// OpenAPISpec returns the formatted OpenAPI JSON document for all registered REST routes.
func OpenAPISpec() ([]byte, error) {
	mux := http.NewServeMux()
	api := newHumaAPI(mux, apiDeps{guards: &sessionGuards{}})
	raw, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// noStore sets Cache-Control: no-store on all API responses (rest-routes.md §1).
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// apiMuxErrorWrapper intercepts net/http.ServeMux's plain-text 404 and 405 responses so that
// unmatched /api/v1/* paths and wrong HTTP methods return the errors.v1 JSON envelope.
func apiMuxErrorWrapper(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		iw := &muxErrorInterceptor{ResponseWriter: w}
		next.ServeHTTP(iw, r)
		if iw.intercepted {
			switch iw.status {
			case http.StatusMethodNotAllowed:
				writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This route does not accept that method")
			case http.StatusNotFound:
				writeError(w, http.StatusNotFound, "not_found", "No such route")
			}
		}
	})
}

type muxErrorInterceptor struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	intercepted bool
}

func (m *muxErrorInterceptor) WriteHeader(status int) {
	if m.wroteHeader {
		return
	}
	m.wroteHeader = true
	m.status = status
	ct := m.Header().Get("Content-Type")
	if (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) &&
		(ct == "" || strings.HasPrefix(ct, "text/plain")) {
		m.intercepted = true
		m.Header().Del("Content-Type")
		m.Header().Del("Content-Length")
		return
	}
	m.ResponseWriter.WriteHeader(status)
}

func (m *muxErrorInterceptor) Write(p []byte) (int, error) {
	if !m.wroteHeader {
		m.WriteHeader(http.StatusOK)
	}
	if m.intercepted {
		return len(p), nil
	}
	return m.ResponseWriter.Write(p)
}

func (m *muxErrorInterceptor) Unwrap() http.ResponseWriter { return m.ResponseWriter }

func writeJSONBody(w io.Writer, body any) error {
	return json.NewEncoder(w).Encode(body)
}
