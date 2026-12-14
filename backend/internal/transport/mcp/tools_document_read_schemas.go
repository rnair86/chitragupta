package mcptransport

import "encoding/json"

// The schemas are docs/contracts/schemas made self-contained (save_resume.v1 section 2.8).
// TestDocumentReadSchemasMatchTheContract fails when they drift.
var listDocumentsInputSchema = json.RawMessage(`{"type": "object", "additionalProperties": false, "properties": {}}`)

var listDocumentsOutputSchema = json.RawMessage(`{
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
    }
  },
  "oneOf": [
    {
      "type": "object",
      "additionalProperties": false,
      "required": ["documents"],
      "properties": {"documents": {"type": "array", "items": {"$ref": "#/$defs/document"}}}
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

var getDocumentInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["document_id"],
  "properties": {
    "document_id": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"
    },
    "version": {"type": "integer", "minimum": 1}
  }
}`)

var getDocumentOutputSchema = json.RawMessage(`{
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
    "document_detail": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id", "kind", "title", "company", "role", "jd_text", "template", "version", "updated_at"],
      "properties": {
        "id": {"$ref": "#/$defs/uuid"},
        "kind": {"type": "string", "enum": ["resume", "cover_letter"]},
        "title": {"type": "string", "minLength": 1},
        "company": {"type": "string"},
        "role": {"type": "string"},
        "jd_text": {"type": "string"},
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
    },
    "revision_detail": {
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
        "created_at",
        "content",
        "theme"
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
        "created_at": {"$ref": "#/$defs/timestamp"},
        "content": {"type": "object", "additionalProperties": true},
        "theme": {"$ref": "#/$defs/theme"}
      }
    },
    "color": {"type": "string", "pattern": "^#[0-9a-f]{6}$"},
    "margin": {"type": "number", "minimum": 5, "maximum": 40},
    "family": {"type": "string", "minLength": 1, "maxLength": 100},
    "theme": {
      "type": "object",
      "additionalProperties": false,
      "required": ["theme_version", "page", "fonts", "colors", "layout"],
      "properties": {
        "theme_version": {"type": "integer", "const": 1},
        "page": {
          "type": "object",
          "additionalProperties": false,
          "required": ["paper", "margins_mm"],
          "properties": {
            "paper": {"type": "string", "enum": ["us-letter", "a4"]},
            "margins_mm": {
              "type": "object",
              "additionalProperties": false,
              "required": ["top", "right", "bottom", "left"],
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
          "required": ["body", "heading", "size_pt"],
          "properties": {
            "body": {"$ref": "#/$defs/family"},
            "heading": {"$ref": "#/$defs/family"},
            "size_pt": {"type": "number", "minimum": 8, "maximum": 14}
          }
        },
        "colors": {
          "type": "object",
          "additionalProperties": false,
          "required": ["text", "accent"],
          "properties": {"text": {"$ref": "#/$defs/color"}, "accent": {"$ref": "#/$defs/color"}}
        },
        "layout": {
          "type": "object",
          "additionalProperties": false,
          "required": ["company_grouping"],
          "properties": {"company_grouping": {"type": "boolean"}}
        }
      }
    }
  },
  "oneOf": [
    {
      "type": "object",
      "additionalProperties": false,
      "required": ["document", "revision", "revisions"],
      "properties": {
        "document": {"$ref": "#/$defs/document_detail"},
        "revision": {"$ref": "#/$defs/revision_detail"},
        "revisions": {"type": "array", "minItems": 1, "items": {"$ref": "#/$defs/revision"}}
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
