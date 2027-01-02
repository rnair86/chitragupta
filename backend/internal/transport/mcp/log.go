package mcptransport

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func loggingMiddleware(logger *slog.Logger, isKnownTool, isKnownPrompt func(string) bool) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			start := time.Now()
			var toolName string
			var promptName string
			if req != nil {
				switch method {
				case "tools/call":
					if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && params != nil {
						if isKnownTool != nil && isKnownTool(params.Name) {
							toolName = params.Name
						} else {
							toolName = "(unknown)"
						}
					}
				case "prompts/get":
					if params, ok := req.GetParams().(*mcp.GetPromptParams); ok && params != nil {
						if isKnownPrompt != nil && isKnownPrompt(params.Name) {
							promptName = params.Name
						} else {
							promptName = "(unknown)"
						}
					}
				}
			}

			res, err := next(ctx, method, req)

			if logger != nil {
				outcome := "ok"
				if err != nil {
					if code := extractJSONRPCErrorCode(err); code != "" {
						outcome = "protocol_error:" + code
					} else {
						outcome = "protocol_error"
					}
				} else if callRes, ok := res.(*mcp.CallToolResult); ok && callRes.IsError {
					if code := extractToolErrorCode(callRes); code != "" {
						outcome = "tool_error:" + code
					} else {
						outcome = "tool_error"
					}
				}

				attrs := make([]slog.Attr, 0, 8)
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
				if promptName != "" {
					attrs = append(attrs, slog.String("prompt", promptName))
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

func extractJSONRPCErrorCode(err error) string {
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || len(rpcErr.Data) == 0 {
		return ""
	}
	var env errorEnvelope
	if json.Unmarshal(rpcErr.Data, &env) != nil {
		return ""
	}
	return env.Error.Code
}
