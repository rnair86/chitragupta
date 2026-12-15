package httptransport

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const downloadPrefix = "/dl/"

// downloadCSP is the initial policy for a served PDF. Relaxing it is a maintainer decision after
// the browser probe (render_document.v1 section 5.3).
const downloadCSP = "default-src 'none'; frame-ancestors 'none'"

// downloadHandler serves stored PDFs for signed links. The signature is the credential, so it
// ignores sessions, and every rejected link gets the same answer (render_document.v1 section 4.2).
func downloadHandler(application *app.App, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.Header().Set("Cache-Control", "no-store")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This route does not accept that method")
			return
		}
		token := strings.TrimPrefix(r.URL.Path, downloadPrefix)
		if r.URL.Path == "/dl" || strings.Contains(token, "/") {
			invalidDownload(w)
			return
		}
		file, err := application.Download(r.Context(), token)
		if errors.Is(err, domain.ErrNotFound) {
			invalidDownload(w)
			return
		}
		if err != nil {
			logger.ErrorContext(r.Context(), "serving a download failed", "request_id", requestIDFromContext(r.Context()), "error", err)
			w.Header().Set("Cache-Control", "no-store")
			writeError(w, http.StatusInternalServerError, "internal_error", "An unexpected error occurred")
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Length", strconv.Itoa(len(file.PDF)))
		h.Set("Content-Disposition", `inline; filename="`+file.Filename+`"`)
		h.Set("Content-Security-Policy", downloadCSP)
		h.Set("Cache-Control", "private, no-store")
		h.Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(file.PDF)
	})
}

func invalidDownload(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeError(w, http.StatusNotFound, "not_found", "Download link is not valid")
}
