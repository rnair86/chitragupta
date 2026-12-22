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
      "description": "Not supported yet. Rejected with unsupported_field.",
      "type": "string",
      "pattern": "^[A-Za-z0-9._:-]{1,128}$"
    },
    "entry_id": {"description": "Updates are not supported yet. Rejected with unsupported_field.", "$ref": "#/$defs/uuid"},
    "expected_version": {"description": "Updates only. Rejected on a create.", "type": "integer", "minimum": 1},
    "section_id": {"description": "Required to create an entry.", "$ref": "#/$defs/uuid"},
    "data": {"type": "object"},
    "remove_highlight_ids": {
      "description": "Updates only. Rejected on a create.",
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

const profileEntryDescription = "Add one entry to a section of the Master Profile. Take section_id from " +
	"get_profile; data follows that section's entry type, and new highlights carry text only. " +
	"Every call adds a new entry, so do not repeat a call that succeeded. Updating an entry is not supported yet."

func registerProfileWriteTools(register func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	register(&mcp.Tool{
		Name:         domain.AddOrUpdateProfileEntryTool,
		Description:  profileEntryDescription,
		InputSchema:  profileEntryInputSchema,
		OutputSchema: profileEntryOutputSchema,
	}, domain.ScopeProfileWrite, rawHandler(cfg, domain.AddOrUpdateProfileEntryTool, cfg.App.AddOrUpdateProfileEntry))
}
