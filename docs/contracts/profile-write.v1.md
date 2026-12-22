# profile-write.v1

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §4 (core rules), §6.1-6.4 (sections, entry types, revisions, versions), §9.1-9.3 (scopes and contract rules) and §11.5 (limits). Also `mcp-tools.md`, `errors.v1.md`, `rest-routes.md` and `profile-snapshot.v1.md`. If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** MCP `tools/call` for `add_or_update_profile_entry` and `batch_upsert_profile_entries` from Phase 9 on.
* **Browser writes:** section, reorder and entry-flag routes are in `rest-routes.md` section 9.
* **Out of scope:** deleting, hiding or reordering anything over MCP, moving an entry between sections, the `improve_profile` prompt (Phase 12) and profile history over MCP (never).

## 1. Tools

| Tool | Required scope | Does |
| --- | --- | --- |
| `add_or_update_profile_entry` | `profile:write` | Creates or updates one entry |
| `batch_upsert_profile_entries` | `profile:write` | Creates or updates basics, sections and entries, all or nothing, in at most one revision of its own |

Both follow `mcp-tools.md`: a token without `profile:write` does not see them in `tools/list`, and a direct call returns `forbidden` before anything else runs. They read and write only the token owner's rows.

Common rules:

* `schema_version` is required and must be `1`. A missing or non-integer value is `invalid_input`; any other integer is `unsupported_schema_version`, as in `save_resume.v1.md` section 2.5.
* A key this file does not define is `invalid_input` on that key, message "Unknown field". Keys inside `data` follow the entry type's field definition (section 3.3).
* IDs are hyphenated UUIDs, compared without regard to case. Results use lowercase.
* The whole request body is capped at 1 MB. A larger one is refused over HTTP with `413 invalid_input` before MCP runs (`mcp-tools.md` section 2).

## 2. `add_or_update_profile_entry`

| Field | Type | Create | Update |
| --- | --- | --- | --- |
| `schema_version` | integer | required | required |
| `idempotency_key` | string, 1 to 128 of `A-Z a-z 0-9 . _ : -` | optional | optional |
| `section_id` | UUID | required | not allowed |
| `entry_id` | UUID | not allowed | required |
| `expected_version` | integer >= 1 | not allowed | required |
| `data` | object | required | required |
| `remove_highlight_ids` | array of UUIDs, at most 100 | not allowed | optional |
| `display_style` | `"full"` or `"compact"` | optional (`work`, `volunteer`) | optional (`work`, `volunteer`) |
| `is_featured` | boolean | optional (`skill`) | optional (`skill`) |

A request with `entry_id` is an update; without it, a create. A field marked "not allowed" is `invalid_input` on that field.

## 3. `batch_upsert_profile_entries`

```text
{
  "schema_version": 1,
  "idempotency_key": "optional",
  "basics":   { section 3.1 },
  "sections": [ section 3.2 items ],
  "entries":  [ section 3.3 items ]
}
```

`basics`, `sections` and `entries` are each optional, but at least one must be present and non-empty, otherwise `invalid_input` on `entries` ("Send basics, sections or entries"). `sections` holds at most 50 items and `entries` at most 200.

### 3.1 `basics`

`basics` has the body of `PUT /profile/basics` (`rest-routes.md` section 4.2), with the same value rules. Every field is required, including `expected_version` (`0` when `get_profile` reported `version: 0`), so nothing is cleared by leaving it out. `links`, `location` and `custom` are replaced by what is sent.

`summary_variants` (Introductions) is the one exception, and is merged by ID:

* An item with an `id` updates that variant. The `id` must be one of the member's current variants; otherwise `not_found` on `basics.summary_variants[i].id`.
* An item without an `id` creates a variant.
* A current variant that is not listed is kept unchanged. MCP cannot delete a variant.
* **Order:** when the request lists every current variant, the stored order is the request order, new ones included where they sit. Otherwise current variants keep their positions and new ones are appended in request order.
* The merged list holds at most 20; more is `invalid_input` on `basics.summary_variants`.

### 3.2 `sections`

An item is one of:

| Kind | Fields (all required) | Effect |
| --- | --- | --- |
| Rename | `section_id`, `expected_version`, `title` | Sets the title of a live section, standard or custom |
| Create | `ref`, `title` | Creates a custom section |

* `ref` is a request-local name, 1 to 64 characters from `A-Z a-z 0-9 . _ : -`. It is not stored.
* `title` is a single line, trimmed, 1 to 200 characters. Two sections may have the same title.
* An item with both `section_id` and `ref`, or neither, is `invalid_input`.
* A rename changes only `title` and `version`. `slug`, `entry_type`, `is_custom`, `is_hidden` and `sort_order` never change over MCP.
* A created section has `entry_type: "generic"`, `is_custom: true`, `is_hidden: false`, `version: 1`, and a `sort_order` one above the highest live section, in request order.
* **Cap on creating:** a create is refused when it would take the member past 50 live sections (`invalid_input` on `sections.title`). The cap applies only to creating. Restore does not check it and can leave more than 50 (delete one of 50, create a replacement, restore to before the deletion: 51). Renames, reorders and other writes still work then.

**Slug.** The server derives it from the title: lowercase the ASCII letters, turn each run of characters outside `a-z0-9` into one `-`, trim `-` from both ends, cut to 50 characters and trim again; an empty result becomes `section`. If any of the member's sections, **live or deleted**, already has that slug, the server appends `-2`, `-3` and so on until it is unused. A used slug is never given out again, and the title is stored as sent.

### 3.3 `entries`

An item is one of:

| Kind | Required | Optional |
| --- | --- | --- |
| Create | `data`, and exactly one of `section_id` or `section_ref` | `display_style`, `is_featured` |
| Update | `entry_id`, `expected_version`, `data` | `remove_highlight_ids`, `display_style`, `is_featured` |

An item with `entry_id` is an update; without it, a create. A field the item's kind does not list (`section_id` on an update, `expected_version` on a create) is `invalid_input`.

`section_ref` must equal the `ref` of a create item in this request's `sections`. To address an existing section use `section_id`.

Several entries may name the same section: `section_id` and `section_ref` may repeat across `entries`, and a section renamed in `sections` may also be named by entries. This is valid:

```json
{
  "schema_version": 1,
  "sections": [{ "ref": "talks", "title": "Conference Talks" }],
  "entries": [
    { "section_ref": "talks", "data": { "title": "Pipelines on a Budget" } },
    { "section_ref": "talks", "data": { "title": "Testing Data Loads" } },
    { "section_id": "01960a3e-8000-7a00-8000-000000000105", "data": { "name": "Go" } },
    { "section_id": "01960a3e-8000-7a00-8000-000000000105", "data": { "name": "SQL" } }
  ]
}
```

**Entry data.** `data` follows `rest-routes.md` section 4.3 (keys, kinds, limits, empty values), with one difference for highlights (section 3.4).

* On update, `data` replaces the stored data: an optional field that is omitted or empty is **cleared**, `custom` included. A required field must be sent every time.
* `display_style` is accepted only on `work` and `volunteer` entries, and `is_featured` only on `skill` entries. On any other type, any value is `invalid_input` ("is not allowed for this entry type").
* Omitted `display_style` and `is_featured` keep the stored value on update, and are `"full"` and `false` on create.
* A new entry takes its section's `entry_type`, `version: 1`, and a `sort_order` one above the highest live entry in that section (`0` for the first), in request order. An update never changes `sort_order` or the section.

### 3.4 Highlights on update

This applies to both tools. It deliberately differs from the browser `PUT`, which replaces the list.

* A stored highlight is deleted only when `remove_highlight_ids` names it. Omitting `data.highlights`, sending `[]`, or leaving an item out keeps what is stored.
* An item with an `id` updates the text of that highlight. An item without an `id` adds a highlight.
* **Order:** when `data.highlights` lists every highlight that survives the removal, the stored order is the request order, new ones included where they sit. Otherwise surviving highlights keep their relative order and new ones are appended in request order. A partial list therefore never reorders.
* `remove_highlight_ids` and each highlight `id` must be current highlights of this entry (`not_found` otherwise). An ID in both, or twice in either, is `invalid_input`.
* The merged list holds at most 100; more is `invalid_input` on `data.highlights`.

Example: stored `[A, B, C]`.

| Request | Result |
| --- | --- |
| `highlights: [{B, "new text"}]` | `[A, B', C]` |
| `highlights: [{B}, {new D}]` | `[A, B, C, D]` |
| `highlights: [{C}, {A}, {B}]` | `[C, A, B]` |
| `highlights: [{C}, {new D}, {A}]`, `remove_highlight_ids: [B]` | `[C, D, A]` |
| `remove_highlight_ids: [B]` | `[A, C]` |

On a create, `data.highlights` items must not carry an `id` (`invalid_input`), and the order is the request order.

## 4. Order of work

### 4.1 Check order

The first failing step decides the response. Nothing is written unless every step passes.

| Step | What | Failure | Reported |
| --- | --- | --- | --- |
| 1 | Scope interception (MCP transport) | `forbidden` | one |
| 2 | `WRITE_RATE` for the member (replays count) | `rate_limited` with `[{ "retry_after_s": N }]` | one |
| 3 | **Shape:** `schema_version`, unknown keys, JSON types, required and not-allowed fields, list caps, and the values that need no stored data (basics fields, section titles, `ref` and key patterns) | `invalid_input`, `unsupported_schema_version` | first |
| 4 | **Duplicates**, each checked on its own: `sections[].ref`, `sections[].section_id`, `entries[].entry_id` or `basics.summary_variants[].id` twice; a repeated or overlapping highlight ID inside one entry. Also a `section_ref` that no create item declares. `entries[].section_id` and `section_ref` may repeat | `invalid_input` | first |
| 5 | Inside the write transaction: **the token is checked again** (not revoked, not expired, owner enabled, still holds `profile:write`) | `forbidden` | one |
| 6 | **Idempotency replay** | the stored result, or `idempotency_key_reused` | one |
| 7 | **ID resolution:** variant, section, entry and highlight IDs are live rows of this member | `not_found` | **all** bad IDs |
| 8 | **Versions:** `basics`, then `sections`, then `entries` | `conflict` | **all** stale items |
| 9 | **Entry data:** field definitions, type-specific flags, new highlights with an `id`, merged list caps, the section creation cap | `invalid_input` or `unsupported_field` | first |

Step 7 runs in the order: variant IDs, section items, then entry items (`entry_id` or `section_id`, `remove_highlight_ids`, highlight IDs). The highlights of an unresolved entry are not resolved. Deleted rows, unknown IDs and another member's IDs are reported identically.

`add_or_update_profile_entry` follows the same table.

### 4.2 Apply order and transaction

After step 9, the same transaction applies basics, then sections in request order, then entries in request order, then appends the revision. Any failure rolls back everything, including new sections and the idempotency record.

* A row is written, and its `version` rises by 1, only if a stored value changes. Otherwise it is reported `unchanged`.
* **One revision.** The call appends at most one revision of its own (`created_by: "agent"`, the token's `api_token_id`, empty `change_summary`), and none when the snapshot's `content_hash` equals the latest. As for every profile write, a member with no revisions also gets "Starting profile" first (design §6.3).
* **Undo.** Restoring the revision before the call (Phase 8, browser) reverts entry, title and basics changes and soft-deletes entries the call added. It does **not** remove a section the call created: restore hides newer sections rather than deleting them. After restoring an import, each imported custom section is still live, hidden and empty. `get_profile` leaves it out unless `include_hidden` is set, it keeps its slug (a repeat import gets `-2`), and it counts toward the live sections. The member can delete it (`rest-routes.md` section 9.3).

### 4.3 Idempotency

As `save_resume.v1.md` section 2.6, with the tool's own name in the request hash: a key belongs to one API token and lasts `IDEMPOTENCY_TTL`; the hash is SHA-256 over the tool name, a line feed and the RFC 8785 form of the input without `idempotency_key`, taken from the values as sent; only a successful call stores a record; the record holds the result bytes, which contain IDs and versions and no profile text. A replay writes nothing and returns those bytes even if the profile has since changed. The same key with another payload, or with the other tool, is `idempotency_key_reused`.

### 4.4 Rate limit

Both tools and `save_resume` draw from one `WRITE_RATE` allowance per member (default 60 per minute). A batch counts as one call. Browser saves do not count.

## 5. Results

`structuredContent`, with its compact JSON in `content[0].text` (`mcp-tools.md` section 5.1). No profile text is returned.

| Key | Tool | Type | Content |
| --- | --- | --- | --- |
| `revision` | both | object or `null` | `{ "id", "version" }` of the revision this call appended; `null` when it appended none |
| `entry` | single | object | An entry result |
| `basics` | batch | object, present only when sent | `{ "outcome", "version", "summary_variant_ids" }`, IDs in stored order |
| `sections` | batch | array, `[]` when none were sent | `{ "index", "ref"?, "section_id", "slug", "version", "outcome" }`, in request order. `ref` is present on a create |
| `entries` | batch | array, `[]` when none were sent | `{ "index" }` plus an entry result, in request order |

An **entry result** is `{ "entry_id", "section_id", "version", "outcome", "highlight_ids" }`, with `highlight_ids` in stored order (`[]` when there are none). `outcome` is `created`, `updated` or `unchanged`; for `basics`, `created` means the first saved row.

A caller maps each `ref` to `sections[].section_id` and each new entry to the `entry_id` at its `index`.

**New highlight and variant IDs.** New items are always stored in the order they were sent, under both ordering rules (sections 3.1 and 3.4). So take the IDs in `highlight_ids` or `summary_variant_ids` that the entry or basics did not have before the call, in the listed order: the first belongs to the first item sent without an `id`, and so on. The earlier IDs are those `get_profile` (`view: "full"`) reported at the `expected_version` sent; on a create there are none. An omitted item that was kept is among the earlier IDs, so it is not mistaken for a new one.

## 6. Errors

The body is `errors.v1.md`. `details` items name the input:

* **Batch:** `index` is the zero-based position in `sections` or `entries`, and `field` starts with the list name: `entries.data.startDate`, `sections.expected_version`. A position nested inside that item is bracketed: `entries.data.highlights[1].text`. `basics` is a single object, so it has no `index`: `basics.links[1].url`, `basics.expected_version`.
* **Single tool:** no `index`; `field` is the path with brackets: `data.highlights[1].text`.

| Code | When | `message` in `details` |
| --- | --- | --- |
| `forbidden` | Missing scope, or a token revoked or expired between authentication and the write | none |
| `not_found` | Step 7 | `<id> not found` |
| `conflict` | A stale `expected_version` | `basics changed since you loaded them`, `section changed since you loaded it`, `entry changed since you loaded it` |
| `invalid_input`, `unsupported_field`, `unsupported_schema_version` | Steps 3, 4 and 9 | what is wrong |
| `idempotency_key_reused`, `rate_limited` | Steps 6 and 2 | per `errors.v1.md` |

After `conflict` or `not_found`, read `get_profile` again and resend with a **new** or no idempotency key if the payload changed.

## 7. Schemas

Self-contained in `tools/list`, registered with `Server.AddTool` so the handler applies the rules in the order of section 4.1 (`save_resume.v1.md` section 2.8). Rules a schema cannot express stay in sections 2 to 4.

### 7.1 Input schemas

`batch_upsert_profile_entries`:

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["schema_version"],
  "properties": {
    "schema_version": { "type": "integer", "const": 1 },
    "idempotency_key": { "type": "string", "pattern": "^[A-Za-z0-9._:-]{1,128}$" },
    "basics": {
      "type": "object",
      "additionalProperties": false,
      "required": ["expected_version", "name", "title", "email", "phone", "location", "links", "summary_variants", "custom"],
      "properties": {
        "expected_version": { "type": "integer", "minimum": 0 },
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
          "maxItems": 20,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["label", "url"],
            "properties": { "label": { "type": "string" }, "url": { "type": "string" } }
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
              "id": { "$ref": "#/$defs/uuid" },
              "name": { "type": "string" },
              "headline": { "type": "string" },
              "summary": { "type": "string" }
            }
          }
        },
        "custom": { "type": "object" }
      }
    },
    "sections": {
      "type": "array",
      "maxItems": 50,
      "items": {
        "oneOf": [
          {
            "type": "object",
            "additionalProperties": false,
            "required": ["section_id", "expected_version", "title"],
            "properties": {
              "section_id": { "$ref": "#/$defs/uuid" },
              "expected_version": { "type": "integer", "minimum": 1 },
              "title": { "type": "string" }
            }
          },
          {
            "type": "object",
            "additionalProperties": false,
            "required": ["ref", "title"],
            "properties": {
              "ref": { "type": "string", "pattern": "^[A-Za-z0-9._:-]{1,64}$" },
              "title": { "type": "string" }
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
          "entry_id": { "$ref": "#/$defs/uuid" },
          "expected_version": { "type": "integer", "minimum": 1 },
          "section_id": { "$ref": "#/$defs/uuid" },
          "section_ref": { "type": "string", "pattern": "^[A-Za-z0-9._:-]{1,64}$" },
          "data": { "type": "object" },
          "remove_highlight_ids": { "type": "array", "maxItems": 100, "items": { "$ref": "#/$defs/uuid" } },
          "display_style": { "type": "string", "enum": ["full", "compact"] },
          "is_featured": { "type": "boolean" }
        }
      }
    }
  },
  "$defs": {
    "uuid": { "type": "string", "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$" }
  }
}
```

`add_or_update_profile_entry` has `additionalProperties: false`, `required: ["schema_version", "data"]`, and the properties of one `entries` item (without `section_ref`) plus `schema_version` and `idempotency_key`.

### 7.2 Output schemas

Root `type: object` with a `oneOf` of the result and the error envelope of `mcp-tools.md` section 5.2. Every result object sets `additionalProperties: false` and requires every key in section 5, except `basics` (only when sent) and `ref` (only on a create). `revision` is `anyOf` the object and `null`.

## 8. Examples

All data is fictional. IDs are placeholders.

### 8.1 One call creates a custom section and its entry

`batch_upsert_profile_entries`:

```json
{
  "schema_version": 1,
  "idempotency_key": "import-2026-12-22-01",
  "sections": [{ "ref": "talks", "title": "Conference Talks" }],
  "entries": [
    {
      "section_ref": "talks",
      "data": {
        "title": "Pipelines on a Budget",
        "organization": "Example Data Meetup",
        "startDate": "2024-05",
        "highlights": [{ "text": "Presented to 80 engineers." }]
      }
    }
  ]
}
```

`structuredContent`:

```json
{
  "revision": { "id": "01960a3e-c000-7e00-8000-000000000513", "version": 13 },
  "sections": [
    {
      "index": 0,
      "ref": "talks",
      "section_id": "01960a3e-8000-7a00-8000-000000000111",
      "slug": "conference-talks",
      "version": 1,
      "outcome": "created"
    }
  ],
  "entries": [
    {
      "index": 0,
      "entry_id": "01960a3e-9000-7b00-8000-000000000211",
      "section_id": "01960a3e-8000-7a00-8000-000000000111",
      "version": 1,
      "outcome": "created",
      "highlight_ids": ["01960a3e-a000-7c00-8000-000000000311"]
    }
  ]
}
```

Repeating the call with the same key returns these exact bytes and writes nothing. If the member had earlier deleted a section with slug `conference-talks`, the new slug would be `conference-talks-2` with the same title.

### 8.2 One bad item rejects the batch

The request has a new section, a valid entry at index 0 and, at index 1, a `generic` entry whose `startDate` is `"May 2024"`:

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "invalid_input",
      "message": "Some fields are not valid",
      "details": [
        { "index": 1, "field": "entries.data.startDate", "message": "must be a date written YYYY, YYYY-MM or YYYY-MM-DD" }
      ]
    }
  }
}
```

Nothing is written: no section, no entry at index 0, no revision, no idempotency record. `get_profile` returns what it returned before, and the same key can be reused after fixing the item.

Unresolved IDs are listed together:

```json
{
  "code": "not_found",
  "message": "Some IDs were not found",
  "details": [
    { "index": 0, "field": "entries.entry_id", "message": "01960a3e-9000-7b00-8000-000000000999 not found" },
    { "index": 2, "field": "entries.section_id", "message": "01960a3e-8000-7a00-8000-000000000999 not found" }
  ]
}
```

(`content` is omitted from this and later examples; it is always the compact JSON of `structuredContent`.)

### 8.3 Token without `profile:write`

A Tailoring token calls `batch_upsert_profile_entries`:

```json
{
  "isError": true,
  "structuredContent": {
    "error": { "code": "forbidden", "message": "This token does not have the required scope for this tool" }
  }
}
```

### 8.4 Stale section version on rename

The request is `{ "schema_version": 1, "sections": [{ "section_id": "01960a3e-8000-7a00-8000-000000000101", "expected_version": 1, "title": "Experience" }] }`, but the section is at version 2:

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "conflict",
      "message": "Your profile changed since you loaded it",
      "details": [{ "index": 0, "field": "sections.expected_version", "message": "section changed since you loaded it" }]
    }
  }
}
```

The stale reorder case is browser-only: `rest-routes.md` section 9.5.

### 8.5 Single update that keeps highlights

`add_or_update_profile_entry` on an entry with highlights `…0301` and `…0302`:

```json
{
  "schema_version": 1,
  "entry_id": "01960a3e-9000-7b00-8000-000000000201",
  "expected_version": 7,
  "data": {
    "name": "Example Robotics",
    "position": "Senior Data Engineer",
    "startDate": "2022-03",
    "highlights": [{ "text": "Introduced schema checks on every load." }]
  }
}
```

```json
{
  "revision": { "id": "01960a3e-c000-7e00-8000-000000000514", "version": 14 },
  "entry": {
    "entry_id": "01960a3e-9000-7b00-8000-000000000201",
    "section_id": "01960a3e-8000-7a00-8000-000000000101",
    "version": 8,
    "outcome": "updated",
    "highlight_ids": [
      "01960a3e-a000-7c00-8000-000000000301",
      "01960a3e-a000-7c00-8000-000000000302",
      "01960a3e-a000-7c00-8000-000000000312"
    ]
  }
}
```

Both old highlights survive. `employment_type` and `summary`, which the request omitted, are cleared.

## 9. Rules for implementers

* One use case in `internal/app` serves both tools; `internal/transport/mcp` passes the raw arguments and encodes the answer.
* Check the token inside the transaction, as `save_resume` does (`verifyWriter`), and record `created_by: "agent"` and `api_token_id` on the revision. `appendRevisionIfChanged` currently records every write as `user` with no token.
* Reuse `domain.ValidateEntryData` for values; the highlight merge is new, because it treats an omitted item as kept.
* Never log titles, data or highlight text.

## Approval

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved, including the choices this contract made beyond CHIT-69 | 2026-12-22 |
