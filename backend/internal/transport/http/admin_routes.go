package httptransport

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type adminUserResponse struct {
	ID                 string      `json:"id"`
	Username           string      `json:"username"`
	Role               domain.Role `json:"role"`
	MustChangePassword bool        `json:"must_change_password"`
	CanEditTemplates   bool        `json:"can_edit_templates"`
	DisabledAt         *string     `json:"disabled_at" format:"date-time"`
	CreatedAt          string      `json:"created_at" format:"date-time"`
}

func toAdminUserResponse(u domain.User) adminUserResponse {
	resp := adminUserResponse{
		ID:                 u.ID,
		Username:           u.Username,
		Role:               u.Role,
		MustChangePassword: u.MustChangePassword,
		CanEditTemplates:   u.CanEditTemplates,
		CreatedAt:          u.CreatedAt.UTC().Format(time.RFC3339),
	}
	if u.DisabledAt != nil {
		disabled := u.DisabledAt.UTC().Format(time.RFC3339)
		resp.DisabledAt = &disabled
	}
	return resp
}

type listUsersInput struct{ MemberCheckHeader }

type listUsersOutput struct {
	Body struct {
		Users []adminUserResponse `json:"users" nullable:"false"`
	}
}

type createUserInput struct {
	MemberCheckHeader
	Body struct {
		Username         string `json:"username" pattern:"^[a-z0-9_.-]{3,32}$" minLength:"3" maxLength:"32"`
		CanEditTemplates bool   `json:"can_edit_templates,omitempty"`
	}
}

type createUserOutput struct {
	Body struct {
		User              adminUserResponse `json:"user"`
		TemporaryPassword string            `json:"temporary_password" doc:"Shown once; never stored in clear text and never returned again."`
	}
}

func registerAdminRoutes(api huma.API, deps apiDeps) {
	adminOnly := huma.Middlewares{deps.guards.requireSession(false, false, domain.RoleAdmin)}

	huma.Register(api, huma.Operation{
		OperationID: "admin-list-users",
		Method:      http.MethodGet,
		Path:        apiBasePath + "/admin/users",
		Summary:     "List every user",
		Tags:        []string{"admin"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares: adminOnly,
	}, func(ctx context.Context, _ *listUsersInput) (*listUsersOutput, error) {
		users, err := deps.cfg.App.ListUsers(ctx)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &listUsersOutput{}
		out.Body.Users = make([]adminUserResponse, 0, len(users))
		for _, u := range users {
			out.Body.Users = append(out.Body.Users, toAdminUserResponse(u))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "admin-create-user",
		Method:        http.MethodPost,
		Path:          apiBasePath + "/admin/users",
		Summary:       "Create a member with a one-time temporary password",
		Tags:          []string{"admin"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
		Middlewares:   adminOnly,
	}, func(ctx context.Context, input *createUserInput) (*createUserOutput, error) {
		user, password, err := deps.cfg.App.CreateMemberWithTemporaryPassword(ctx, input.Body.Username, input.Body.CanEditTemplates)
		if err != nil {
			return nil, mapDomainError(ctx, deps.cfg.Logger, err, "Sign in to continue")
		}
		out := &createUserOutput{}
		out.Body.User = toAdminUserResponse(user)
		out.Body.TemporaryPassword = password
		return out, nil
	})
}
