// Package mcptransport is the inbound Streamable HTTP MCP adapter (/mcp).
package mcptransport

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// Config wires dependencies into the stateless Streamable HTTP MCP handler.
type Config struct {
	App                  *app.App
	Logger               *slog.Logger
	Version              string
	RequestIDFromContext func(context.Context) string
}

type extraToolReg struct {
	tool          *mcp.Tool
	requiredScope domain.TokenScope
	handler       mcp.ToolHandler
}

// Option customizes the MCP handler (used by tests to register test-only probe tools).
type Option func(*options)

type options struct {
	extraTools []extraToolReg
}

// WithExtraTool registers an additional scoped tool on the MCP server.
// Production binaries never pass this option.
func WithExtraTool(tool *mcp.Tool, requiredScope domain.TokenScope, handler mcp.ToolHandler) Option {
	return func(o *options) {
		o.extraTools = append(o.extraTools, extraToolReg{
			tool:          tool,
			requiredScope: requiredScope,
			handler:       handler,
		})
	}
}

// NewHandler builds the stateless JSON Streamable HTTP handler for /mcp.
// Callers mount it behind the shared Host, CrossOriginProtection and 1 MB body-limit middleware.
func NewHandler(cfg Config, opts ...Option) http.Handler {
	var o options
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	version := cfg.Version
	if version == "" {
		version = "dev"
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "chitragupta",
		Version: version,
	}, nil)

	scopes := newScopeRegistry(cfg.Logger)
	server.AddReceivingMiddleware(
		loggingMiddleware(cfg.Logger, scopes.isRegistered, scopes.isRegisteredPrompt),
		scopes.middleware(),
		promptValidationMiddleware(),
	)

	addScopedTool := func(tool *mcp.Tool, requiredScope domain.TokenScope, handler mcp.ToolHandler) {
		scopes.register(tool.Name, requiredScope)
		server.AddTool(tool, handler)
	}
	addScopedPrompt := func(prompt *mcp.Prompt, requiredScope domain.TokenScope, handler mcp.PromptHandler) {
		scopes.registerPrompt(prompt.Name, requiredScope)
		server.AddPrompt(prompt, handler)
	}

	registerProfileTools(addScopedTool, cfg)
	registerProfileWriteTools(addScopedTool, cfg)
	registerDocumentTools(addScopedTool, cfg)
	registerCoverLetterTools(addScopedTool, cfg)
	registerDocumentReadTools(addScopedTool, cfg)
	registerRenderTools(addScopedTool, cfg)
	registerPrompts(addScopedPrompt)
	for _, extra := range o.extraTools {
		addScopedTool(extra.tool, extra.requiredScope, extra.handler)
	}

	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true,
	})

	return authAndMethodMiddleware(cfg, streamable)
}
