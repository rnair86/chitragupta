package mcptransport

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// The schemas are profile-write.v1 section 7.
var profileEntryInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version", "data"],
  "properties": {
    "schema_version": {"type": "integer", "const": 1},
    "idempotency_key": {
      "description": "Repeating a successful call with the same key returns its first answer and writes nothing.",
      "type": "string",
      "pattern": "^[A-Za-z0-9._:-]{1,128}$"
    },
    "entry_id": {"description": "Required to update an entry.", "$ref": "#/$defs/uuid"},
    "expected_version": {"description": "Required to update an entry: the version get_profile reported.", "type": "integer", "minimum": 1},
    "section_id": {"description": "Required to create an entry. Not allowed on an update.", "$ref": "#/$defs/uuid"},
    "data": {"type": "object"},
    "remove_highlight_ids": {
      "description": "Updates only: the only way to delete highlights.",
      "type": "array",
      "maxItems": 100,
      "items": {"$ref": "#/$defs/uuid"}
    },
    "display_style": {"type": "string", "enum": ["full", "compact"]},
    "is_featured": {"type": "boolean"}
  },
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    }
  }
}`)

var profileEntryOutputSchema = json.RawMessage(`{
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
      "required": ["revision", "entry"],
      "properties": {
        "revision": {
          "anyOf": [
            {
              "type": "object",
              "additionalProperties": false,
              "required": ["id", "version"],
              "properties": {"id": {"$ref": "#/$defs/uuid"}, "version": {"type": "integer", "minimum": 1}}
            },
            {"type": "null"}
          ]
        },
        "entry": {
          "type": "object",
          "additionalProperties": false,
          "required": ["entry_id", "section_id", "version", "outcome", "highlight_ids"],
          "properties": {
            "entry_id": {"$ref": "#/$defs/uuid"},
            "section_id": {"$ref": "#/$defs/uuid"},
            "version": {"type": "integer", "minimum": 1},
            "outcome": {"type": "string", "enum": ["created", "updated", "unchanged"]},
            "highlight_ids": {"type": "array", "items": {"$ref": "#/$defs/uuid"}}
          }
        }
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

const profileEntryDescription = "Create or update one entry of the Master Profile; data follows the section's " +
	"entry type. To create, send section_id from get_profile; new highlights carry text only, and every " +
	"create adds a new entry. Send an idempotency_key to retry safely when an answer is lost. To update, send entry_id and " +
	"expected_version. data replaces the stored fields, so an omitted optional field is cleared. " +
	"Highlights are merged instead: one with an id changes its text, one without is added, and only " +
	"remove_highlight_ids deletes."

func registerProfileWriteTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	register(&mcp.Tool{
		Name:         domain.AddOrUpdateProfileEntryTool,
		Description:  profileEntryDescription,
		InputSchema:  profileEntryInputSchema,
		OutputSchema: profileEntryOutputSchema,
	}, domain.ScopeProfileWrite, rawHandler(cfg, domain.AddOrUpdateProfileEntryTool, cfg.App.AddOrUpdateProfileEntry))
}
