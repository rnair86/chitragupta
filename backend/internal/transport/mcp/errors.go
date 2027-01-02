package mcptransport

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const jsonrpcCodeForbidden int64 = -32003

type errorBody struct {
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Details []domain.Detail `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

func toolSuccess(payload any) (*mcp.CallToolResult, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		StructuredContent: payload,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
	}, nil
}

func marshalErrorEnvelope(code, message string, details ...domain.Detail) (errorEnvelope, []byte) {
	body := errorBody{
		Code:    code,
		Message: message,
	}
	if len(details) > 0 {
		body.Details = details
	}
	env := errorEnvelope{Error: body}
	raw, err := json.Marshal(env)
	if err != nil {
		raw = []byte(`{"error":{"code":"internal_error","message":"An unexpected error occurred"}}`)
	}
	return env, raw
}

func toolError(code, message string, details ...domain.Detail) *mcp.CallToolResult {
	env, raw := marshalErrorEnvelope(code, message, details...)
	return &mcp.CallToolResult{
		IsError:           true,
		StructuredContent: env,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
	}
}

func promptJSONRPCError(rpcCode int64, code, message string, details ...domain.Detail) error {
	_, raw := marshalErrorEnvelope(code, message, details...)
	return &jsonrpc.Error{
		Code:    rpcCode,
		Message: message,
		Data:    raw,
	}
}

func mapToolError(ctx context.Context, logger *slog.Logger, requestID string, err error) *mcp.CallToolResult {
	var domErr *domain.Error
	if errors.As(err, &domErr) {
		if domErr.Code == "internal_error" && logger != nil {
			logger.LogAttrs(ctx, slog.LevelError, "mcp internal error",
				slog.String("request_id", requestID),
				slog.Any("error", err),
			)
		}
		return toolError(domErr.Code, domErr.Message, domErr.Details...)
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return toolError("not_found", "Not found")
	case errors.Is(err, domain.ErrConflict):
		return toolError("conflict", "Conflict")
	case errors.Is(err, domain.ErrInvalidInput):
		return toolError("invalid_input", "Some fields are not valid")
	case errors.Is(err, domain.ErrForbidden):
		return toolError("forbidden", "This token does not have the required scope for this tool")
	default:
		if logger != nil {
			logger.LogAttrs(ctx, slog.LevelError, "mcp internal error",
				slog.String("request_id", requestID),
				slog.Any("error", err),
			)
		}
		return toolError("internal_error", "An unexpected error occurred")
	}
}

func writeHTTPError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{
		Code:    code,
		Message: message,
	})
}
