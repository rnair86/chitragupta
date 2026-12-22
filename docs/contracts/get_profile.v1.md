# get_profile.v1

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §4 (user isolation), §6.1–6.4 (Master Profile, entry types, versions), §9.1–9.3 (MCP scopes and contract rules), `docs/contracts/mcp-tools.md` and `docs/contracts/rest-routes.md` §4.1. If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** MCP `tools/call` for `get_profile` from Phase 5 on.
* **Phase 9 change (pending approval):** each section object carries `version`.
* **Out of scope:** MCP transport and token management (CHIT-21, CHIT-22), profile writes (`profile-write.v1.md`) and search (`search_profile.v1`, Phase 14).

`get_profile` returns the authenticated member's Master Profile in either a full layout (complete entry data, stable highlight IDs and field definitions) or a compact summary layout (basics, sections and entry headers with IDs, dates, versions and highlight counts, without highlight text).

## 1. Tool identity and scope

| Property | Value |
| --- | --- |
| Tool name | `get_profile` |
| Required scope | `read` (also satisfied by `documents:write` and `profile:write`, which imply `read`) |
| Read-only | Yes (no database mutations; updates only `api_tokens.last_used_at` at the auth boundary when due) |
| Isolation | Returns only the authenticated token owner's live profile rows (`deleted_at IS NULL`) |

## 2. Input schema

All fields are optional; an omitted or empty object `{}` is valid. Unknown fields are rejected (`additionalProperties: false`).

```json
{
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
}
```

| Field | Type | Default | Rules |
| --- | --- | --- | --- |
| `view` | string | `"full"` | Must be `"full"` or `"summary"`. Any other value or type fails with `invalid_input` on `field: "view"`. |
| `include_hidden` | boolean | `false` | When `false`, live sections with `is_hidden: true` are omitted (design §6.1). Soft-deleted sections and entries (`deleted_at IS NOT NULL`) are never returned even when `true`. Wrong type fails with `invalid_input` on `field: "include_hidden"`. |

## 3. Response layouts

Both views return one JSON object as `structuredContent` and the same compact JSON string in `content[0].text` (`mcp-tools.md` section 5.1).

| Top-level key | `view: "full"` | `view: "summary"` | Meaning |
| --- | --- | --- | --- |
| `view` | `"full"` | `"summary"` | Resolved view name. Always present. |
| `basics` | Present | Present | Member's basics object with `version` (section 3.1). Always present. |
| `sections` | Present | Present | Ordered live sections, filtered by `include_hidden` (section 3.2). `[]` when none match. |
| `field_definitions` | Present | **Omitted** | All eleven entry type definitions in fixed order (section 3.5). Included in `full` so agents know valid keys; omitted in `summary` to keep summaries compact. |

### 3.1 `basics`

Identical in `full` and `summary`, and matching `GET /api/v1/profile` (`rest-routes.md` section 4.1):

| Key | Type | Notes |
| --- | --- | --- |
| `name` | string | `""` when unset. |
| `title` | string | Default headline; `""` when unset. |
| `email` | string | `""` when unset. |
| `phone` | string | `""` when unset. |
| `location` | object | `{}` when unset; optional string keys `address`, `postalCode`, `city`, `region`, `countryCode`. |
| `links` | array | `[{ "label", "url" }]` in stored order; `[]` when empty. |
| `summary_variants` | array | `[{ "id", "name", "headline"?, "summary" }]` in stored order; `[]` when empty. `id` is a stable UUIDv7. |
| `custom` | object | Free-form JSON map; `{}` when empty. |
| `version` | integer | `0` when the member has no saved `profile_basics` row yet; `>= 1` after the first save. |

### 3.2 Section object

Identical in `full` and `summary`, ordered by `sort_order` ascending then `id` ascending (byte order):

| Key | Type | Notes |
| --- | --- | --- |
| `id` | string (UUIDv7) | Stable section ID. |
| `slug` | string | Stable machine slug (e.g. `work`, `education`). |
| `title` | string | Display heading. |
| `entry_type` | string | One of the eleven entry types (section 3.5). |
| `sort_order` | integer | Section display order. |
| `is_hidden` | boolean | Always `false` unless `include_hidden: true` was passed. |
| `is_custom` | boolean | `false` for the ten standard sections; `true` for user-added `generic` sections. |
| `version` | integer | From Phase 9. Optimistic-concurrency version (`>= 1`); passed as `expected_version` to rename a section (`profile-write.v1.md` section 3.2) and by the browser section routes. Returned in both views and never part of snapshots. |
| `entries` | array | Live entries ordered by `sort_order` ascending then `id` ascending; `[]` when empty. Entry shape depends on `view` (sections 3.3 and 3.4). |

### 3.3 Entry object (`view: "full"`)

Matches `GET /api/v1/profile` (`rest-routes.md` section 4.1):

| Key | Type | Notes |
| --- | --- | --- |
| `id` | string (UUIDv7) | Stable entry ID. |
| `data` | object | Entry fields keyed by `field_definitions`, plus `custom` if set. `{}` when empty. Highlights appear as `highlights: [{ "id", "text" }]` in stored order with stable UUIDv7 IDs. |
| `display_style` | string | Entry default display style (e.g. `"full"`, `"compact"`). |
| `is_featured` | boolean | Entry default featured flag. |
| `sort_order` | integer | Entry order within its section. |
| `version` | integer | Optimistic-concurrency version (`>= 1`); passed as `expected_version` on updates. |
| `updated_at` | string | RFC 3339 UTC timestamp of last update. |

`highlight_count` is **omitted** in `view: "full"` because `data.highlights` is returned directly.

### 3.4 Entry object (`view: "summary"`)

In `view: "summary"`, each entry keeps the same identity, ordering and version envelope, adds `highlight_count`, and narrows `data` to header fields only:

| Key | Type | Notes |
| --- | --- | --- |
| `id` | string (UUIDv7) | Stable entry ID. |
| `data` | object | Header-only subset of stored entry fields (rule below). Never contains `highlights` (neither IDs nor text), `longtext` (`summary`, `description`), `list` (`courses`, `keywords`), `url` or `custom`. `{}` if no header fields are present. |
| `display_style` | string | Entry default display style. |
| `is_featured` | boolean | Entry default featured flag. |
| `sort_order` | integer | Entry order within its section. |
| `version` | integer | Optimistic-concurrency version (`>= 1`). |
| `updated_at` | string | RFC 3339 UTC timestamp of last update. |
| `highlight_count` | integer | Count of highlights on the entry (`0` when the entry has none or its type has no `highlights` field). Always present in `view: "summary"`. |

**Summary `data` projection rule:** driven directly from the entry type's field definition (design §6.2). Keep only stored keys whose field `kind` is `text`, `date` or `enum`; omit keys whose `kind` is `longtext`, `url`, `list` or `highlights`, and omit `custom`. For the eleven built-in entry types, the kept keys are:

| `entry_type` | Kept keys in summary `data` (when present) | Omitted from summary `data` |
| --- | --- | --- |
| `work` | `name`, `position`, `employment_type`, `location`, `startDate`, `endDate` | `url`, `summary`, `highlights`, `custom` |
| `education` | `institution`, `area`, `studyType`, `startDate`, `endDate`, `score` | `courses`, `highlights`, `custom` |
| `project` | `name`, `startDate`, `endDate`, `status`, `category` | `description`, `url`, `keywords`, `highlights`, `custom` |
| `skill` | `name`, `level` | `keywords`, `custom` |
| `certificate` | `name`, `issuer`, `date` | `url`, `custom` |
| `award` | `title`, `awarder`, `date` | `summary`, `custom` |
| `publication` | `name`, `publisher`, `releaseDate` | `url`, `summary`, `custom` |
| `volunteer` | `organization`, `position`, `startDate`, `endDate` | `url`, `summary`, `highlights`, `custom` |
| `language` | `language`, `fluency` | `custom` |
| `interest` | `name` | `keywords`, `custom` |
| `generic` | `title`, `subtitle`, `organization`, `startDate`, `endDate` | `url`, `summary`, `highlights`, `custom` |

This rule guarantees that highlight text is never returned in `view: "summary"`, while preserving identifying names, titles, dates and versions across all eleven entry types.

### 3.5 `field_definitions` (`view: "full"` only)

Lists all eleven entry types in fixed order: `work`, `education`, `project`, `skill`, `certificate`, `award`, `publication`, `volunteer`, `language`, `interest`, `generic`.

Each item is `{ "entry_type", "fields" }`, where each field is:

| Key | Type | Notes |
| --- | --- | --- |
| `key` | string | JSON key inside `entry.data`. |
| `label` | string | Human-readable label. |
| `kind` | string | One of `text`, `longtext`, `date`, `url`, `list`, `enum`, `highlights`. |
| `required` | boolean | Whether the field is required on save. |
| `enum_values` | array of strings | Present only when `kind == "enum"`; omitted otherwise. |

## 4. Output schema

Follows `mcp-tools.md` section 5.2 (`type: "object"` with a `oneOf` of the mutually exclusive `full` result, `summary` result and `errors.v1` error envelope). Each branch enforces its own required and forbidden fields: `full` requires `field_definitions` and forbids `highlight_count`; `summary` requires `highlight_count`, forbids `field_definitions`, and restricts `data` via `$defs.summary_entry_data` to the union of permitted string header keys from section 3.4 so highlight text and omitted fields cannot validate. The schema checks that common key set rather than repeating eleven per-type section branches; the implementation enforces each entry type's exact projection from section 3.4 using `domain.FieldDefinitionFor`. Shared subschemas live under `$defs`. If the Phase 5 compatibility probe requires the fallback in `mcp-tools.md` section 5.3, this section is updated and reapproved before adoption.

```json
{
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
}
```

## 5. Errors

* **HTTP before MCP:** missing/invalid/revoked/expired/disabled/admin Bearer token returns HTTP `401 unauthorized`; non-POST returns HTTP `405 method_not_allowed` with `Allow: POST`; disallowed `Origin` returns HTTP `403 forbidden` (`mcp-tools.md` section 2).
* **Tool-level `invalid_input`:** invalid `view`, non-boolean `include_hidden`, or unknown input key returns `isError: true` with `structuredContent.error.code == "invalid_input"` and `details` naming the field.
* **Tool-level `internal_error`:** unexpected storage failure returns `isError: true` with `code: "internal_error"` and a generic message (the cause is logged against `request_id`).

`get_profile` never returns `not_found` for an empty profile: a newly created member with no saved basics gets the zero-state `basics` (`version: 0`) and their default live sections with `entries: []`.

## 6. Examples

All data is fictional. IDs are UUIDv7-shaped placeholders matching `profile-snapshot.v1.md`. Suppose the member has:

* `basics` at `version: 3`
* visible `work` section (`…0101`) with one live entry (`…0201`, `version: 7`, two highlights and a `summary`) and one soft-deleted entry (`…0202`)
* hidden `education` section (`…0102`, `is_hidden: true`)

### 6.1 Authorized full request (`view: "full"` default)

Input:

```json
{}
```

MCP `CallToolResult` (`field_definitions` is shown with the `work` entry type for brevity; a live response includes all eleven entry types in the order of section 3.5):

```json
{
  "structuredContent": {
    "view": "full",
    "basics": {
      "name": "Jordan Example",
      "title": "Data Engineer",
      "email": "jordan@example.com",
      "phone": "",
      "location": {
        "city": "Springfield",
        "countryCode": "US"
      },
      "links": [
        { "label": "Portfolio", "url": "https://example.com/jordan" }
      ],
      "summary_variants": [
        {
          "id": "01960a3e-b000-7d00-8000-000000000401",
          "name": "Default",
          "summary": "Builds reliable data pipelines for small teams."
        }
      ],
      "custom": {},
      "version": 3
    },
    "sections": [
      {
        "id": "01960a3e-8000-7a00-8000-000000000101",
        "slug": "work",
        "title": "Work",
        "entry_type": "work",
        "sort_order": 0,
        "is_hidden": false,
        "is_custom": false,
        "version": 1,
        "entries": [
          {
            "id": "01960a3e-9000-7b00-8000-000000000201",
            "data": {
              "name": "Example Robotics",
              "position": "Data Engineer",
              "employment_type": "full_time",
              "startDate": "2022-03",
              "summary": "Led data platform reliability for telemetry pipelines.",
              "highlights": [
                {
                  "id": "01960a3e-a000-7c00-8000-000000000301",
                  "text": "Cut nightly batch time from 4 hours to 50 minutes."
                },
                {
                  "id": "01960a3e-a000-7c00-8000-000000000302",
                  "text": "Mentored two junior engineers."
                }
              ]
            },
            "display_style": "full",
            "is_featured": false,
            "sort_order": 0,
            "version": 7,
            "updated_at": "2026-12-10T22:00:00Z"
          }
        ]
      }
    ],
    "field_definitions": [
      {
        "entry_type": "work",
        "fields": [
          { "key": "name", "label": "Company", "kind": "text", "required": true },
          { "key": "position", "label": "Position", "kind": "text", "required": true },
          {
            "key": "employment_type",
            "label": "Employment Type",
            "kind": "enum",
            "required": false,
            "enum_values": ["full_time", "part_time", "contract", "internship", "freelance", "career_break", "other"]
          },
          { "key": "location", "label": "Location", "kind": "text", "required": false },
          { "key": "url", "label": "URL", "kind": "url", "required": false },
          { "key": "startDate", "label": "Start Date", "kind": "date", "required": true },
          { "key": "endDate", "label": "End Date", "kind": "date", "required": false },
          { "key": "summary", "label": "Summary", "kind": "longtext", "required": false },
          { "key": "highlights", "label": "Highlights", "kind": "highlights", "required": false }
        ]
      }
    ]
  },
  "content": [
    {
      "type": "text",
      "text": "{\"view\":\"full\",\"basics\":{\"name\":\"Jordan Example\",\"title\":\"Data Engineer\",\"email\":\"jordan@example.com\",\"phone\":\"\",\"location\":{\"city\":\"Springfield\",\"countryCode\":\"US\"},\"links\":[{\"label\":\"Portfolio\",\"url\":\"https://example.com/jordan\"}],\"summary_variants\":[{\"id\":\"01960a3e-b000-7d00-8000-000000000401\",\"name\":\"Default\",\"summary\":\"Builds reliable data pipelines for small teams.\"}],\"custom\":{},\"version\":3},\"sections\":[{\"id\":\"01960a3e-8000-7a00-8000-000000000101\",\"slug\":\"work\",\"title\":\"Work\",\"entry_type\":\"work\",\"sort_order\":0,\"is_hidden\":false,\"is_custom\":false,\"version\":1,\"entries\":[{\"id\":\"01960a3e-9000-7b00-8000-000000000201\",\"data\":{\"name\":\"Example Robotics\",\"position\":\"Data Engineer\",\"employment_type\":\"full_time\",\"startDate\":\"2022-03\",\"summary\":\"Led data platform reliability for telemetry pipelines.\",\"highlights\":[{\"id\":\"01960a3e-a000-7c00-8000-000000000301\",\"text\":\"Cut nightly batch time from 4 hours to 50 minutes.\"},{\"id\":\"01960a3e-a000-7c00-8000-000000000302\",\"text\":\"Mentored two junior engineers.\"}]},\"display_style\":\"full\",\"is_featured\":false,\"sort_order\":0,\"version\":7,\"updated_at\":\"2026-12-10T22:00:00Z\"}]}],\"field_definitions\":[{\"entry_type\":\"work\",\"fields\":[{\"key\":\"name\",\"label\":\"Company\",\"kind\":\"text\",\"required\":true},{\"key\":\"position\",\"label\":\"Position\",\"kind\":\"text\",\"required\":true},{\"key\":\"employment_type\",\"label\":\"Employment Type\",\"kind\":\"enum\",\"required\":false,\"enum_values\":[\"full_time\",\"part_time\",\"contract\",\"internship\",\"freelance\",\"career_break\",\"other\"]},{\"key\":\"location\",\"label\":\"Location\",\"kind\":\"text\",\"required\":false},{\"key\":\"url\",\"label\":\"URL\",\"kind\":\"url\",\"required\":false},{\"key\":\"startDate\",\"label\":\"Start Date\",\"kind\":\"date\",\"required\":true},{\"key\":\"endDate\",\"label\":\"End Date\",\"kind\":\"date\",\"required\":false},{\"key\":\"summary\",\"label\":\"Summary\",\"kind\":\"longtext\",\"required\":false},{\"key\":\"highlights\",\"label\":\"Highlights\",\"kind\":\"highlights\",\"required\":false}]}]}"
    }
  ]
}
```

What to check:

* Soft-deleted entry `…0202` is excluded.
* Hidden `education` section `…0102` is excluded because `include_hidden` defaulted to `false` (passing `{ "include_hidden": true }` includes it with `is_hidden: true`).
* Stable UUIDv7 IDs are present on the summary variant (`…0401`), section (`…0101`), entry (`…0201`) and each highlight (`…0301`, `…0302`).
* Versions are present on `basics` (`3`) and the entry (`7`).

### 6.2 Authorized summary request (`view: "summary"`)

Input:

```json
{ "view": "summary" }
```

MCP `CallToolResult`:

```json
{
  "structuredContent": {
    "view": "summary",
    "basics": {
      "name": "Jordan Example",
      "title": "Data Engineer",
      "email": "jordan@example.com",
      "phone": "",
      "location": {
        "city": "Springfield",
        "countryCode": "US"
      },
      "links": [
        { "label": "Portfolio", "url": "https://example.com/jordan" }
      ],
      "summary_variants": [
        {
          "id": "01960a3e-b000-7d00-8000-000000000401",
          "name": "Default",
          "summary": "Builds reliable data pipelines for small teams."
        }
      ],
      "custom": {},
      "version": 3
    },
    "sections": [
      {
        "id": "01960a3e-8000-7a00-8000-000000000101",
        "slug": "work",
        "title": "Work",
        "entry_type": "work",
        "sort_order": 0,
        "is_hidden": false,
        "is_custom": false,
        "version": 1,
        "entries": [
          {
            "id": "01960a3e-9000-7b00-8000-000000000201",
            "data": {
              "name": "Example Robotics",
              "position": "Data Engineer",
              "employment_type": "full_time",
              "startDate": "2022-03"
            },
            "display_style": "full",
            "is_featured": false,
            "sort_order": 0,
            "version": 7,
            "updated_at": "2026-12-10T22:00:00Z",
            "highlight_count": 2
          }
        ]
      }
    ]
  },
  "content": [
    {
      "type": "text",
      "text": "{\"view\":\"summary\",\"basics\":{\"name\":\"Jordan Example\",\"title\":\"Data Engineer\",\"email\":\"jordan@example.com\",\"phone\":\"\",\"location\":{\"city\":\"Springfield\",\"countryCode\":\"US\"},\"links\":[{\"label\":\"Portfolio\",\"url\":\"https://example.com/jordan\"}],\"summary_variants\":[{\"id\":\"01960a3e-b000-7d00-8000-000000000401\",\"name\":\"Default\",\"summary\":\"Builds reliable data pipelines for small teams.\"}],\"custom\":{},\"version\":3},\"sections\":[{\"id\":\"01960a3e-8000-7a00-8000-000000000101\",\"slug\":\"work\",\"title\":\"Work\",\"entry_type\":\"work\",\"sort_order\":0,\"is_hidden\":false,\"is_custom\":false,\"version\":1,\"entries\":[{\"id\":\"01960a3e-9000-7b00-8000-000000000201\",\"data\":{\"name\":\"Example Robotics\",\"position\":\"Data Engineer\",\"employment_type\":\"full_time\",\"startDate\":\"2022-03\"},\"display_style\":\"full\",\"is_featured\":false,\"sort_order\":0,\"version\":7,\"updated_at\":\"2026-12-10T22:00:00Z\",\"highlight_count\":2}]}]}"
    }
  ]
}
```

What to check:

* `data.highlights` and `data.summary` are absent; no highlight text appears anywhere in `structuredContent` or `content[0].text`.
* `highlight_count` reports `2`.
* `basics`, section metadata, entry `id`, header fields (`name`, `position`, `employment_type`, `startDate`), `version` (`7`) and `updated_at` are all present.
* `field_definitions` is omitted.

### 6.3 Invalid input

Input:

```json
{ "view": "compact" }
```

MCP `CallToolResult`:

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "invalid_input",
      "message": "Some fields are not valid",
      "details": [
        { "field": "view", "message": "Must be full or summary" }
      ]
    }
  },
  "content": [
    {
      "type": "text",
      "text": "{\"error\":{\"code\":\"invalid_input\",\"message\":\"Some fields are not valid\",\"details\":[{\"field\":\"view\",\"message\":\"Must be full or summary\"}]}}"
    }
  ]
}
```

## 7. Rules for implementers

* Call the existing owner-scoped `App.GetProfile` use case in `internal/app`; never query SQLite from `internal/transport/mcp`.
* Apply `include_hidden` filtering and the `view: "summary"` projection from `domain.FieldDefinitionFor` so no per-type field list is duplicated in transport code.
* Always include `content[0]` as the compact JSON text matching `structuredContent`.
* Never log the returned profile payload; log only `request_id`, `user_id`, `api_token_id`, method, tool name, outcome and duration (`mcp-tools.md` section 1).

## Approval

Approved together with `mcp-tools.md` and the Phase 5 update to `errors.v1.md`. Phase 5 implementation (CHIT-21 onward) may begin. Any later change to this file needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved, by merging https://github.com/rnair86/chitragupta/pull/45 | 2026-12-12 |
| rnair86 (maintainer) | pending (Phase 9 section `version`, together with `profile-write.v1.md`) | |
