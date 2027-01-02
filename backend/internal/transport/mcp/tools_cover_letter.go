package mcptransport

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// The schema is docs/contracts/schemas/save_cover_letter.v1.input.schema.json made self-contained
// (save_cover_letter.v1 section 2.4).
var saveCoverLetterInputSchema = json.RawMessage(`{
  "description": "The whole cover letter is sent on every save.",
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version", "markdown"],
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
      "description": "Partial theme overriding the template defaults for this cover letter. Whole-object semantics: omitted keeps existing overrides on append or copies the base document's overrides on copy; {} clears all overrides; a non-empty object replaces the entire object.",
      "$ref": "#/$defs/partial_theme"
    },
    "markdown": {
      "description": "Cover letter in optional '---' key: value front matter (no YAML quotes or | / > block markers; indent continuation lines for sender_address and recipient_address) followed by allowed Markdown body (paragraphs, bold, italic, flat bullet/numbered lists, http/https/mailto links; no headings, tables, code blocks, blockquotes, images or raw HTML). Max 65536 UTF-8 bytes.",
      "type": "string",
      "minLength": 1,
      "maxLength": 65536
    }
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
    "color": {"type": "string", "pattern": "^#[0-9a-f]{6}$"},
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
    }
  }
}`)

// saveCoverLetterOutputSchema follows docs/contracts/schemas/save_cover_letter.v1.outputs.schema.json,
// which reuses the save_resume result and error envelopes unchanged.
var saveCoverLetterOutputSchema = saveResumeOutputSchema

const saveCoverLetterDescription = "Save a Markdown-subset cover letter as a new immutable revision. With no target ID it " +
	"creates a cover letter (title required). document_id with expected_version appends to that cover letter. " +
	"base_document_id copies its template version and theme overrides into a new one. Send an idempotency_key to " +
	"make retries safe."

func registerCoverLetterTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	register(&mcp.Tool{
		Name:         domain.SaveCoverLetterTool,
		Description:  saveCoverLetterDescription,
		InputSchema:  saveCoverLetterInputSchema,
		OutputSchema: saveCoverLetterOutputSchema,
	}, domain.ScopeDocumentsWrite, rawHandler(cfg, domain.SaveCoverLetterTool, cfg.App.SaveCoverLetter))
}
