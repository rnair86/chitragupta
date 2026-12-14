package httptransport

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type listDocumentsOutput struct {
	Body struct {
		Documents []domain.DocumentHead `json:"documents" nullable:"false"`
	}
}

type getDocumentInput struct {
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
		Document  domain.DocumentDetail `json:"document"`
		Revision  domain.RevisionDetail `json:"revision"`
		Revisions []domain.RevisionMeta `json:"revisions" nullable:"false"`
	}
}

func registerDocumentRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, domain.RoleUser)}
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
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *struct{}) (*listDocumentsOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		list, err := deps.cfg.App.ListDocuments(ctx, userID)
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
			http.StatusNotFound},
		Middlewares: memberOnly,
	}, func(ctx context.Context, in *getDocumentInput) (*getDocumentOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		view, err := deps.cfg.App.GetDocument(ctx, userID, in.DocumentID, in.Version)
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
}
