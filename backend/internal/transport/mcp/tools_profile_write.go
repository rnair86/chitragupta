package mcptransport

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// entryItemProperties are the input fields of one entry, shared by both write tools.
const entryItemProperties = `
    "entry_id": {"description": "Required to update an entry.", "$ref": "#/$defs/uuid"},
    "expected_version": {"description": "Required to update an entry: the version get_profile reported.", "type": "integer", "minimum": 1},
    "section_id": {"description": "Creates only: the section the new entry joins. Not allowed on an update.", "$ref": "#/$defs/uuid"},
    "data": {"type": "object"},
    "remove_highlight_ids": {
      "description": "Updates only: the only way to delete highlights.",
      "type": "array",
      "maxItems": 100,
      "items": {"$ref": "#/$defs/uuid"}
    },
    "display_style": {"type": "string", "enum": ["full", "compact"]},
    "is_featured": {"type": "boolean"}`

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
    ` + entryItemProperties + `
  },
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    }
  }
}`)

var batchUpsertInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version"],
  "properties": {
    "schema_version": {"type": "integer", "const": 1},
    "idempotency_key": {
      "description": "Repeating a successful call with the same key returns its first answer and writes nothing.",
      "type": "string",
      "pattern": "^[A-Za-z0-9._:-]{1,128}$"
    },
    "basics": {
      "description": "Contact details and summaries. Every field is required; links, location and custom are replaced, summary_variants are merged by id.",
      "type": "object",
      "additionalProperties": false,
      "required": ["expected_version", "name", "title", "email", "phone", "location", "links", "summary_variants", "custom"],
      "properties": {
        "expected_version": {"description": "The basics version get_profile reported, 0 before the first save.", "type": "integer", "minimum": 0},
        "name": {"type": "string"},
        "title": {"type": "string"},
        "email": {"type": "string"},
        "phone": {"type": "string"},
        "location": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "address": {"type": "string"},
            "postalCode": {"type": "string"},
            "city": {"type": "string"},
            "region": {"type": "string"},
            "countryCode": {"type": "string"}
          }
        },
        "links": {
          "type": "array",
          "maxItems": 20,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["label", "url"],
            "properties": {"label": {"type": "string"}, "url": {"type": "string"}}
          }
        },
        "summary_variants": {
          "type": "array",
          "maxItems": 20,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["name", "summary"],
            "properties": {
              "id": {"description": "A current variant to update; omit to create. Unlisted variants are kept.", "$ref": "#/$defs/uuid"},
              "name": {"type": "string"},
              "headline": {"type": "string"},
              "summary": {"type": "string"}
            }
          }
        },
        "custom": {"type": "object"}
      }
    },
    "sections": {
      "type": "array",
      "maxItems": 50,
      "items": {
        "oneOf": [
          {
            "type": "object",
            "description": "Renames a section.",
            "additionalProperties": false,
            "required": ["section_id", "expected_version", "title"],
            "properties": {
              "section_id": {"$ref": "#/$defs/uuid"},
              "expected_version": {"description": "The version get_profile reported for the section.", "type": "integer", "minimum": 1},
              "title": {"type": "string"}
            }
          },
          {
            "type": "object",
            "description": "Creates a custom section.",
            "additionalProperties": false,
            "required": ["ref", "title"],
            "properties": {
              "ref": {"description": "A name for entries of this call to use as section_ref. Not stored.", "type": "string", "pattern": "^[A-Za-z0-9._:-]{1,64}$"},
              "title": {"type": "string"}
            }
          }
        ]
      }
    },
    "entries": {
      "type": "array",
      "maxItems": 200,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["data"],
        "properties": {
          "section_ref": {"description": "Creates only, instead of section_id: the ref of a section this call creates.", "type": "string", "pattern": "^[A-Za-z0-9._:-]{1,64}$"},
          ` + entryItemProperties + `
        }
      }
    }
  },
  "$defs": {
    "uuid": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    }
  }
}`)

// entryResultProperties are the keys of an entry result (profile-write.v1 section 5).
const entryResultProperties = `
            "entry_id": {"$ref": "#/$defs/uuid"},
            "section_id": {"$ref": "#/$defs/uuid"},
            "version": {"type": "integer", "minimum": 1},
            "outcome": {"type": "string", "enum": ["created", "updated", "unchanged"]},
            "highlight_ids": {"type": "array", "items": {"$ref": "#/$defs/uuid"}}`

// writeOutputSchema is the schema of a profile write's answer: the error envelope, or an object with
// the revision and the tool's own properties, all of them required.
func writeOutputSchema(required, properties string) json.RawMessage {
	return json.RawMessage(`{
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
      "required": ["revision", ` + required + `],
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
        },` + properties + `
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
}

var profileEntryOutputSchema = writeOutputSchema(`"entry"`, `
        "entry": {
          "type": "object",
          "additionalProperties": false,
          "required": ["entry_id", "section_id", "version", "outcome", "highlight_ids"],
          "properties": {`+entryResultProperties+`
          }
        }`)

var batchUpsertOutputSchema = writeOutputSchema(`"sections", "entries"`, `
        "basics": {
          "type": "object",
          "additionalProperties": false,
          "required": ["outcome", "version", "summary_variant_ids"],
          "properties": {
            "outcome": {"type": "string", "enum": ["created", "updated", "unchanged"]},
            "version": {"type": "integer", "minimum": 1},
            "summary_variant_ids": {"type": "array", "items": {"$ref": "#/$defs/uuid"}}
          }
        },
        "sections": {
          "type": "array",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["index", "section_id", "slug", "version", "outcome"],
            "properties": {
              "index": {"type": "integer", "minimum": 0},
              "ref": {"type": "string"},
              "section_id": {"$ref": "#/$defs/uuid"},
              "slug": {"type": "string"},
              "version": {"type": "integer", "minimum": 1},
              "outcome": {"type": "string", "enum": ["created", "updated", "unchanged"]}
            }
          }
        },
        "entries": {
          "type": "array",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["index", "entry_id", "section_id", "version", "outcome", "highlight_ids"],
            "properties": {
            "index": {"type": "integer", "minimum": 0},`+entryResultProperties+`
            }
          }
        }`)

const batchUpsertDescription = "Create and update many entries of the Master Profile, create or rename sections, and " +
	"set basics (contact details and summaries), in one all-or-nothing call recorded as one change. At most 200 entries and 50 sections. Each item of entries " +
	"works like add_or_update_profile_entry: section_id and data to create; entry_id, expected_version and data " +
	"to update. Each item of sections either renames (section_id, expected_version, title) or creates a custom " +
	"section (ref, title); a new entry names a section created in the same call with section_ref. basics takes " +
	"every field: links, location and custom are replaced, while summary_variants are merged by id and never " +
	"deleted. Basics are applied first, then sections. Undoing the change does not remove a created section. Results are in request order, and an " +
	"error names the item by index. Send an idempotency_key to retry safely when an answer is lost."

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
	register(&mcp.Tool{
		Name:         domain.BatchUpsertProfileEntriesTool,
		Description:  batchUpsertDescription,
		InputSchema:  batchUpsertInputSchema,
		OutputSchema: batchUpsertOutputSchema,
	}, domain.ScopeProfileWrite, rawHandler(cfg, domain.BatchUpsertProfileEntriesTool, cfg.App.BatchUpsertProfileEntries))
}
