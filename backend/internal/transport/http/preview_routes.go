package httptransport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// previewWriteTimeout bounds how long one preview response may stay in memory for a slow reader
// (rest-routes.md section 11.1).
const previewWriteTimeout = 30 * time.Second

type previewDocumentInput struct {
	MemberCheckHeader
	RawBody []byte
	// Value rules and the content shape are checked by the app.
	Body struct {
		DraftID         string        `json:"draft_id" doc:"Identifies the tab's draft; a newer preview of it cancels an older one"`
		DocumentID      string        `json:"document_id,omitempty" doc:"Sent with base_version, or neither for a new resume"`
		BaseVersion     int           `json:"base_version,omitempty" minimum:"1"`
		Title           string        `json:"title"`
		Company         string        `json:"company,omitempty"`
		Role            string        `json:"role,omitempty"`
		TemplateVersion int           `json:"template_version,omitempty" minimum:"1" doc:"Needs document_id; omitted keeps the base revision's version"`
		ThemeOverrides  rawJSONObject `json:"theme_overrides,omitempty" doc:"Partial theme (template-data.v1 section 3.3)"`
		Content         rawJSONObject `json:"content" doc:"Browser draft (rest-routes.md section 10.3)"`
	}
}

// resolvedTheme is the complete theme Typst was given, already canonical JSON.
type resolvedTheme json.RawMessage

func (t resolvedTheme) MarshalJSON() ([]byte, error) { return t, nil }

// Schema describes the theme for the generated client (template-data.v1 section 3.2).
func (resolvedTheme) Schema(r huma.Registry) *huma.Schema {
	return r.Schema(reflect.TypeFor[resolvedThemeShape](), true, "ResolvedTheme")
}

type resolvedThemeShape struct {
	ThemeVersion int `json:"theme_version"`
	Page         struct {
		Paper     string `json:"paper" enum:"us-letter,a4"`
		MarginsMM struct {
			Top    float64 `json:"top"`
			Right  float64 `json:"right"`
			Bottom float64 `json:"bottom"`
			Left   float64 `json:"left"`
		} `json:"margins_mm"`
	} `json:"page"`
	Fonts struct {
		Body    string  `json:"body"`
		Heading string  `json:"heading"`
		SizePt  float64 `json:"size_pt"`
	} `json:"fonts"`
	Colors struct {
		Text   string `json:"text"`
		Accent string `json:"accent"`
	} `json:"colors"`
	Layout struct {
		CompanyGrouping bool `json:"company_grouping"`
	} `json:"layout"`
}

type previewDocumentBody struct {
	Pages                []string           `json:"pages" nullable:"false" doc:"One SVG document per page, in page order"`
	PageCount            int                `json:"page_count"`
	Theme                resolvedTheme      `json:"theme"`
	TemplateDefaultTheme resolvedTheme      `json:"template_default_theme" doc:"The selected template version's default theme, without document overrides"`
	Template             domain.TemplateRef `json:"template"`
}

func registerPreviewRoutes(api huma.API, deps apiDeps) {
	// A streamed response has no output type for Huma to read the schema from.
	schema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[previewDocumentBody](), true, "PreviewDocumentResponse")
	huma.Register(api, huma.Operation{
		OperationID: "preview-document",
		Method:      http.MethodPost,
		Path:        apiBasePath + "/documents/preview",
		Summary:     "Render an unsaved resume draft to SVG pages",
		Tags:        []string{"documents"},
		Responses: map[string]*huma.Response{"200": {
			Description: http.StatusText(http.StatusOK),
			Content:     map[string]*huma.MediaType{"application/json": {Schema: schema}},
		}},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError, http.StatusServiceUnavailable},
		Middlewares: huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)},
	}, func(ctx context.Context, in *previewDocumentInput) (*huma.StreamResponse, error) {
		auth, err := requireAuthSession(ctx, deps.cfg.Logger)
		if err != nil {
			return nil, err
		}
		result, done, err := deps.cfg.App.PreviewResume(ctx, auth.User.ID, requestIDFromContext(ctx), in.RawBody)
		if errors.Is(err, domain.ErrNotFound) {
			// The bare sentinel: a REST 404 carries no details (errors.v1 section 2).
			err = domain.ErrNotFound
		}
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			// The member's preview slot is held until the pages have been written.
			defer done()
			_, w := humago.Unwrap(hctx)
			// Not every writer supports deadlines (test recorders do not).
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(previewWriteTimeout))
			hctx.SetHeader("Content-Type", "application/json")
			hctx.SetHeader("Cache-Control", "no-store")
			// A failed write means the reader has gone, so there is no one left to tell.
			_ = writeJSONBody(hctx.BodyWriter(), previewDocumentBody{
				Pages: result.Pages, PageCount: result.PageCount, Theme: resolvedTheme(result.Theme),
				TemplateDefaultTheme: resolvedTheme(result.TemplateDefaultTheme), Template: result.Template,
			})
		}}, nil
	})
}
