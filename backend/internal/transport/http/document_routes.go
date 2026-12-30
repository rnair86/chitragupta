package httptransport

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type listDocumentsInput struct{ MemberCheckHeader }

type listDocumentsOutput struct {
	Body struct {
		Documents []domain.DocumentHeadWithLatest `json:"documents" nullable:"false"`
	}
}

type getDocumentInput struct {
	MemberCheckHeader
	DocumentID string `path:"document_id"`
	Version    int    `query:"version" minimum:"1" doc:"Revision to read; omitted reads the latest"`
}

// Resolve rejects a blank version, which Huma would otherwise read as omitted.
func (in *getDocumentInput) Resolve(ctx huma.Context) []error {
	u := ctx.URL()
	if query := u.Query(); query.Has("version") && query.Get("version") == "" {
		return []error{&huma.ErrorDetail{Location: "query.version", Message: "must be an integer of at least 1"}}
	}
	return nil
}

type getDocumentOutput struct {
	Body struct {
		Document  domain.DocumentDetailWithTheme `json:"document"`
		Revision  domain.RevisionDetailWithTheme `json:"revision"`
		Revisions []domain.RevisionMeta          `json:"revisions" nullable:"false"`
	}
}

type exportDocumentInput struct {
	MemberCheckHeader
	DocumentID string `path:"document_id"`
	// The body is optional: an empty body or {} exports the latest saved revision.
	Body *struct {
		Version *int `json:"version,omitempty" minimum:"1" doc:"Saved revision to export; omitted exports the latest"`
	} `required:"false"`
}

type exportDocumentOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		DownloadURL string `json:"download_url" doc:"Time-limited signed link to the stored PDF"`
		ExpiresAt   string `json:"expires_at" format:"date-time"`
	}
}

// BrowserWriteFields is the part of a browser document write that every operation sends. It is
// exported because Huma skips the fields of an unexported embedded struct.
// (rest-routes.md section 10.5). Value rules and the content shape are checked by the app.
type BrowserWriteFields struct {
	RequestKey string        `json:"request_key" doc:"Retry key, new for each save attempt"`
	Title      string        `json:"title"`
	Company    string        `json:"company,omitempty"`
	Role       string        `json:"role,omitempty"`
	JDText     string        `json:"jd_text,omitempty"`
	Content    rawJSONObject `json:"content" doc:"Browser draft (rest-routes.md section 10.3)"`
	// Replaces the stored overrides whole; omitted keeps them.
	ThemeOverrides rawJSONObject `json:"theme_overrides,omitempty" doc:"Partial theme (template-data.v1 section 3.3)"`
}

type createDocumentInput struct {
	MemberCheckHeader
	RawBody []byte
	Body    BrowserWriteFields
}

type copyDocumentInput struct {
	MemberCheckHeader
	DocumentID string `path:"document_id"`
	RawBody    []byte
	Body       struct {
		BaseVersion     int `json:"base_version" minimum:"1"`
		TemplateVersion int `json:"template_version,omitempty" minimum:"1" doc:"Omitted keeps the base revision's version"`
		BrowserWriteFields
	}
}

type appendDocumentInput struct {
	MemberCheckHeader
	DocumentID string `path:"document_id"`
	RawBody    []byte
	Body       struct {
		BaseVersion     int `json:"base_version" minimum:"1"`
		ExpectedVersion int `json:"expected_version" minimum:"1"`
		TemplateVersion int `json:"template_version,omitempty" minimum:"1" doc:"Omitted keeps the current version"`
		BrowserWriteFields
	}
}

type restoreDocumentInput struct {
	MemberCheckHeader
	DocumentID string `path:"document_id"`
	// A string, so that a malformed version reads as a missing one (404) rather than 400.
	Version string `path:"version" doc:"Revision to restore"`
	RawBody []byte
	Body    struct {
		RequestKey      string `json:"request_key" doc:"Retry key, new for each restore attempt"`
		ExpectedVersion int    `json:"expected_version" minimum:"1"`
	}
}

type browserWriteOutput struct {
	Body struct {
		Outcome  domain.SaveOutcome  `json:"outcome" enum:"created,copied,appended,restored"`
		Document domain.DocumentHead `json:"document"`
		Revision domain.RevisionMeta `json:"revision"`
	}
}

func registerDocumentRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	member := func(ctx context.Context) (string, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return "", mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		return auth.User.ID, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-documents",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/documents",
		Summary:     "List the signed-in member's saved documents",
		Tags:        []string{"documents"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *listDocumentsInput) (*listDocumentsOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		list, err := deps.cfg.App.ListDocumentsWithLatest(ctx, userID)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &listDocumentsOutput{}
		out.Body.Documents = list.Documents
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-document",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/documents/{document_id}",
		Summary:     "Read a saved document, one revision's frozen content and its revision list",
		Tags:        []string{"documents"},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *getDocumentInput) (*getDocumentOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		view, err := deps.cfg.App.GetDocumentWithTheme(ctx, userID, in.DocumentID, in.Version)
		if errors.Is(err, domain.ErrNotFound) {
			// The bare sentinel: a REST 404 carries no details (errors.v1 section 2).
			err = domain.ErrNotFound
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &getDocumentOutput{}
		out.Body.Document, out.Body.Revision, out.Body.Revisions = view.Document, view.Revision, view.Revisions
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "export-document",
		Method:      http.MethodPost,
		Path:        apiBasePath + "/documents/{document_id}/export",
		Summary:     "Render a saved revision to a PDF and return a signed download link",
		Tags:        []string{"documents"},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusServiceUnavailable},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *exportDocumentInput) (*exportDocumentOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		req := app.ExportRequest{UserID: userID, DocumentID: in.DocumentID, RequestID: requestIDFromContext(ctx)}
		if in.Body != nil && in.Body.Version != nil {
			req.Version = *in.Body.Version
		}
		// Export spends the member's RENDER_RATE token, shared with MCP render_document, after Huma
		// has already rejected invalid input.
		result, err := deps.cfg.App.Export(ctx, req)
		if errors.Is(err, domain.ErrNotFound) {
			// The bare sentinel: a REST 404 carries no details (errors.v1 section 2).
			err = domain.ErrNotFound
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &exportDocumentOutput{CacheControl: "no-store"}
		out.Body.DownloadURL = result.DownloadURL
		out.Body.ExpiresAt = result.ExpiresAt.UTC().Format(time.RFC3339)
		return out, nil
	})

	// written maps a browser write's result, with bare 404s as for reads.
	written := func(ctx context.Context, result domain.SaveResumeResult, err error) (*browserWriteOutput, error) {
		if errors.Is(err, domain.ErrNotFound) {
			err = domain.ErrNotFound
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &browserWriteOutput{}
		out.Body.Outcome, out.Body.Document, out.Body.Revision = result.Outcome, result.Document, result.Revision
		return out, nil
	}
	write := func(operationID, path, summary string, status int) huma.Operation {
		return huma.Operation{
			OperationID:   operationID,
			Method:        http.MethodPost,
			Path:          apiBasePath + path,
			Summary:       summary,
			Tags:          []string{"documents"},
			DefaultStatus: status,
			Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
				http.StatusNotFound, http.StatusConflict},
			Middlewares: memberOnly,
		}
	}

	huma.Register(api, write("create-document", "/documents", "Save a new resume from the browser editor", http.StatusCreated),
		func(ctx context.Context, in *createDocumentInput) (*browserWriteOutput, error) {
			auth, err := requireAuthSession(ctx, deps.cfg.Logger)
			if err != nil {
				return nil, err
			}
			result, err := deps.cfg.App.CreateBrowserResume(ctx, auth.Session, in.RawBody)
			return written(ctx, result, err)
		})
	huma.Register(api, write("copy-document", "/documents/{document_id}/copy", "Save a new resume copied from a revision", http.StatusCreated),
		func(ctx context.Context, in *copyDocumentInput) (*browserWriteOutput, error) {
			auth, err := requireAuthSession(ctx, deps.cfg.Logger)
			if err != nil {
				return nil, err
			}
			result, err := deps.cfg.App.CopyBrowserResume(ctx, auth.Session, in.DocumentID, in.RawBody)
			return written(ctx, result, err)
		})
	huma.Register(api, write("append-document-revision", "/documents/{document_id}/revisions", "Save the next revision of a resume", http.StatusOK),
		func(ctx context.Context, in *appendDocumentInput) (*browserWriteOutput, error) {
			auth, err := requireAuthSession(ctx, deps.cfg.Logger)
			if err != nil {
				return nil, err
			}
			result, err := deps.cfg.App.AppendBrowserResume(ctx, auth.Session, in.DocumentID, in.RawBody)
			return written(ctx, result, err)
		})
	huma.Register(api, write("restore-document-revision", "/documents/{document_id}/revisions/{version}/restore",
		"Restore an older revision of a resume as its next revision", http.StatusOK),
		func(ctx context.Context, in *restoreDocumentInput) (*browserWriteOutput, error) {
			auth, err := requireAuthSession(ctx, deps.cfg.Logger)
			if err != nil {
				return nil, err
			}
			result, err := deps.cfg.App.RestoreBrowserResume(ctx, auth.Session, in.DocumentID, in.Version, in.RawBody)
			return written(ctx, result, err)
		})
}
