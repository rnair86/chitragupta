package mcptransport

import (
	"context"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type scopeRegistry struct {
	toolScopes map[string]domain.TokenScope
	logger     *slog.Logger
}

func newScopeRegistry(logger *slog.Logger) *scopeRegistry {
	return &scopeRegistry{
		toolScopes: make(map[string]domain.TokenScope),
		logger:     logger,
	}
}

func (r *scopeRegistry) register(name string, required domain.TokenScope) {
	r.toolScopes[name] = required
}

func (r *scopeRegistry) isRegistered(name string) bool {
	_, ok := r.toolScopes[name]
	return ok
}

func (r *scopeRegistry) middleware() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			auth, hasAuth := authTokenFromContext(ctx)

			switch method {
			case "tools/list":
				res, err := next(ctx, method, req)
				if err != nil {
					return nil, err
				}
				listRes, ok := res.(*mcp.ListToolsResult)
				if !ok || listRes == nil {
					if r.logger != nil {
						r.logger.LogAttrs(ctx, slog.LevelError, "unexpected tools/list result type",
							slog.String("request_id", requestIDFromContext(ctx)),
						)
					}
					return nil, errors.New("unexpected tools/list result type")
				}
				filtered := make([]*mcp.Tool, 0, len(listRes.Tools))
				for _, tool := range listRes.Tools {
					reqScope, known := r.toolScopes[tool.Name]
					if known && hasAuth && domain.HasScope(auth.Token.Scopes, reqScope) {
						filtered = append(filtered, tool)
					}
				}
				out := *listRes
				out.Tools = filtered
				return &out, nil

			case "tools/call":
				if req == nil {
					return toolError("internal_error", "An unexpected error occurred"), nil
				}
				params, ok := req.GetParams().(*mcp.CallToolParamsRaw)
				if !ok || params == nil {
					if r.logger != nil {
						r.logger.LogAttrs(ctx, slog.LevelError, "unexpected tools/call params type",
							slog.String("request_id", requestIDFromContext(ctx)),
						)
					}
					return toolError("internal_error", "An unexpected error occurred"), nil
				}
				if reqScope, known := r.toolScopes[params.Name]; known {
					if !hasAuth || !domain.HasScope(auth.Token.Scopes, reqScope) {
						return toolError("forbidden", "This token does not have the required scope for this tool"), nil
					}
				}
			}

			return next(ctx, method, req)
		}
	}
}
