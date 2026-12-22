package mcptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

var getProfileInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "view": {
      "type": "string",
      "enum": ["full", "summary"],
      "default": "full",
      "description": "Response layout: full profile with entry data and field definitions, or summary headers without highlight text."
    },
    "include_hidden": {
      "type": "boolean",
      "default": false,
      "description": "When true, includes live sections with is_hidden=true. Soft-deleted sections and entries are never returned."
    }
  }
}`)

var getProfileOutputSchema = json.RawMessage(`{
  "type": "object",
  "$defs": {
    "basics": {
      "type": "object",
      "required": ["name", "title", "email", "phone", "location", "links", "summary_variants", "custom", "version"],
      "additionalProperties": false,
      "properties": {
        "name": { "type": "string" },
        "title": { "type": "string" },
        "email": { "type": "string" },
        "phone": { "type": "string" },
        "location": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "address": { "type": "string" },
            "postalCode": { "type": "string" },
            "city": { "type": "string" },
            "region": { "type": "string" },
            "countryCode": { "type": "string" }
          }
        },
        "links": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["label", "url"],
            "additionalProperties": false,
            "properties": {
              "label": { "type": "string" },
              "url": { "type": "string" }
            }
          }
        },
        "summary_variants": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["id", "name", "summary"],
            "additionalProperties": false,
            "properties": {
              "id": { "type": "string" },
              "name": { "type": "string" },
              "headline": { "type": "string" },
              "summary": { "type": "string" }
            }
          }
        },
        "custom": { "type": "object", "additionalProperties": true },
        "version": { "type": "integer", "minimum": 0 }
      }
    },
    "entry_type": {
      "type": "string",
      "enum": ["work", "education", "project", "skill", "certificate", "award", "publication", "volunteer", "language", "interest", "generic"]
    },
    "summary_entry_data": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "name": { "type": "string" },
        "position": { "type": "string" },
        "employment_type": { "type": "string" },
        "location": { "type": "string" },
        "startDate": { "type": "string" },
        "endDate": { "type": "string" },
        "institution": { "type": "string" },
        "area": { "type": "string" },
        "studyType": { "type": "string" },
        "score": { "type": "string" },
        "status": { "type": "string" },
        "category": { "type": "string" },
        "level": { "type": "string" },
        "issuer": { "type": "string" },
        "date": { "type": "string" },
        "title": { "type": "string" },
        "awarder": { "type": "string" },
        "publisher": { "type": "string" },
        "releaseDate": { "type": "string" },
        "organization": { "type": "string" },
        "language": { "type": "string" },
        "fluency": { "type": "string" },
        "subtitle": { "type": "string" }
      }
    }
  },
  "oneOf": [
    {
      "type": "object",
      "required": ["view", "basics", "sections", "field_definitions"],
      "additionalProperties": false,
      "properties": {
        "view": { "type": "string", "enum": ["full"] },
        "basics": { "$ref": "#/$defs/basics" },
        "sections": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["id", "slug", "title", "entry_type", "sort_order", "is_hidden", "is_custom", "version", "entries"],
            "additionalProperties": false,
            "properties": {
              "id": { "type": "string" },
              "slug": { "type": "string" },
              "title": { "type": "string" },
              "entry_type": { "$ref": "#/$defs/entry_type" },
              "sort_order": { "type": "integer" },
              "is_hidden": { "type": "boolean" },
              "is_custom": { "type": "boolean" },
              "version": { "type": "integer", "minimum": 1 },
              "entries": {
                "type": "array",
                "items": {
                  "type": "object",
                  "required": ["id", "data", "display_style", "is_featured", "sort_order", "version", "updated_at"],
                  "additionalProperties": false,
                  "properties": {
                    "id": { "type": "string" },
                    "data": { "type": "object", "additionalProperties": true },
                    "display_style": { "type": "string" },
                    "is_featured": { "type": "boolean" },
                    "sort_order": { "type": "integer" },
                    "version": { "type": "integer", "minimum": 1 },
                    "updated_at": { "type": "string", "format": "date-time" }
                  }
                }
              }
            }
          }
        },
        "field_definitions": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["entry_type", "fields"],
            "additionalProperties": false,
            "properties": {
              "entry_type": { "$ref": "#/$defs/entry_type" },
              "fields": {
                "type": "array",
                "items": {
                  "type": "object",
                  "required": ["key", "label", "kind", "required"],
                  "additionalProperties": false,
                  "properties": {
                    "key": { "type": "string" },
                    "label": { "type": "string" },
                    "kind": {
                      "type": "string",
                      "enum": ["text", "longtext", "date", "url", "list", "enum", "highlights"]
                    },
                    "required": { "type": "boolean" },
                    "enum_values": {
                      "type": "array",
                      "items": { "type": "string" }
                    }
                  }
                }
              }
            }
          }
        }
      }
    },
    {
      "type": "object",
      "required": ["view", "basics", "sections"],
      "additionalProperties": false,
      "properties": {
        "view": { "type": "string", "enum": ["summary"] },
        "basics": { "$ref": "#/$defs/basics" },
        "sections": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["id", "slug", "title", "entry_type", "sort_order", "is_hidden", "is_custom", "version", "entries"],
            "additionalProperties": false,
            "properties": {
              "id": { "type": "string" },
              "slug": { "type": "string" },
              "title": { "type": "string" },
              "entry_type": { "$ref": "#/$defs/entry_type" },
              "sort_order": { "type": "integer" },
              "is_hidden": { "type": "boolean" },
              "is_custom": { "type": "boolean" },
              "version": { "type": "integer", "minimum": 1 },
              "entries": {
                "type": "array",
                "items": {
                  "type": "object",
                  "required": ["id", "data", "display_style", "is_featured", "sort_order", "version", "updated_at", "highlight_count"],
                  "additionalProperties": false,
                  "properties": {
                    "id": { "type": "string" },
                    "data": { "$ref": "#/$defs/summary_entry_data" },
                    "display_style": { "type": "string" },
                    "is_featured": { "type": "boolean" },
                    "sort_order": { "type": "integer" },
                    "version": { "type": "integer", "minimum": 1 },
                    "updated_at": { "type": "string", "format": "date-time" },
                    "highlight_count": { "type": "integer", "minimum": 0 }
                  }
                }
              }
            }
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
            "code": { "type": "string" },
            "message": { "type": "string" },
            "details": {
              "type": "array",
              "minItems": 1,
              "items": {
                "type": "object",
                "additionalProperties": false,
                "properties": {
                  "index": { "type": "integer", "minimum": 0 },
                  "field": { "type": "string" },
                  "message": { "type": "string" },
                  "retry_after_s": { "type": "integer", "minimum": 0 },
                  "category": { "type": "string" }
                }
              }
            }
          }
        }
      }
    }
  ]
}`)

type mcpProfileLocation struct {
	Address     string `json:"address,omitempty"`
	PostalCode  string `json:"postalCode,omitempty"`
	City        string `json:"city,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	Region      string `json:"region,omitempty"`
}

type mcpProfileLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type mcpSummaryVariant struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Headline string `json:"headline,omitempty"`
	Summary  string `json:"summary"`
}

type mcpProfileBasics struct {
	Name            string              `json:"name"`
	Title           string              `json:"title"`
	Email           string              `json:"email"`
	Phone           string              `json:"phone"`
	Location        mcpProfileLocation  `json:"location"`
	Links           []mcpProfileLink    `json:"links"`
	SummaryVariants []mcpSummaryVariant `json:"summary_variants"`
	Custom          map[string]any      `json:"custom"`
	Version         int                 `json:"version"`
}

type mcpFullEntry struct {
	ID           string         `json:"id"`
	Data         map[string]any `json:"data"`
	DisplayStyle string         `json:"display_style"`
	IsFeatured   bool           `json:"is_featured"`
	SortOrder    int            `json:"sort_order"`
	Version      int            `json:"version"`
	UpdatedAt    string         `json:"updated_at"`
}

type mcpSummaryEntry struct {
	ID             string         `json:"id"`
	Data           map[string]any `json:"data"`
	DisplayStyle   string         `json:"display_style"`
	IsFeatured     bool           `json:"is_featured"`
	SortOrder      int            `json:"sort_order"`
	Version        int            `json:"version"`
	UpdatedAt      string         `json:"updated_at"`
	HighlightCount int            `json:"highlight_count"`
}

type mcpFullSection struct {
	ID        string           `json:"id"`
	Slug      string           `json:"slug"`
	Title     string           `json:"title"`
	EntryType domain.EntryType `json:"entry_type"`
	SortOrder int              `json:"sort_order"`
	IsHidden  bool             `json:"is_hidden"`
	IsCustom  bool             `json:"is_custom"`
	Version   int              `json:"version"`
	Entries   []mcpFullEntry   `json:"entries"`
}

type mcpSummarySection struct {
	ID        string            `json:"id"`
	Slug      string            `json:"slug"`
	Title     string            `json:"title"`
	EntryType domain.EntryType  `json:"entry_type"`
	SortOrder int               `json:"sort_order"`
	IsHidden  bool              `json:"is_hidden"`
	IsCustom  bool              `json:"is_custom"`
	Version   int               `json:"version"`
	Entries   []mcpSummaryEntry `json:"entries"`
}

type mcpFieldDef struct {
	Key        string           `json:"key"`
	Label      string           `json:"label"`
	Kind       domain.FieldKind `json:"kind"`
	Required   bool             `json:"required"`
	EnumValues []string         `json:"enum_values,omitempty"`
}

type mcpEntryTypeDef struct {
	EntryType domain.EntryType `json:"entry_type"`
	Fields    []mcpFieldDef    `json:"fields"`
}

type mcpProfileFullResponse struct {
	View             string            `json:"view"`
	Basics           mcpProfileBasics  `json:"basics"`
	Sections         []mcpFullSection  `json:"sections"`
	FieldDefinitions []mcpEntryTypeDef `json:"field_definitions"`
}

type mcpProfileSummaryResponse struct {
	View     string              `json:"view"`
	Basics   mcpProfileBasics    `json:"basics"`
	Sections []mcpSummarySection `json:"sections"`
}

func registerProfileTools(add func(*mcp.Tool, domain.TokenScope, mcp.ToolHandler), cfg Config) {
	tool := &mcp.Tool{
		Name:         "get_profile",
		Description:  "Read the authenticated member's Master Profile in full or compact summary layout.",
		InputSchema:  getProfileInputSchema,
		OutputSchema: getProfileOutputSchema,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint: true,
		},
	}

	add(tool, domain.ScopeRead, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth, ok := authTokenFromContext(ctx)
		if !ok {
			return toolError("forbidden", "This token does not have the required scope for this tool"), nil
		}

		view, includeHidden, inputErr := parseGetProfileArgs(req.Params.Arguments)
		if inputErr != nil {
			return inputErr, nil
		}

		profile, err := cfg.App.GetProfile(ctx, auth.User.ID)
		if err != nil {
			return mapToolError(ctx, cfg.Logger, requestIDFromContext(ctx), err), nil
		}

		basics := toMCPBasics(profile.Basics)
		if view == "summary" {
			sections := make([]mcpSummarySection, 0, len(profile.Sections))
			for _, sec := range profile.Sections {
				if sec.IsHidden && !includeHidden {
					continue
				}
				entries := make([]mcpSummaryEntry, 0, len(sec.Entries))
				for _, entry := range sec.Entries {
					entries = append(entries, toMCPSummaryEntry(entry))
				}
				sections = append(sections, mcpSummarySection{
					ID:        sec.ID,
					Slug:      sec.Slug,
					Title:     sec.Title,
					EntryType: sec.EntryType,
					SortOrder: sec.SortOrder,
					IsHidden:  sec.IsHidden,
					IsCustom:  sec.IsCustom,
					Version:   sec.Version,
					Entries:   entries,
				})
			}
			return toolSuccess(mcpProfileSummaryResponse{
				View:     "summary",
				Basics:   basics,
				Sections: sections,
			})
		}

		sections := make([]mcpFullSection, 0, len(profile.Sections))
		for _, sec := range profile.Sections {
			if sec.IsHidden && !includeHidden {
				continue
			}
			entries := make([]mcpFullEntry, 0, len(sec.Entries))
			for _, entry := range sec.Entries {
				data := entry.Data
				if data == nil {
					data = map[string]any{}
				}
				entries = append(entries, mcpFullEntry{
					ID:           entry.ID,
					Data:         data,
					DisplayStyle: entry.DisplayStyle,
					IsFeatured:   entry.IsFeatured,
					SortOrder:    entry.SortOrder,
					Version:      entry.Version,
					UpdatedAt:    entry.UpdatedAt.UTC().Format(time.RFC3339),
				})
			}
			sections = append(sections, mcpFullSection{
				ID:        sec.ID,
				Slug:      sec.Slug,
				Title:     sec.Title,
				EntryType: sec.EntryType,
				SortOrder: sec.SortOrder,
				IsHidden:  sec.IsHidden,
				IsCustom:  sec.IsCustom,
				Version:   sec.Version,
				Entries:   entries,
			})
		}
		return toolSuccess(mcpProfileFullResponse{
			View:             "full",
			Basics:           basics,
			Sections:         sections,
			FieldDefinitions: toMCPFieldDefinitions(domain.FieldDefinitions()),
		})
	})
}

func decodeStrictObjectArgs(raw json.RawMessage) (map[string]json.RawMessage, *mcp.CallToolResult) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]json.RawMessage{}, nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, toolError("invalid_input", "Arguments must be a JSON object")
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, toolError("invalid_input", "Arguments must be a JSON object")
	}

	fields := map[string]json.RawMessage{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, toolError("invalid_input", "Arguments must be a JSON object")
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, toolError("invalid_input", "Arguments must be a JSON object")
		}
		if _, dup := fields[key]; dup {
			return nil, toolError("invalid_input", "Some fields are not valid", domain.Detail{
				Field:   key,
				Message: "Duplicate field",
			})
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, toolError("invalid_input", "Arguments must be a JSON object")
		}
		fields[key] = val
	}
	if _, err := dec.Token(); err != nil {
		return nil, toolError("invalid_input", "Arguments must be a JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, toolError("invalid_input", "Arguments must be a JSON object")
	}
	return fields, nil
}

func parseGetProfileArgs(raw json.RawMessage) (string, bool, *mcp.CallToolResult) {
	fields, errRes := decodeStrictObjectArgs(raw)
	if errRes != nil {
		return "", false, errRes
	}

	view := "full"
	includeHidden := false
	for k, v := range fields {
		val := bytes.TrimSpace(v)
		switch k {
		case "view":
			if bytes.Equal(val, []byte("null")) {
				return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
					Field:   "view",
					Message: "Must be full or summary",
				})
			}
			var s string
			if err := json.Unmarshal(val, &s); err != nil {
				return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
					Field:   "view",
					Message: "Must be full or summary",
				})
			}
			if s != "full" && s != "summary" {
				return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
					Field:   "view",
					Message: "Must be full or summary",
				})
			}
			view = s
		case "include_hidden":
			if bytes.Equal(val, []byte("null")) {
				return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
					Field:   "include_hidden",
					Message: "Must be a boolean",
				})
			}
			var b bool
			if err := json.Unmarshal(val, &b); err != nil {
				return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
					Field:   "include_hidden",
					Message: "Must be a boolean",
				})
			}
			includeHidden = b
		default:
			return "", false, toolError("invalid_input", "Some fields are not valid", domain.Detail{
				Field:   k,
				Message: fmt.Sprintf("Unknown field %q", k),
			})
		}
	}
	return view, includeHidden, nil
}

func toMCPBasics(b domain.ProfileBasics) mcpProfileBasics {
	links := make([]mcpProfileLink, 0, len(b.Links))
	for _, l := range b.Links {
		links = append(links, mcpProfileLink{Label: l.Label, URL: l.URL})
	}
	variants := make([]mcpSummaryVariant, 0, len(b.SummaryVariants))
	for _, v := range b.SummaryVariants {
		variants = append(variants, mcpSummaryVariant{
			ID:       v.ID,
			Name:     v.Name,
			Headline: v.Headline,
			Summary:  v.Summary,
		})
	}
	custom := b.Custom
	if custom == nil {
		custom = map[string]any{}
	}
	return mcpProfileBasics{
		Name:  b.Name,
		Title: b.Title,
		Email: b.Email,
		Phone: b.Phone,
		Location: mcpProfileLocation{
			Address:     b.Location.Address,
			PostalCode:  b.Location.PostalCode,
			City:        b.Location.City,
			CountryCode: b.Location.CountryCode,
			Region:      b.Location.Region,
		},
		Links:           links,
		SummaryVariants: variants,
		Custom:          custom,
		Version:         b.Version,
	}
}

func toMCPSummaryEntry(e domain.ProfileEntry) mcpSummaryEntry {
	projected := map[string]any{}
	if def, ok := domain.FieldDefinitionFor(e.EntryType); ok && e.Data != nil {
		for _, field := range def.Fields {
			switch field.Kind {
			case domain.FieldKindText, domain.FieldKindDate, domain.FieldKindEnum:
				if val, exists := e.Data[field.Key]; exists {
					projected[field.Key] = val
				}
			}
		}
	}
	return mcpSummaryEntry{
		ID:             e.ID,
		Data:           projected,
		DisplayStyle:   e.DisplayStyle,
		IsFeatured:     e.IsFeatured,
		SortOrder:      e.SortOrder,
		Version:        e.Version,
		UpdatedAt:      e.UpdatedAt.UTC().Format(time.RFC3339),
		HighlightCount: countHighlights(e.Data),
	}
}

func countHighlights(data map[string]any) int {
	if data == nil {
		return 0
	}
	raw, ok := data["highlights"]
	if !ok || raw == nil {
		return 0
	}
	if list, ok := raw.([]any); ok {
		return len(list)
	}
	return 0
}

func toMCPFieldDefinitions(defs []domain.EntryTypeDef) []mcpEntryTypeDef {
	out := make([]mcpEntryTypeDef, 0, len(defs))
	for _, d := range defs {
		fields := make([]mcpFieldDef, 0, len(d.Fields))
		for _, f := range d.Fields {
			fields = append(fields, mcpFieldDef{
				Key:        f.Key,
				Label:      f.Label,
				Kind:       f.Kind,
				Required:   f.Required,
				EnumValues: f.EnumValues,
			})
		}
		out = append(out, mcpEntryTypeDef{
			EntryType: d.EntryType,
			Fields:    fields,
		})
	}
	return out
}
