package httptransport

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type listFontsInput struct{ MemberCheckHeader }

type listFontsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Fonts []domain.FontFamily `json:"fonts" nullable:"false"`
	}
}

func registerFontRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	huma.Register(api, huma.Operation{
		OperationID: "list-fonts",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/fonts",
		Summary:     "List the font families available to templates",
		Tags:        []string{"fonts"},
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict,
			http.StatusInternalServerError},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *listFontsInput) (*listFontsOutput, error) {
		fonts, err := deps.cfg.App.ListFonts(ctx)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		if fonts == nil {
			fonts = []domain.FontFamily{}
		}
		out := &listFontsOutput{CacheControl: "no-store"}
		out.Body.Fonts = fonts
		return out, nil
	})
}
