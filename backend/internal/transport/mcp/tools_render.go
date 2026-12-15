package mcptransport

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var renderDocumentInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["document_id"],
  "properties": {
    "document_id": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$",
      "description": "UUID of the saved document to render."
    },
    "version": {
      "type": "integer",
      "minimum": 1,
      "description": "Saved revision version to render. Omit to render the latest saved revision."
    },
    "include_file": {
      "type": "boolean",
      "default": false,
      "description": "When true, also return the PDF bytes as an MCP embedded resource."
    }
  }
}`)

var renderDocumentOutputSchema = json.RawMessage(`{
  "type": "object",
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    }
  },
  "oneOf": [
    {
      "type": "object",
      "additionalProperties": false,
      "required": ["document_id", "version", "format", "download_url", "expires_at", "size_bytes", "sha256", "filename"],
      "properties": {
        "document_id": {"$ref": "#/$defs/uuid"},
        "version": {"type": "integer", "minimum": 1},
        "format": {"type": "string", "const": "pdf"},
        "download_url": {"type": "string"},
        "expires_at": {"type": "string", "format": "date-time"},
        "size_bytes": {"type": "integer", "minimum": 1},
        "sha256": {"type": "string", "pattern": "^[0-9a-f]{64}$"},
        "filename": {"type": "string"}
      }
    },
    {
      "type": "object",
      "required": ["error"],
      "additionalProperties": false,
      "properties": {
        "error": {
          "type": "object",
          "required": ["code", "message"],
          "additionalProperties": false,
          "properties": {
            "code": {"type": "string"},
            "message": {"type": "string"},
            "details": {
              "type": "array",
              "minItems": 1,
              "items": {
                "type": "object",
                "additionalProperties": false,
                "properties": {
                  "index": {"type": "integer", "minimum": 0},
                  "field": {"type": "string"},
                  "message": {"type": "string"},
                  "retry_after_s": {"type": "integer", "minimum": 0},
                  "category": {"type": "string"}
                }
              }
            }
          }
        }
      }
    }
  ]
}`)

// renderResult is the success structuredContent of render_document.
type renderResult struct {
	DocumentID  string `json:"document_id"`
	Version     int    `json:"version"`
	Format      string `json:"format"`
	DownloadURL string `json:"download_url"`
	ExpiresAt   string `json:"expires_at"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	Filename    string `json:"filename"`
}

func registerRenderTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	register(&mcp.Tool{
		Name: "render_document",
		Description: "Render a saved document revision (the latest unless version is given) to a PDF and return a " +
			"time-limited signed download link. Repeat calls reuse the stored PDF. Set include_file to also receive the PDF bytes.",
		InputSchema:  renderDocumentInputSchema,
		OutputSchema: renderDocumentOutputSchema,
	}, domain.ScopeRead, renderDocumentHandler(cfg))
}

func renderDocumentHandler(cfg Config) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth, ok := authTokenFromContext(ctx)
		if !ok {
			return toolError("forbidden", "This token does not have the required scope for this tool"), nil
		}
		// The limiter comes first and counts even a call that fails validation (render_document.v1
		// section 1), so a refused member never makes the server parse the arguments.
		if err := cfg.App.AllowRender(ctx, auth.User.ID); err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}
		args, errRes := parseRenderArgs(req.Params.Arguments)
		if errRes != nil {
			return errRes, nil
		}
		result, err := cfg.App.ExportAdmitted(ctx, app.ExportRequest{
			UserID: auth.User.ID, DocumentID: args.documentID, Version: args.version,
			IncludeFile: args.includeFile, RequestID: requestIDFromContext(ctx),
		})
		if err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}
		out := renderResult{
			DocumentID: result.DocumentID, Version: result.Version, Format: result.Format,
			DownloadURL: result.DownloadURL, ExpiresAt: result.ExpiresAt.UTC().Format(time.RFC3339),
			SizeBytes: result.SizeBytes, SHA256: result.SHA256, Filename: result.Filename,
		}
		res, err := toolSuccess(out)
		if err != nil {
			return nil, fmt.Errorf("encoding render_document result: %w", err)
		}
		if args.includeFile {
			res.Content = append(res.Content, &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
				URI:      fmt.Sprintf("chitragupta://documents/%s/versions/%d.pdf", result.DocumentID, result.Version),
				MIMEType: "application/pdf",
				Blob:     result.PDF,
			}})
		}
		return res, nil
	}
}

type renderArgs struct {
	documentID  string
	version     int
	includeFile bool
}

// parseRenderArgs reads the arguments; version 0 means the latest.
func parseRenderArgs(raw json.RawMessage) (renderArgs, *mcp.CallToolResult) {
	fields, errRes := decodeStrictObjectArgs(raw)
	if errRes != nil {
		return renderArgs{}, errRes
	}
	invalid := func(field, message string) (renderArgs, *mcp.CallToolResult) {
		return renderArgs{}, toolError("invalid_input", "Some fields are not valid", domain.Detail{Field: field, Message: message})
	}
	var args renderArgs
	id, present := fields["document_id"]
	if !present {
		return invalid("document_id", "Required")
	}
	if err := json.Unmarshal(id, &args.documentID); err != nil || !domain.IsUUID(args.documentID) {
		return invalid("document_id", "Must be a UUID")
	}
	delete(fields, "document_id")
	if value, present := fields["version"]; present {
		var ok bool
		if args.version, ok = parseVersion(value); !ok {
			return invalid("version", "Must be a whole number of 1 or more")
		}
		delete(fields, "version")
	}
	if value, present := fields["include_file"]; present {
		// A pointer so an explicit null is refused rather than read as false.
		var include *bool
		if err := json.Unmarshal(value, &include); err != nil || include == nil {
			return invalid("include_file", "Must be true or false")
		}
		args.includeFile = *include
		delete(fields, "include_file")
	}
	if errRes := rejectUnknownFields(fields); errRes != nil {
		return renderArgs{}, errRes
	}
	return args, nil
}
