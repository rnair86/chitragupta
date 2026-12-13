package mcptransport

import (
	"context"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func loggingMiddleware(logger *slog.Logger, isKnownTool func(string) bool) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			start := time.Now()
			var toolName string
			if method == "tools/call" && req != nil {
				if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
					if isKnownTool != nil && isKnownTool(params.Name) {
						toolName = params.Name
					} else {
						toolName = "(unknown)"
					}
				}
			}

			res, err := next(ctx, method, req)

			if logger != nil {
				outcome := "ok"
				if err != nil {
					outcome = "protocol_error"
				} else if callRes, ok := res.(*mcp.CallToolResult); ok && callRes.IsError {
					if code := extractToolErrorCode(callRes); code != "" {
						outcome = "tool_error:" + code
					} else {
						outcome = "tool_error"
					}
				}

				attrs := make([]slog.Attr, 0, 7)
				if reqID := requestIDFromContext(ctx); reqID != "" {
					attrs = append(attrs, slog.String("request_id", reqID))
				}
				if auth, ok := authTokenFromContext(ctx); ok {
					attrs = append(attrs,
						slog.String("user_id", auth.User.ID),
						slog.String("api_token_id", auth.Token.ID),
					)
				}
				attrs = append(attrs, slog.String("rpc_method", method))
				if toolName != "" {
					attrs = append(attrs, slog.String("tool", toolName))
				}
				attrs = append(attrs,
					slog.String("outcome", outcome),
					slog.Duration("duration", time.Since(start)),
				)
				logger.LogAttrs(ctx, slog.LevelInfo, "mcp_request", attrs...)
			}

			return res, err
		}
	}
}

func extractToolErrorCode(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	if env, ok := res.StructuredContent.(errorEnvelope); ok {
		return env.Error.Code
	}
	if env, ok := res.StructuredContent.(*errorEnvelope); ok && env != nil {
		return env.Error.Code
	}
	return ""
}
