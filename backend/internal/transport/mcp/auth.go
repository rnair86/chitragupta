package mcptransport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type (
	authTokenContextKey struct{}
	requestIDContextKey struct{}
)

func withAuthToken(ctx context.Context, auth app.AuthToken) context.Context {
	return context.WithValue(ctx, authTokenContextKey{}, auth)
}

func authTokenFromContext(ctx context.Context) (app.AuthToken, bool) {
	auth, ok := ctx.Value(authTokenContextKey{}).(app.AuthToken)
	return auth, ok
}

func withRequestID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDContextKey{}, id)
}

func requestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

func parseBearerToken(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	scheme, rest, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(rest)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

func authAndMethodMiddleware(cfg Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := ""
		if cfg.RequestIDFromContext != nil {
			reqID = cfg.RequestIDFromContext(r.Context())
		}
		ctx := withRequestID(r.Context(), reqID)
		r = r.WithContext(ctx)

		w.Header().Set("Cache-Control", "no-store")

		logRejection := func(status int, outcome string, auth *app.AuthToken) {
			if cfg.Logger == nil {
				return
			}
			attrs := make([]slog.Attr, 0, 6)
			if reqID != "" {
				attrs = append(attrs, slog.String("request_id", reqID))
			}
			if auth != nil {
				attrs = append(attrs,
					slog.String("user_id", auth.User.ID),
					slog.String("api_token_id", auth.Token.ID),
				)
			}
			attrs = append(attrs,
				slog.Int("status", status),
				slog.String("outcome", outcome),
				slog.Duration("duration", time.Since(start)),
			)
			cfg.Logger.LogAttrs(ctx, slog.LevelInfo, "mcp_http_rejected", attrs...)
		}

		// Step 4: POST only; non-POST gets 405 with Allow: POST (HEAD carries no body).
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
			} else {
				writeHTTPError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This route does not accept that method")
			}
			logRejection(http.StatusMethodNotAllowed, "method_not_allowed", nil)
			return
		}

		// Step 5: Bearer token authentication only (never session cookies).
		rawToken, ok := parseBearerToken(r.Header.Get("Authorization"))
		if !ok || cfg.App == nil {
			writeHTTPError(w, http.StatusUnauthorized, "unauthorized", "Valid API token required")
			logRejection(http.StatusUnauthorized, "unauthorized", nil)
			return
		}
		auth, err := cfg.App.AuthenticateAPIToken(ctx, rawToken)
		if errors.Is(err, domain.ErrUnauthorized) {
			writeHTTPError(w, http.StatusUnauthorized, "unauthorized", "Valid API token required")
			logRejection(http.StatusUnauthorized, "unauthorized", nil)
			return
		}
		if err != nil {
			if cfg.Logger != nil {
				cfg.Logger.LogAttrs(ctx, slog.LevelError, "mcp token authentication failed",
					slog.String("request_id", reqID),
					slog.Any("error", err),
				)
			}
			writeHTTPError(w, http.StatusInternalServerError, "internal_error", "An unexpected error occurred")
			logRejection(http.StatusInternalServerError, "internal_error", nil)
			return
		}

		// Step 6: Catch streaming body overflow (> 1 MB via MaxBytesReader) before the SDK reads it
		// so the response uses the errors.v1 JSON envelope.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxBytes *http.MaxBytesError
			if errors.As(err, &maxBytes) {
				writeHTTPError(w, http.StatusRequestEntityTooLarge, "invalid_input", "The request body is larger than 1 MB")
				logRejection(http.StatusRequestEntityTooLarge, "body_too_large", &auth)
				return
			}
			writeHTTPError(w, http.StatusBadRequest, "invalid_input", "Could not read request body")
			logRejection(http.StatusBadRequest, "read_error", &auth)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))

		r = r.WithContext(withAuthToken(ctx, auth))
		next.ServeHTTP(w, r)
	})
}
