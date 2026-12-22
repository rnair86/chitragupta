package httptransport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const sessionCookieName = "chitragupta_session"

// memberHeaderName carries the member ID the SPA believes is signed in; requireSession compares it
// with the authenticated session.
const memberHeaderName = "X-Chitragupta-Member"

// MemberCheckHeader declares the optional member header on checked operations. It has no format or
// pattern so a malformed value reaches requireSession and is refused with 409, not 400.
type MemberCheckHeader struct {
	Member string `header:"X-Chitragupta-Member" required:"false" doc:"ID of the member the client believes is signed in; a missing or different value is refused with 409"`
}

type authSessionContextKey struct{}

func withAuthSession(ctx context.Context, auth app.AuthSession) context.Context {
	return context.WithValue(ctx, authSessionContextKey{}, auth)
}

func authSessionFromContext(ctx context.Context) (app.AuthSession, bool) {
	auth, ok := ctx.Value(authSessionContextKey{}).(app.AuthSession)
	return auth, ok
}

// requireAuthSession returns the authenticated session requireSession stored in ctx, or the
// mapped 401 when a handler ran without it.
func requireAuthSession(ctx context.Context, logger *slog.Logger) (app.AuthSession, error) {
	auth, ok := authSessionFromContext(ctx)
	if !ok {
		return app.AuthSession{}, mapDomainError(ctx, logger, domain.ErrUnauthorized, "Sign in to continue")
	}
	return auth, nil
}

func buildSessionCookie(token string, expiresAt time.Time, ttl time.Duration, secure bool) *http.Cookie {
	maxAge := int(ttl.Seconds())
	if maxAge <= 0 {
		maxAge = int(time.Until(expiresAt).Seconds())
	}
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func clearSessionCookie(secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// sessionMiddleware authenticates the session cookie, renews it if needed, and optionally enforces
// the must_change_password gate and required role.
type sessionGuards struct {
	app          *app.App
	cookieSecure bool
	logger       *slog.Logger
}

func (g *sessionGuards) requireSession(gateExempt, memberExempt bool, requiredRole domain.Role) func(huma.Context, func(huma.Context)) {
	return func(hctx huma.Context, next func(huma.Context)) {
		if g.app == nil {
			writeHumaError(hctx, http.StatusUnauthorized, "unauthorized", "Sign in to continue")
			return
		}

		token := ""
		if cookie, err := huma.ReadCookie(hctx, sessionCookieName); err == nil {
			token = cookie.Value
		}
		if token == "" {
			writeHumaError(hctx, http.StatusUnauthorized, "unauthorized", "Sign in to continue")
			return
		}

		auth, err := g.app.AuthenticateSession(hctx.Context(), token)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthorized) {
				writeHumaError(hctx, http.StatusUnauthorized, "unauthorized", "Sign in to continue")
				return
			}
			apiErr := mapDomainError(hctx.Context(), g.logger, err, "Sign in to continue")
			writeHumaError(hctx, apiErr.status, apiErr.Code, apiErr.Message, apiErr.Details...)
			return
		}

		if auth.Renewed {
			hctx.AppendHeader("Set-Cookie", buildSessionCookie(token, auth.Session.ExpiresAt, g.app.SessionTTL(), g.cookieSecure).String())
		}

		// The shared cookie may have switched accounts since this tab loaded, so the tab states which
		// member it believes it is. The check runs before every other gate so a mismatched tab learns
		// nothing about the signed-in account.
		if !memberExempt && hctx.Header(memberHeaderName) != auth.User.ID {
			writeHumaError(hctx, http.StatusConflict, "conflict", "The active account could not be confirmed. Reload and try again.", domain.Detail{
				Field:   "member",
				Message: "request member does not match the signed-in session",
			})
			return
		}

		if !gateExempt && auth.User.MustChangePassword {
			writeHumaError(hctx, http.StatusForbidden, "forbidden", "Change your password to continue", domain.Detail{
				Field:   "must_change_password",
				Message: "A new password is required",
			})
			return
		}

		if requiredRole != "" && auth.User.Role != requiredRole {
			writeHumaError(hctx, http.StatusForbidden, "forbidden", "You do not have access to this")
			return
		}

		next(huma.WithContext(hctx, withAuthSession(hctx.Context(), auth)))
	}
}

func writeHumaError(hctx huma.Context, status int, code, message string, details ...domain.Detail) {
	hctx.SetHeader("Content-Type", "application/json")
	hctx.SetStatus(status)
	body := APIError{
		Code:    code,
		Message: message,
		Details: details,
	}
	_ = writeJSONBody(hctx.BodyWriter(), body)
}
