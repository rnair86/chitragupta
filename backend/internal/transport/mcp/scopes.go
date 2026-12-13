package mcptransport

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type scopeRegistry struct {
	toolScopes map[string]domain.TokenScope
}

func newScopeRegistry() *scopeRegistry {
	return &scopeRegistry{
		toolScopes: make(map[string]domain.TokenScope),
	}
}

func (r *scopeRegistry) register(name string, required domain.TokenScope) {
	r.toolScopes[name] = required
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
					return res, nil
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
				if req != nil {
					if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
						if reqScope, known := r.toolScopes[params.Name]; known {
							if !hasAuth || !domain.HasScope(auth.Token.Scopes, reqScope) {
								return toolError("forbidden", "This token does not have the required scope for this tool"), nil
							}
						}
					}
				}
			}

			return next(ctx, method, req)
		}
	}
}
