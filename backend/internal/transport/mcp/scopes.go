package mcptransport

import (
	"context"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type scopeRegistry struct {
	toolScopes   map[string]domain.TokenScope
	promptScopes map[string]domain.TokenScope
	logger       *slog.Logger
}

func newScopeRegistry(logger *slog.Logger) *scopeRegistry {
	return &scopeRegistry{
		toolScopes:   make(map[string]domain.TokenScope),
		promptScopes: make(map[string]domain.TokenScope),
		logger:       logger,
	}
}

func (r *scopeRegistry) register(name string, required domain.TokenScope) {
	r.toolScopes[name] = required
}

func (r *scopeRegistry) isRegistered(name string) bool {
	_, ok := r.toolScopes[name]
	return ok
}

func (r *scopeRegistry) registerPrompt(name string, required domain.TokenScope) {
	r.promptScopes[name] = required
}

func (r *scopeRegistry) isRegisteredPrompt(name string) bool {
	_, ok := r.promptScopes[name]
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

			case "prompts/list":
				res, err := next(ctx, method, req)
				if err != nil {
					return nil, err
				}
				listRes, ok := res.(*mcp.ListPromptsResult)
				if !ok || listRes == nil {
					if r.logger != nil {
						r.logger.LogAttrs(ctx, slog.LevelError, "unexpected prompts/list result type",
							slog.String("request_id", requestIDFromContext(ctx)),
						)
					}
					return nil, errors.New("unexpected prompts/list result type")
				}
				filtered := make([]*mcp.Prompt, 0, len(listRes.Prompts))
				for _, prompt := range listRes.Prompts {
					reqScope, known := r.promptScopes[prompt.Name]
					if known && hasAuth && domain.HasScope(auth.Token.Scopes, reqScope) {
						filtered = append(filtered, prompt)
					}
				}
				out := *listRes
				out.Prompts = filtered
				return &out, nil

			case "prompts/get":
				if req == nil {
					return nil, promptJSONRPCError(jsonrpc.CodeInternalError, "internal_error", "An unexpected error occurred")
				}
				params, ok := req.GetParams().(*mcp.GetPromptParams)
				if !ok || params == nil {
					if r.logger != nil {
						r.logger.LogAttrs(ctx, slog.LevelError, "unexpected prompts/get params type",
							slog.String("request_id", requestIDFromContext(ctx)),
						)
					}
					return nil, promptJSONRPCError(jsonrpc.CodeInternalError, "internal_error", "An unexpected error occurred")
				}
				if reqScope, known := r.promptScopes[params.Name]; known {
					if !hasAuth || !domain.HasScope(auth.Token.Scopes, reqScope) {
						return nil, promptJSONRPCError(jsonrpcCodeForbidden, "forbidden", "This token does not have the required scope for this prompt")
					}
				}
			}

			return next(ctx, method, req)
		}
	}
}
