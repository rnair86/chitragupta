package mcptransport

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// themeInputDefs is the self-contained $defs shared by the document-write input schemas
// (template-data.v1.theme.schema.json's color, margin, family and partial_theme).
const themeInputDefs = `"color": {"type": "string", "pattern": "^#[0-9a-f]{6}$"},
    "margin": {"type": "number", "minimum": 5, "maximum": 40},
    "family": {"type": "string", "minLength": 1, "maxLength": 100},
    "partial_theme": {
      "description": "Document theme overrides (Phase 11): the theme's keys, every one optional, without theme_version.",
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "page": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "paper": {"type": "string", "enum": ["us-letter", "a4"]},
            "margins_mm": {
              "type": "object",
              "additionalProperties": false,
              "properties": {
                "top": {"$ref": "#/$defs/margin"},
                "right": {"$ref": "#/$defs/margin"},
                "bottom": {"$ref": "#/$defs/margin"},
                "left": {"$ref": "#/$defs/margin"}
              }
            }
          }
        },
        "fonts": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "body": {"$ref": "#/$defs/family"},
            "heading": {"$ref": "#/$defs/family"},
            "size_pt": {"type": "number", "minimum": 8, "maximum": 14}
          }
        },
        "colors": {
          "type": "object",
          "additionalProperties": false,
          "properties": {"text": {"$ref": "#/$defs/color"}, "accent": {"$ref": "#/$defs/color"}}
        },
        "layout": {
          "type": "object",
          "additionalProperties": false,
          "properties": {"company_grouping": {"type": "boolean"}}
        }
      }
    }`

// The schemas are docs/contracts/schemas made self-contained (save_resume.v1 section 2.8).
var saveResumeInputSchema = json.RawMessage(`{
  "description": "The whole selection is sent on every save.",
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version", "content"],
  "properties": {
    "schema_version": {"type": "integer", "const": 1},
    "idempotency_key": {"type": "string", "pattern": "^[A-Za-z0-9._:-]{1,128}$"},
    "document_id": {"$ref": "#/$defs/uuid"},
    "expected_version": {"type": "integer", "minimum": 1},
    "base_document_id": {"$ref": "#/$defs/uuid"},
    "title": {"type": "string"},
    "company": {"type": "string"},
    "role": {"type": "string"},
    "jd_text": {"type": "string"},
    "theme_overrides": {
      "description": "Partial theme overriding the template defaults for this document. Whole-object semantics: omitted keeps existing overrides on append or copies the base document's overrides on copy; {} clears all overrides; a non-empty object replaces the entire object.",
      "$ref": "#/$defs/partial_theme"
    },
    "content": {"$ref": "#/$defs/content"}
  },
  "allOf": [
    {"not": {"required": ["document_id", "base_document_id"]}},
    {"if": {"required": ["document_id"]}, "then": {"required": ["expected_version"]}},
    {"if": {"required": ["expected_version"]}, "then": {"required": ["document_id"]}},
    {"if": {"not": {"required": ["document_id"]}}, "then": {"required": ["title"]}}
  ],
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    },
    "content": {
      "type": "object",
      "additionalProperties": false,
      "required": ["sections"],
      "properties": {
        "summary_variant_id": {"$ref": "#/$defs/uuid"},
        "headline_override": {"description": "Replaces the resolved headline on this resume, at most 200 characters; an empty string leaves it without one.", "type": "string"},
        "summary_override": {"description": "Replaces the resolved summary on this resume, at most 10000 characters; an empty string leaves it without one.", "type": "string"},
        "sections": {"type": "array", "maxItems": 50, "items": {"$ref": "#/$defs/section"}}
      }
    },
    "section": {
      "type": "object",
      "additionalProperties": false,
      "required": ["section_id", "entries"],
      "properties": {
        "section_id": {"$ref": "#/$defs/uuid"},
        "title_override": {"description": "Replaces the section title on this resume, 1 to 200 characters.", "type": "string"},
        "entries": {"type": "array", "maxItems": 200, "items": {"$ref": "#/$defs/entry"}}
      }
    },
    "entry": {
      "type": "object",
      "additionalProperties": false,
      "required": ["entry_id"],
      "properties": {
        "entry_id": {"$ref": "#/$defs/uuid"},
        "highlight_ids": {"type": "array", "maxItems": 100, "items": {"$ref": "#/$defs/uuid"}},
        "display_style": {
          "description": "work and volunteer entries only.",
          "type": "string",
          "enum": ["full", "compact"]
        },
        "is_featured": {"description": "skill entries only.", "type": "boolean"},
        "field_overrides": {
          "description": "Keys are the entry type's text, longtext, date, url and enum fields. An empty value removes an optional field from this resume.",
          "type": "object",
          "additionalProperties": {"type": "string"}
        },
        "highlight_overrides": {
          "description": "Replaces the text of selected highlights, on entry types with highlights.",
          "type": "array",
          "maxItems": 100,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["id", "text"],
            "properties": {"id": {"$ref": "#/$defs/uuid"}, "text": {"type": "string"}}
          }
        }
      }
    },
    ` + themeInputDefs + `
  }
}`)

var saveResumeOutputSchema = json.RawMessage(`{
  "type": "object",
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    },
    "timestamp": {"type": "string", "format": "date-time"},
    "template_ref": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id", "builtin_key", "name", "version"],
      "properties": {
        "id": {"$ref": "#/$defs/uuid"},
        "builtin_key": {"type": ["string", "null"]},
        "name": {"type": "string"},
        "version": {"type": "integer", "minimum": 1}
      }
    },
    "document": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id", "kind", "title", "company", "role", "template", "version", "updated_at"],
      "properties": {
        "id": {"$ref": "#/$defs/uuid"},
        "kind": {"type": "string", "enum": ["resume", "cover_letter"]},
        "title": {"type": "string", "minLength": 1},
        "company": {"type": "string"},
        "role": {"type": "string"},
        "template": {"$ref": "#/$defs/template_ref"},
        "version": {"type": "integer", "minimum": 1},
        "updated_at": {"$ref": "#/$defs/timestamp"}
      }
    },
    "revision": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "id",
        "version",
        "content_schema_version",
        "template",
        "source_profile_revision_id",
        "created_by",
        "api_token_id",
        "api_token_name",
        "created_at"
      ],
      "properties": {
        "id": {"$ref": "#/$defs/uuid"},
        "version": {"type": "integer", "minimum": 1},
        "content_schema_version": {"type": "integer", "minimum": 1},
        "template": {
          "type": "object",
          "additionalProperties": false,
          "required": ["id", "version"],
          "properties": {"id": {"$ref": "#/$defs/uuid"}, "version": {"type": "integer", "minimum": 1}}
        },
        "source_profile_revision_id": {"anyOf": [{"$ref": "#/$defs/uuid"}, {"type": "null"}]},
        "created_by": {"type": "string", "enum": ["agent", "user"]},
        "api_token_id": {"anyOf": [{"$ref": "#/$defs/uuid"}, {"type": "null"}]},
        "api_token_name": {"type": ["string", "null"]},
        "created_at": {"$ref": "#/$defs/timestamp"}
      }
    }
  },
  "oneOf": [
    {
      "type": "object",
      "additionalProperties": false,
      "required": ["outcome", "document", "revision"],
      "properties": {
        "outcome": {"type": "string", "enum": ["created", "appended", "copied"]},
        "document": {"$ref": "#/$defs/document"},
        "revision": {"$ref": "#/$defs/revision"}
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

const saveResumeDescription = "Save a tailored resume as a new immutable revision. Select section, entry, highlight and " +
	"summary variant IDs from get_profile, in print order; the server copies their current text. " +
	"With no target ID it creates a resume (title required). document_id with expected_version appends to " +
	"that resume. base_document_id copies it into a new one. Send an idempotency_key to make retries safe."

func registerDocumentTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	register(&mcp.Tool{
		Name:         domain.SaveResumeTool,
		Description:  saveResumeDescription,
		InputSchema:  saveResumeInputSchema,
		OutputSchema: saveResumeOutputSchema,
	}, domain.ScopeDocumentsWrite, rawHandler(cfg, domain.SaveResumeTool, cfg.App.SaveResume))
}

// rawHandler hands the raw arguments to a use case that applies every rule itself in its contract's
// order and returns the result's compact JSON.
func rawHandler(cfg Config, tool string, call func(context.Context, app.AuthToken, []byte) ([]byte, error)) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth, ok := authTokenFromContext(ctx)
		if !ok || cfg.App == nil {
			if cfg.Logger != nil {
				cfg.Logger.LogAttrs(ctx, slog.LevelError, "tool call without an authenticated app",
					slog.String("tool", tool),
					slog.String("request_id", requestIDFromContext(ctx)),
				)
			}
			return toolError("internal_error", "An unexpected error occurred"), nil
		}
		args := req.Params.Arguments
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		result, err := call(ctx, auth, args)
		if err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(result),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(result)}},
		}, nil
	}
}
