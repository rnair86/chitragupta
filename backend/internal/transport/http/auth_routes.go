package httptransport

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type authUserResponse struct {
	ID                 string      `json:"id"`
	Username           string      `json:"username"`
	Role               domain.Role `json:"role"`
	MustChangePassword bool        `json:"must_change_password"`
}

type loginInput struct {
	Body struct {
		Username string `json:"username" pattern:"^[a-z0-9_.-]{3,32}$" minLength:"3" maxLength:"32"`
		Password string `json:"password"`
	}
}

type loginOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      authUserResponse
}

type logoutInput struct{}

type logoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type changePasswordInput struct {
	MemberCheckHeader
	Body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
}

type changePasswordOutput struct{}

type meInput struct{}

type meOutput struct {
	Body authUserResponse
}

func toAuthUserResponse(u domain.User) authUserResponse {
	return authUserResponse{
		ID:                 u.ID,
		Username:           u.Username,
		Role:               u.Role,
		MustChangePassword: u.MustChangePassword,
	}
}

func registerAuthRoutes(api huma.API, deps apiDeps) {
	huma.Register(api, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        apiBasePath + "/auth/login",
		Summary:     "Sign in with username and password",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusTooManyRequests},
	}, func(ctx context.Context, input *loginInput) (*loginOutput, error) {
		if deps.cfg.App == nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Username or password is not correct")
		}
		res, err := deps.cfg.App.Login(ctx, clientIPFromContext(ctx), input.Body.Username, input.Body.Password)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Username or password is not correct")
		}
		cookie := buildSessionCookie(res.Token, res.ExpiresAt, deps.cfg.App.SessionTTL(), deps.cfg.CookieSecure)
		return &loginOutput{
			SetCookie: *cookie,
			Body:      toAuthUserResponse(res.User),
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "auth-logout",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/auth/logout",
		Summary:       "Sign out of the current session",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized},
		Middlewares:   huma.Middlewares{deps.guards.requireSession(true, true, "")},
	}, func(ctx context.Context, _ *logoutInput) (*logoutOutput, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		if err := deps.cfg.App.Logout(ctx, auth.Session.ID); err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		cookie := clearSessionCookie(deps.cfg.CookieSecure)
		return &logoutOutput{SetCookie: *cookie}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-me",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/auth/me",
		Summary:     "Return the authenticated user",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusUnauthorized},
		Middlewares: huma.Middlewares{deps.guards.requireSession(true, true, "")},
	}, func(ctx context.Context, _ *meInput) (*meOutput, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		return &meOutput{Body: toAuthUserResponse(auth.User)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "auth-change-password",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/auth/change-password",
		Summary:       "Change the signed-in user's password",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusConflict},
		Middlewares:   huma.Middlewares{deps.guards.requireSession(true, false, "")},
	}, func(ctx context.Context, input *changePasswordInput) (*changePasswordOutput, error) {
		auth, ok := authSessionFromContext(ctx)
		if !ok {
			return nil, mapDomainError(ctx, deps.cfg.Logger, domain.ErrUnauthorized, "Sign in to continue")
		}
		if err := deps.cfg.App.ChangePassword(ctx, auth.Session, input.Body.CurrentPassword, input.Body.NewPassword); err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		return &changePasswordOutput{}, nil
	})
}
