package httptransport

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type apiTokenResponse struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	Scopes     []domain.TokenScope `json:"scopes" nullable:"false"`
	ExpiresAt  *string             `json:"expires_at" format:"date-time"`
	LastUsedAt *string             `json:"last_used_at" format:"date-time"`
	CreatedAt  string              `json:"created_at" format:"date-time"`
}

func toAPITokenResponse(t domain.APIToken) apiTokenResponse {
	scopes := make([]domain.TokenScope, len(t.Scopes))
	copy(scopes, t.Scopes)
	resp := apiTokenResponse{
		ID:        t.ID,
		Name:      t.Name,
		Scopes:    scopes,
		CreatedAt: t.CreatedAt.UTC().Format(time.RFC3339),
	}
	if t.ExpiresAt != nil {
		s := t.ExpiresAt.UTC().Format(time.RFC3339)
		resp.ExpiresAt = &s
	}
	if t.LastUsedAt != nil {
		s := t.LastUsedAt.UTC().Format(time.RFC3339)
		resp.LastUsedAt = &s
	}
	return resp
}

type listAPITokensInput struct{ MemberCheckHeader }

type listAPITokensOutput struct {
	Body struct {
		Tokens                 []apiTokenResponse `json:"tokens" nullable:"false"`
		ProfileTokenTTLSeconds int                `json:"profile_token_ttl_seconds"`
	}
}

type createAPITokenInput struct {
	MemberCheckHeader
	Body struct {
		Name             string   `json:"name"`
		Scopes           []string `json:"scopes" nullable:"false"`
		ExpiresInSeconds *int64   `json:"expires_in_seconds,omitempty" minimum:"1" maximum:"31536000"`
	}
}

type createAPITokenOutput struct {
	Body struct {
		Token     apiTokenResponse `json:"token"`
		Plaintext string           `json:"plaintext" doc:"Shown once; never stored in clear text and never returned again."`
	}
}

type revokeAPITokenInput struct {
	MemberCheckHeader
	TokenID string `path:"token_id"`
}

func registerTokenRoutes(api huma.API, deps apiDeps) {
	memberOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleUser)}
	member := func(ctx context.Context) (string, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return "", mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		return auth.User.ID, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-api-tokens",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/tokens",
		Summary:     "List the signed-in member's active API tokens",
		Tags:        []string{"tokens"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: memberOnly,
	}, func(ctx context.Context, _ *listAPITokensInput) (*listAPITokensOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		tokens, err := deps.cfg.App.ListAPITokens(ctx, userID)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &listAPITokensOutput{}
		out.Body.Tokens = make([]apiTokenResponse, 0, len(tokens))
		for _, tok := range tokens {
			out.Body.Tokens = append(out.Body.Tokens, toAPITokenResponse(tok))
		}
		out.Body.ProfileTokenTTLSeconds = int(deps.cfg.App.ProfileTokenTTL() / time.Second)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-api-token",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/tokens",
		Summary:       "Create a scoped API token and return its plaintext value once",
		Tags:          []string{"tokens"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *createAPITokenInput) (*createAPITokenOutput, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		var expiresIn *time.Duration
		if in.Body.ExpiresInSeconds != nil {
			const maxTokenLifetimeSeconds = int64(domain.MaxTokenLifetime / time.Second)
			secs := *in.Body.ExpiresInSeconds
			if secs <= 0 || secs > maxTokenLifetimeSeconds {
				msg := "Must be at least 1 second"
				if secs > maxTokenLifetimeSeconds {
					msg = "Cannot exceed 365 days"
				}
				return nil, mapDomainError(ctx, deps.cfg.Logger, &domain.Error{
					Code:    "invalid_input",
					Message: "Some fields are not valid",
					Details: []domain.Detail{{Field: "expires_in_seconds", Message: msg}},
				}, "Sign in to continue")
			}
			d := time.Duration(secs) * time.Second
			expiresIn = &d
		}
		tok, plaintext, err := deps.cfg.App.CreateAPIToken(ctx, userID, app.CreateTokenInput{
			Name:      in.Body.Name,
			Scopes:    in.Body.Scopes,
			ExpiresIn: expiresIn,
		})
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &createAPITokenOutput{}
		out.Body.Token = toAPITokenResponse(tok)
		out.Body.Plaintext = plaintext
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "revoke-api-token",
		Method:        http.MethodDelete,
		Path:          apiBasePath + "/tokens/{token_id}",
		Summary:       "Revoke one of the signed-in member's active API tokens",
		Tags:          []string{"tokens"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
		Middlewares:   memberOnly,
	}, func(ctx context.Context, in *revokeAPITokenInput) (*struct{}, error) {
		userID, err := member(ctx)
		if err != nil {
			return nil, err
		}
		if err := deps.cfg.App.RevokeAPIToken(ctx, userID, in.TokenID); err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return nil, nil
	})
}
