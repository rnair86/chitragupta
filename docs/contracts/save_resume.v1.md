# save_resume.v1

* **Status:** Phase 10 additions approved; the Phase 6 baseline approval is still pending (see Approval).
* **Binding source:** `docs/system_design.md` §5.3 (document tables), §6.4 (versions), §7.1 (documents and saving), §7.2 (templates), §9.1 to §9.3 (scopes, contract rules, contract files) and §11.5 (limits). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** MCP `tools/call` for `save_resume`, `list_documents` and `get_document`, and the Phase 6 REST routes `GET /api/v1/documents` and `GET /api/v1/documents/{document_id}` (`rest-routes.md` section 6), from Phase 6 on.
* **Related contracts:** `resume-content.v1.md` (what a revision freezes), `template-data.v1.md` (what a template reads), `mcp-tools.md` (transport, scopes, envelopes), `errors.v1.md` (error body).
* **Machine-readable parts:** `schemas/save_resume.v1.input.schema.json` (input shape) and `schemas/save_resume.v1.outputs.schema.json` (result shapes). The fixtures under `fixtures/` are the worked examples of this contract and must stay valid against these schemas.
* **Out of scope:** storage and handlers (CHIT-25, CHIT-26), the built-in template (CHIT-24), rendering (`render_document.v1`, Phase 7), browser save routes and local drafts (`rest-routes.md` section 10, Phase 10), theme controls (Phase 11) and cover letters (`save_cover_letter.v1`, Phase 12).

`save_resume` stores a tailored resume as a new revision. The agent sends **references** (section, entry, highlight and summary-variant IDs from `get_profile`); the server resolves them against the member's live Master Profile and **freezes** the resolved text into the revision, so later profile edits never change a saved resume (design §7.1).

## 1. Tools and scopes

| Tool | Required scope | Writes | Rate limit | Idempotent |
| --- | --- | --- | --- | --- |
| `save_resume` | `documents:write` | One document revision, the document head, one idempotency record | `WRITE_RATE` per user (default 60 per minute) | Yes, with `idempotency_key` |
| `list_documents` | `read` | Nothing | None | Read-only |
| `get_document` | `read` | Nothing | None | Read-only |

* A `read` token does not see `save_resume` in `tools/list`, and calling it returns `forbidden` before the handler runs (`mcp-tools.md` section 3).
* Every tool reads and writes only the token owner's rows. Unknown IDs and another member's IDs give the same `not_found` (`mcp-tools.md` section 4, rule 1).
* Agent writes record `created_by: "agent"` and the token's `api_token_id` on the revision.

## 2. `save_resume` input

`schemas/save_resume.v1.input.schema.json` fixes the shape. This section adds the rules a schema cannot express.

### 2.1 Top-level fields

| Field | Type | Phase | Rules |
| --- | --- | --- | --- |
| `schema_version` | integer, required | 6 | The input version. See section 2.5. |
| `idempotency_key` | string, optional | 6 | 1 to 128 characters from `A-Z a-z 0-9 . _ : -`. See section 2.6. |
| `document_id` | UUID, optional | 6 | Append to this document (section 2.2). |
| `expected_version` | integer >= 1 | 6 | Required with `document_id`; not allowed without it. |
| `base_document_id` | UUID, optional | 6 | Create a new document from this one (section 2.2). |
| `title` | string | 6 | Single line, trimmed, 1 to 200 characters. Required on create and copy. On append, omitted keeps the current title. |
| `company` | string, optional | 6 | Single line, trimmed, at most 200 characters. |
| `role` | string, optional | 6 | Single line, trimmed, at most 200 characters. |
| `jd_text` | string, optional | 6 | The job description. CRLF becomes LF and outer whitespace is trimmed; at most 65,536 bytes of UTF-8 (design §11.5). Untrusted text: never logged, never rendered as HTML, never passed to a template. |
| `content` | object, required | 6 | The resume selection (section 2.3). The whole selection is sent on every save; there is no partial update. |
| `theme_overrides` | object, optional | 11 | Partial theme (`template-data.v1.md` section 3.3, `$defs.partial_theme`). Whole-object semantics: on create, omitted or `{}` stores `{}`; on copy, omitted copies the base document's `theme_overrides`, `{}` clears to `{}`, and a non-empty object replaces it; on append, omitted keeps the document's current `theme_overrides`, `{}` clears all overrides back to template defaults, and a non-empty object replaces the entire `theme_overrides` object. Font families must exist in the server's discovered font list (`BUNDLED_FONTS_DIR` + `CUSTOM_FONTS_DIR`); an unavailable font fails with `invalid_input` on `theme_overrides.fonts.body` or `theme_overrides.fonts.heading` naming the missing font. |

**Metadata on each target.** On create and copy, an omitted `company`, `role` or `jd_text` is stored as `""`; nothing is copied from the base document. On append, an omitted field keeps its current value and a supplied field replaces it: `""` clears `company`, `role` or `jd_text`, while a supplied `title` must still have 1 to 200 characters. The document head's metadata changes only in the transaction that appends a revision (design §7.1), and each revision freezes its own `title`, `company` and `role` (`resume-content.v1.md` section 1), so an append never changes what an earlier revision prints.

### 2.2 Targeting

Exactly one of three targets applies. The table is the whole rule; any other combination is `invalid_input`.

| `document_id` | `expected_version` | `base_document_id` | Target | Result |
| --- | --- | --- | --- | --- |
| absent | absent | absent | **Create** | A new resume document on the built-in resume template's latest version (`builtin_key: "resume-classic"`), version 1. `theme_overrides` defaults to `{}` when omitted (from Phase 11, a supplied object sets overrides). `outcome: "created"`. |
| present | present | absent | **Append** | A new revision on that document, version `expected_version + 1`. Its template version does not change; from Phase 11, `theme_overrides` is kept when omitted, cleared to `{}` when `{}`, or replaced when non-empty. `outcome: "appended"`. |
| absent | absent | present | **Copy** | A new document with the base document's `template_id` and `template_version`, version 1. From Phase 11, `theme_overrides` copies the base's overrides when omitted, clears to `{}` when `{}`, or replaces when non-empty. The base document is not changed and its revisions are not copied. `outcome: "copied"`. |
| present | any | present | none | `invalid_input` on `base_document_id`: "Use document_id or base_document_id, not both". |
| present | absent | absent | none | `invalid_input` on `expected_version`: "is required with document_id". |
| absent | present | any | none | `invalid_input` on `expected_version`: "is only allowed with document_id". |

* `document_id` and `base_document_id` must name one of the member's documents of kind `resume`. An unknown or foreign ID is `not_found`. A document of another kind (a cover letter, from Phase 12) is `invalid_input`: "is not a resume".
* On append, a stale `expected_version` is `conflict` with `details: [{ "field": "expected_version", "message": "document changed since you loaded it" }]`. The agent recovers by reading `get_document` again.
* A new resume always uses the built-in template in 1.0 (design §7.1). Per-user default templates arrive in Phase 18.

### 2.3 `content`: what to put on the resume

| Field | Type | Phase | Rules |
| --- | --- | --- | --- |
| `summary_variant_id` | UUID, optional | 6 | One of `basics.summary_variants[].id`. It sets the summary, and the headline when the variant has one (`resume-content.v1.md` section 2.1). Omitted: the resume has no summary and the headline is `basics.title`. |
| `headline_override` | string, optional | 10 | Single line, trimmed, at most 200 characters. Replaces the resolved headline; `""` leaves the resume without a headline. |
| `summary_override` | string, optional | 10 | `longtext` rule: CRLF becomes LF, outer whitespace trimmed, at most 10,000 characters. Replaces the resolved summary; `""` leaves the resume without a summary. |
| `sections` | array, required, at most 50 | 6 | The sections to print, **in print order**. `[]` is allowed and gives a resume with basics only. |

Each `sections` item:

| Field | Type | Phase | Rules |
| --- | --- | --- | --- |
| `section_id` | UUID, required | 6 | One of the member's live sections. A hidden section may be selected. A section may appear only once. |
| `title_override` | string, optional | 10 | Single line, trimmed, 1 to 200 characters. Replaces the section title on this resume; `""` is `invalid_input`. |
| `entries` | array, required, at most 200 | 6 | The entries to print, **in print order**. Each must be a live entry of this section. An entry may appear only once in the whole input. `[]` is allowed: the template prints the section heading with no entries (`template-data.v1.md` section 4, rule 3). |

Each `entries` item:

| Field | Type | Phase | Rules |
| --- | --- | --- | --- |
| `entry_id` | UUID, required | 6 | A live entry of the enclosing section. |
| `highlight_ids` | array of UUIDs, optional, at most 100 | 6 | The highlights to print, **in print order**. Each must be a current highlight of this entry, at most once. **Omitted:** every highlight, in profile order. **`[]`:** no highlights. Not allowed, even as `[]`, on an entry type without a `highlights` field (`skill`, `certificate`, `award`, `publication`, `language`, `interest`): `invalid_input`. The request does not carry the entry type, so this is checked during reference resolution (section 2.7, step 8). |
| `display_style` | `"full"` or `"compact"`, optional | 10 | Overrides the entry's profile default for this resume. Allowed only on `work` and `volunteer` entries (matching Phase 9 profile rules); on any other entry type it is `invalid_input` ("is not allowed for this entry type"), checked in step 8. |
| `is_featured` | boolean, optional | 10 | Overrides the entry's profile default for this resume. Allowed only on `skill` entries (matching Phase 9 profile rules); on any other entry type it is `invalid_input` ("is not allowed for this entry type"), checked in step 8. |
| `field_overrides` | object, optional | 10 | Keys are the entry type's `text`, `longtext`, `date`, `url` and `enum` fields (`list`, `highlights` and `custom` are not overridable; unknown or non-overridable keys are `invalid_input` on `...field_overrides.<key>`, checked in step 8). A non-empty value (after trimming) follows that field's kind rule (`rest-routes.md` section 4.3). An empty value removes an optional field from this resume and skips the kind rule; on a required field it is `invalid_input`: "is required". An empty `{}` object is accepted as no field overrides. |
| `highlight_overrides` | array, optional, at most 100 | 10 | `[{ "id", "text" }]`, no duplicate `id`. Not allowed (even as `[]`) on an entry type without a `highlights` field (`invalid_input`, step 8). Each `id` must be in this entry's `highlight_ids` (or, when `highlight_ids` is omitted, be a current highlight of the entry); otherwise `invalid_input` on `...highlight_overrides[k].id` ("must be a selected highlight of this entry", step 8). `text` follows the `highlights` kind rule: a trimmed single line of 1 to 2,000 characters. |

### 2.4 Fields for later phases

Every field marked Phase 10 or 11 above has a fixed shape now, so agents and the schema do not change when those phases land (design §9.2 rule 5).

* Until its phase ships, a later-phase field that is **present** (any value, including `null`) is rejected with `unsupported_field`, `field` set to its path, message "This field is not supported yet".
* A key that this contract does not define at all is `invalid_input` with `field` set to its path, message "Unknown field" (`rest-routes.md` section 2).
* **One failure is reported.** Keys are checked in a fixed order: the top-level keys in the order of section 2.1, then `content`'s keys in the order of section 2.3, then each section and entry in array order, each in the order of its table. The first unknown key wins; if there is none, the first later-phase key. Unknown keys appear in no table, so within one object they are taken in UTF-8 byte order of their names (of `"zeta"` and `"alpha"`, `alpha` is reported). The check does not look inside the value of a later-phase key, so `"theme_overrides": { "bogus": 1 }` is `unsupported_field` on `theme_overrides`. The fixed order means the result never depends on how a decoder orders object keys.
* When a phase ships, its fields start being accepted with no `schema_version` change, and this file's phase column is the record of when. From Phase 10, `headline_override`, `summary_override`, `title_override`, `display_style`, `is_featured`, `field_overrides` and `highlight_overrides` are accepted. From Phase 11, `theme_overrides` is accepted as well, activating every field in this contract.

### 2.5 `schema_version`

* The current input version is **N = 1**. The server accepts N and N-1 (design §9.2 rule 5); with N = 1 that is only `1`, because no version 0 was ever published.
* A missing `schema_version` is `invalid_input`. Any other integer is `unsupported_schema_version` with `details: [{ "field": "schema_version", "message": "Supported versions: 1" }]`. A non-integer is `invalid_input`.
* A future `schema_version: 2` will be listed here with its N-1 upgrade rule (a pure function that rewrites a version 1 input into version 2 before validation).

### 2.6 Idempotency

Design §9.2 rule 3 and `mcp-tools.md` section 4, rule 3, applied to `save_resume`:

* **Scope and lifetime.** A key belongs to one API token: the record is keyed by (`api_token_id`, `idempotency_key`) and kept for `IDEMPOTENCY_TTL` (default 24 hours) from the original save. An expired record counts as absent. The hourly maintenance tick deletes expired records.
* **Request hash.** Lowercase hex SHA-256 of the UTF-8 bytes `save_resume`, a line feed (`\n`), then the RFC 8785 canonical JSON of the decoded input object with `idempotency_key` removed. The hash is taken from the values as sent, before trimming or line-ending normalization. Reordered keys hash the same; any changed value, including whitespace inside a string, hashes differently.
* **Replay.** A call whose key and hash match a live record returns the stored result unchanged: the same `structuredContent` and text block as the original call, even if the document has changed since. Nothing is written. The record stores the compact JSON bytes of `save_resume_result` (section 4); the MCP transport sends those bytes as `content[0].text` and their decoded object as `structuredContent`, so `internal/app` never stores an MCP envelope.
* **Reuse.** A call whose key matches a live record with a different hash is `idempotency_key_reused` (REST 409) and writes nothing.
* **What is recorded.** Only a successful save stores a record, in the same transaction as the revision. A call that failed stores nothing, so retrying it with the same key runs it again.
* **Concurrency.** All writes go through the single writer (design §3.4). Of two concurrent calls with the same key and payload, the second sees the first's record and replays it.
* **Without a key** every call is a new save.

### 2.7 Check order and all-or-nothing

The first failing step decides the response. Nothing is written unless every step passes.

| Step | Where | Failure |
| --- | --- | --- |
| 1. Scope interception | MCP transport | `forbidden` |
| 2. `WRITE_RATE` per user (replays count too) | `internal/app`, before the transaction | `rate_limited` with `[{ "retry_after_s": N }]` |
| 3. `schema_version` | before the transaction | `invalid_input` or `unsupported_schema_version` |
| 4. Unknown keys, then later-phase keys, in the order of section 2.4 | before the transaction | `invalid_input` ("Unknown field") or `unsupported_field`, first failure only |
| 5. Shape and value rules (types, lengths after trimming, targeting combinations, duplicate IDs including duplicate `highlight_overrides[k].id` at its indexed `.id` path, and from Phase 11 `theme_overrides` shape and value bounds) | before the transaction | `invalid_input`, **first failure only** |
| 6. Idempotency lookup | inside the transaction | replay, or `idempotency_key_reused` |
| 7. Target: from Phase 11, first fail if the font list could not be read (`render_failed` or `internal_error`); then `document_id` or `base_document_id` exists, is the member's and is a resume; then `expected_version`; from Phase 11, validate the **merged** theme's `fonts.body` and `fonts.heading` against the discovered font list (after replay so an idempotent retry after a font is removed still replays, and catching inherited removed custom fonts) | inside the transaction | `render_failed`, `internal_error`, `not_found`, `invalid_input`, `conflict` |
| 8. Reference resolution against the live profile, then the checks that need the entries' types and sections | inside the transaction | `not_found` listing **every** bad profile ID, or `invalid_input`, first failure only |
| 9. Freeze (`resume-content.v1.md`), append the revision, update the head, store the idempotency record | inside the transaction | `internal_error` |

**Target first (step 7).** A failing target stops the call before step 8, so a call with an unknown `base_document_id` and an unknown highlight reports only `base_document_id`. Every bad ID is listed **within the step** that resolves it (`mcp-tools.md` section 4, rule 1).

**Reference resolution (step 8)** runs in this order:

1. Resolve `summary_variant_id`, then every `section_id` and `entry_id`, in input order. An ID is unresolved when it is unknown, another member's or soft-deleted.
2. For each **resolved** entry whose type has a `highlights` field, resolve its `highlight_ids` in order; a highlight ID is unresolved when it is not a current highlight of that entry. The `highlight_ids` of an unresolved entry, and of an entry whose type has no `highlights` field, are not resolved.
3. If any ID is unresolved, the call fails with `not_found` and one `details` item per ID in the order found, `{ "field": "<path>", "message": "<id> not found" }`, worded the same for every reason so nothing about other members leaks.
4. Otherwise, in input order, the first of these is `invalid_input`:
   * an entry that is a live entry of another section ("is not in this section"),
   * `highlight_ids` or `highlight_overrides` present on an entry whose type has no `highlights` field, even as `[]` ("is not allowed for this entry type"),
   * `display_style` on an entry whose type is not `work` or `volunteer` ("is not allowed for this entry type"),
   * `is_featured` on an entry whose type is not `skill` ("is not allowed for this entry type"),
   * a `field_overrides` key that is not a `text`, `longtext`, `date`, `url` or `enum` field of that entry's type, or whose value fails that field's kind rule, or an empty value on a required field,
   * a `highlight_overrides` item whose `id` is not among that entry's selected highlights ("must be a selected highlight of this entry").

**Error paths.** `save_resume` is a single-item input, so `index` is omitted and `field` carries the full path with zero-based bracketed positions, for example `content.sections[0].entries[1].highlight_ids[2]` (`errors.v1.md` section 1).

### 2.8 Schemas on the wire

The files under `schemas/` are the reference for implementers, tests and fixtures. They are not sent to MCP clients as they are:

* **Self-contained.** Every schema in `tools/list` is one JSON object: external `$ref`s are resolved and their `$defs` hoisted to the root. No client has to fetch another file.
* **Registration.** The three tools are registered with the SDK's low-level `Server.AddTool`, as `get_profile` is (`backend/internal/transport/mcp/server.go`). That form never validates arguments against the advertised schema; the handler receives the raw arguments and applies every rule itself, in the order of section 2.7, with the reference schema checked at step 5. The typed `mcp.AddTool` form, which validates before the handler runs, must not be used: it would turn `schema_version: 2` or a later-phase field into a protocol error instead of `unsupported_schema_version` or `unsupported_field`.
* **`save_resume` `inputSchema`.** `schemas/save_resume.v1.input.schema.json`, made self-contained, with its `required`, `const`, `pattern` and `additionalProperties: false` kept, so agents see the real constraints. Its descriptions name any remaining later-phase fields and say they are rejected until their phase (updated together with the handler when the Phase 11 implementation ticket removes the `later` gate on `theme_overrides`).
* **`list_documents` and `get_document` `inputSchema`.** The input tables in sections 5 and 6 as strict schemas with `additionalProperties: false`.
* **`outputSchema`.** `{ "type": "object", "oneOf": [<result>, <error>] }` from `schemas/save_resume.v1.outputs.schema.json` (`mcp-tools.md` section 5.2). In `get_document`'s, `revision.content` is `{ "type": "object", "additionalProperties": true }`, as `get_profile` keeps entry `data` open (`get_profile.v1.md` section 4); the per-type `schemas/resume-content.v1.schema.json` is for storage checks and tests, not for `tools/list`.
* **Probe gate.** The `oneOf` output schema and `structuredContent` on `isError` results still await the non-Go client check in design §16. If that check adopts a fallback from `mcp-tools.md` section 5.3, these three tools follow it, and the result and error objects in this file do not change.

## 3. What a save does

1. **Resolve and freeze.** The selection is resolved against the member's live profile inside the save transaction and frozen into `content_json` (`resume-content.v1.md`), together with the document's `title`, `company` and `role` after this save. The revision records `source_profile_revision_id`: the member's latest profile revision at that moment, or `null` if they have none.
2. **Template and theme.** The revision records the document's `template_id`, `template_version`, `theme_overrides_json` (from Phase 10, `rest-routes.md` section 10.1; `{}` when none) and `theme_snapshot_json`: the template version's default theme merged with the document's theme overrides (`template-data.v1.md` section 3.3). In Phases 6 to 10 the overrides are `{}`; from Phase 11 `theme_overrides` updates `documents.theme_overrides_json` and the new revision's `theme_overrides_json` and `theme_snapshot_json` per section 2.1.
3. **Append.** One `document_revisions` row (`created_by: "agent"`, `api_token_id`, `content_schema_version: 1`) and the document head (`version`, `title`, `company`, `role`, `jd_text`, `updated_at`) are written in one transaction (design §3.4). The head's `version` always equals its latest revision's.
4. **Every save appends.** Unlike profile saves, a save whose content equals the latest revision's still appends a revision. Retries are made safe by `idempotency_key`, not by content comparison.
5. **No rendering.** `save_resume` never compiles the template. Compile errors surface in Phase 7 from `render_document`.

## 4. `save_resume` result

`structuredContent` is `$defs.save_resume_result` in `schemas/save_resume.v1.outputs.schema.json`, and `content[0].text` is its compact JSON (`mcp-tools.md` section 5.1). The tool's `outputSchema` follows section 2.8.

| Key | Type | Notes |
| --- | --- | --- |
| `outcome` | `"created"`, `"appended"` or `"copied"` | Which target ran (section 2.2). A replay returns the original outcome. |
| `document` | object | The document head after the save (section 7.1). |
| `revision` | object | The new revision's metadata (section 7.2). The frozen content is not returned; read it with `get_document`. |

## 5. `list_documents`

**Input.** `{}`. No fields are defined; any key is `invalid_input` ("Unknown field").

**Result.** `$defs.list_documents_result`: `{ "documents": [ <document head> ] }`, ordered by `updated_at` descending, then `id` descending. Every document of the member is listed, of every kind (only resumes exist before Phase 12). There is no pagination in 1.0 (household scale). A member with no documents gets `{ "documents": [] }`.

## 6. `get_document`

**Input.**

| Field | Type | Rules |
| --- | --- | --- |
| `document_id` | UUID, required | One of the member's documents. Unknown or foreign is `not_found` on `field: "document_id"`. |
| `version` | integer >= 1, optional | The revision to return. Omitted: the latest. A version the document does not have is `not_found` on `field: "version"`. |

Unknown keys are `invalid_input` ("Unknown field").

**Result.** `$defs.get_document_result`:

| Key | Notes |
| --- | --- |
| `document` | The head (section 7.1) plus `jd_text` (`""` when unset). |
| `revision` | The requested revision's metadata (section 7.2) plus `content` (the stored `content_json`: `resume-content.v1` when `document.kind` is `"resume"`, or `cover-letter-content.v1` from Phase 12 when `document.kind` is `"cover_letter"`) and `theme` (the stored `theme_snapshot_json`, a complete `theme.json`). |
| `revisions` | Metadata of every revision of the document, newest first. No pagination in 1.0. |

`get_document` returns the stored content as saved. It never re-resolves references, so a resume reads the same after any profile edit.

**One snapshot.** The head, the requested revision and the revision list are read in one read transaction, and an omitted `version` means the latest revision in that same snapshot. A concurrent save therefore never produces a head at one version beside a list that already shows the next. `GET /api/v1/documents/{document_id}` follows the same rule.

## 7. Shared shapes

### 7.1 Document head

| Key | Type | Notes |
| --- | --- | --- |
| `id` | UUID | Document ID. |
| `kind` | `"resume"` or `"cover_letter"` | Only `resume` before Phase 12. |
| `title` | string | 1 to 200 characters. |
| `company`, `role` | string | `""` when unset. |
| `template` | object | `{ "id", "builtin_key", "name", "version" }`: the template version the document is on. `builtin_key` is `null` for custom templates (Phase 18). (REST `GET /documents` and `GET /documents/{id}` add REST-only `latest_version` from Phase 11; see `rest-routes.md` section 11.3.) |
| `version` | integer >= 1 | Equals the latest revision's `version`. Send it as `expected_version` to append. |
| `updated_at` | RFC 3339 UTC | Time of the latest revision. |

### 7.2 Revision metadata

| Key | Type | Notes |
| --- | --- | --- |
| `id` | UUID | Revision ID. |
| `version` | integer >= 1 | 1 for the first revision, then consecutive. Never reused. |
| `content_schema_version` | integer | `1` for content written under `resume-content.v1`. |
| `template` | object | `{ "id", "version" }` the revision was saved with. |
| `source_profile_revision_id` | UUID or `null` | The profile revision the content was frozen from. |
| `created_by` | `"agent"` or `"user"` | `"user"` arrives with the Phase 10 editor. |
| `api_token_id` | UUID or `null` | Set for agent saves. |
| `api_token_name` | string or `null` | The token's name, kept after the token is revoked (design §9.1). `null` for user saves. |
| `created_at` | RFC 3339 UTC | Time of the save. |

## 8. Errors

Every failure uses `errors.v1.md`. On MCP it is a tool result with `isError: true`; on REST it uses the status in `errors.v1.md` section 2. The `details` column describes MCP results. Phase 6 REST has only the two read routes, and their 404 `not_found` carries no `details` (`errors.v1.md` section 2).

| Code | Tool | When | `details` |
| --- | --- | --- | --- |
| `forbidden` | `save_resume` | The token lacks `documents:write`. | none |
| `rate_limited` | `save_resume` | `WRITE_RATE` refused the call. | `[{ "retry_after_s": N }]` |
| `invalid_input` | all | Wrong type, failed rule, unknown key, invalid target combination, duplicate ID, `highlight_ids` on a type without highlights, entry not in its section, document of another kind, an empty `field_overrides` value on a required field, or (from Phase 11) invalid `theme_overrides` or an unavailable font family. | `[{ "field", "message" }]`, first failure only |
| `unsupported_schema_version` | `save_resume` | `schema_version` is an integer other than 1. | `[{ "field": "schema_version", "message": "Supported versions: 1" }]` |
| `unsupported_field` | `save_resume` | A later-phase field is present. | `[{ "field", "message" }]` |
| `idempotency_key_reused` | `save_resume` | Same key, different input. | none |
| `not_found` | all | Unknown, foreign or deleted document, version, section, entry, highlight or summary variant. | one `{ "field", "message": "<id> not found" }` per bad ID (for `version`: "version N not found") |
| `conflict` | `save_resume` | Stale `expected_version`. | `[{ "field": "expected_version", "message": "document changed since you loaded it" }]` |
| `render_failed` | `save_resume` | (From Phase 11) the server could not list the installed fonts, which the merged theme is checked against. A replay is unaffected. A failure the renderer cannot categorise is `internal_error`. | `[{ "category": "<category>" }]` (`render_document.v1.md` section 6) |
| `internal_error` | all | Unexpected failure; logged against the request ID. | none |

## 9. Examples

All data is fictional and lives in `fixtures/`. The member's profile is `fixtures/profile.json`: a **projection** of a `get_profile` full result with `field_definitions` left out, so it does not validate as a `get_profile` result. It holds exactly the profile state the examples resolve against. The member saves with token `01960a3e-…0501` ("Claude Code - Workstation"), and their latest profile revision is `01960a3e-…0701`.

### 9.1 Create

Input (`fixtures/save_resume/create.json`):

```json
{
  "schema_version": 1,
  "idempotency_key": "acme-1",
  "title": "Acme Corp - Senior Data Engineer",
  "company": "Acme Corp",
  "role": "Senior Data Engineer",
  "jd_text": "Acme Corp is hiring a Senior Data Engineer to own streaming ingestion.\n\nYou will build Kafka pipelines and mentor engineers.",
  "content": {
    "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
    "sections": [
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000101",
        "entries": [
          {
            "entry_id": "01960a3e-9000-7b00-8000-000000000201",
            "highlight_ids": ["01960a3e-a000-7c00-8000-000000000303", "01960a3e-a000-7c00-8000-000000000301"]
          },
          {
            "entry_id": "01960a3e-9000-7b00-8000-000000000203",
            "highlight_ids": []
          }
        ]
      },
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000104",
        "entries": [{ "entry_id": "01960a3e-9000-7b00-8000-000000000205" }]
      }
    ]
  }
}
```

Result `structuredContent` (`fixtures/save_resume/create.result.json`):

```json
{
  "outcome": "created",
  "document": {
    "id": "01960a40-2000-7000-8000-000000000801",
    "kind": "resume",
    "title": "Acme Corp - Senior Data Engineer",
    "company": "Acme Corp",
    "role": "Senior Data Engineer",
    "template": { "id": "01960a3f-1000-7000-8000-000000000a01", "builtin_key": "resume-classic", "name": "Classic", "version": 1 },
    "version": 1,
    "updated_at": "2026-12-13T15:00:00Z"
  },
  "revision": {
    "id": "01960a40-3000-7000-8000-000000000901",
    "version": 1,
    "content_schema_version": 1,
    "template": { "id": "01960a3f-1000-7000-8000-000000000a01", "version": 1 },
    "source_profile_revision_id": "01960a3e-e000-7000-8000-000000000701",
    "created_by": "agent",
    "api_token_id": "01960a3e-c000-7e00-8000-000000000501",
    "api_token_name": "Claude Code - Workstation",
    "created_at": "2026-12-13T15:00:00Z"
  }
}
```

What to check:

* Neither target ID was sent, so a new document was created on the built-in template.
* The frozen content is `fixtures/resume-content.v1/create.json`: highlights `…0303` then `…0301` (the requested order, `…0302` left out); entry `…0203` has no highlights because `highlight_ids` was `[]`; the skill entry `…0205` sent no `highlight_ids` because its type has none; the headline is the variant's ("Platform Data Engineer").
* Sending the same input again with the same key within 24 hours returns this result unchanged and writes nothing.

### 9.2 Append

Input (`fixtures/save_resume/append.json`): `document_id` `…0801` with `expected_version: 1`, no `title`, and a new selection that adds highlight `…0302` and the education section. Result (`fixtures/save_resume/append.result.json`): `outcome: "appended"`, `document.version: 2`, `revision.version: 2`, and the title, company and role unchanged. The frozen content is `fixtures/resume-content.v1/append.json`.

### 9.3 Copy

Input (`fixtures/save_resume/copy.json`): `base_document_id` `…0801`, a new `title`, `company` and `role`, and the Default summary variant. Result (`fixtures/save_resume/copy.result.json`): `outcome: "copied"`, a new document `…0802` at version 1 on the base's template version (`resume-classic` version 1). The new document's `jd_text` is `""` because none was sent; document `…0801` is unchanged.

### 9.4 Both target IDs

Input: the append input plus `"base_document_id": "01960a40-2000-7000-8000-000000000801"`.

```json
{
  "error": {
    "code": "invalid_input",
    "message": "Some fields are not valid",
    "details": [{ "field": "base_document_id", "message": "Use document_id or base_document_id, not both" }]
  }
}
```

### 9.5 Unknown highlight

Input: the create input with `highlight_ids` `["…0303", "01960a3e-a000-7c00-8000-000000000304"]` on entry `…0201`. Highlight `…0304` exists, but on entry `…0203`, so it is not a highlight of `…0201`.

```json
{
  "error": {
    "code": "not_found",
    "message": "Some IDs were not found",
    "details": [
      {
        "field": "content.sections[0].entries[0].highlight_ids[1]",
        "message": "01960a3e-a000-7c00-8000-000000000304 not found"
      }
    ]
  }
}
```

No document, revision or idempotency record is written. A second bad ID anywhere in the input would add a second `details` item.

### 9.6 Unsupported schema version

Input: the create input with `"schema_version": 2`.

```json
{
  "error": {
    "code": "unsupported_schema_version",
    "message": "This schema version is not supported",
    "details": [{ "field": "schema_version", "message": "Supported versions: 1" }]
  }
}
```

### 9.7 A later-phase field

Input: the create input with `"theme_overrides": { "accent_color": "#112233" }` before Phase 11.

```json
{
  "error": {
    "code": "unsupported_field",
    "message": "Some fields are not supported yet",
    "details": [{ "field": "theme_overrides", "message": "This field is not supported yet" }]
  }
}
```

### 9.7a Phase 10 content overrides

Input (`fixtures/save_resume/override.json`): sets `headline_override`, `title_override`, `display_style: "compact"`, `field_overrides` (`position`), and `highlight_overrides` on `…0301`. The frozen output is `fixtures/resume-content.v1/override.json`, which keeps both `overrides` and the pre-override `source` values. Sending `display_style` on a `skill` entry or `is_featured` on a `work` entry returns `invalid_input` ("is not allowed for this entry type").

### 9.8 Stale version

Input: the append input (`expected_version: 1`) sent after the document reached version 2, with a new idempotency key.

```json
{
  "error": {
    "code": "conflict",
    "message": "The document changed since you loaded it",
    "details": [{ "field": "expected_version", "message": "document changed since you loaded it" }]
  }
}
```

### 9.9 Reused idempotency key

Input: the create input with the same `idempotency_key` but `"title": "Acme Corp - Staff Data Engineer"`, within 24 hours of the original.

```json
{
  "error": {
    "code": "idempotency_key_reused",
    "message": "This idempotency key was already used with a different request"
  }
}
```

### 9.10 List and get

`list_documents` with `{}` returns `fixtures/documents/list_documents.result.json`: the copy `…0802` first (newest `updated_at`), then `…0801` at version 2. `get_document` with `{ "document_id": "01960a40-2000-7000-8000-000000000801" }` returns `fixtures/documents/get_document.result.json`: the head with `jd_text`, revision 2 with its frozen `content` and `theme`, and both revisions newest first.

### 9.11 `theme_overrides` replace, clear and missing font (Phase 11)

Replace overrides on append (omitting `theme_overrides` instead would keep the prior overrides):

```json
{
  "schema_version": 1,
  "document_id": "01960a40-2000-7000-8000-000000000801",
  "expected_version": 2,
  "theme_overrides": {
    "fonts": { "body": "Inter", "heading": "IBM Plex Serif" },
    "colors": { "accent": "#1e3a5f" },
    "layout": { "company_grouping": true }
  },
  "content": { "sections": [] }
}
```

Clear all overrides back to the template version's defaults on append:

```json
{
  "schema_version": 1,
  "document_id": "01960a40-2000-7000-8000-000000000801",
  "expected_version": 3,
  "theme_overrides": {},
  "content": { "sections": [] }
}
```

Missing custom font in `theme_overrides` (`isError: true`, HTTP `200 OK`):

```json
{
  "error": {
    "code": "invalid_input",
    "message": "Some fields are not valid",
    "details": [{ "field": "theme_overrides.fonts.body", "message": "font family \"Garamond Custom\" is not available" }]
  }
}
```

## 10. Rules for implementers

* Keep resolution, freezing and phase gating in `internal/domain` and `internal/app`. The MCP and REST transports decode, call the use case and encode; they never touch SQLite.
* Run steps 2 to 5 of section 2.7 before `InTx`, and steps 6 to 9 inside one `InTx` (design §3.4). Never call Ollama or Typst inside it.
* Read the live profile on the writer connection inside the transaction, so the frozen content and `source_profile_revision_id` match.
* Compute the request hash with the same RFC 8785 encoder as profile snapshots (`profile-snapshot.v1.md` section 2).
* Store the compact JSON bytes of `save_resume_result` in `idempotency_keys.response`, and replay those bytes (section 2.6).
* Decode the input once into a structure that the step 4 key-order walk (section 2.4) can follow deterministically; never depend on Go map iteration order.
* Settle the non-Go client check in design §16 before registering these tools' output schemas (CHIT-25), and follow section 2.8 if it adopts a fallback.
* Test the error examples of section 9 through `tools/call`, not only against the use case, so the advertised input schema can never turn one into a protocol error.
* Never log `jd_text`, `content` or resume text; log `request_id`, `user_id`, `api_token_id`, the tool name, outcome and duration (`mcp-tools.md` section 1).
* Keep every fixture under `fixtures/` valid against the schemas under `schemas/` when either changes.

## Approval

Proposed together with `resume-content.v1.md`, `template-data.v1.md` and the Phase 6 updates to `mcp-tools.md`, `rest-routes.md`, `errors.v1.md` and `docs/system_design.md`. Phase 6 implementation (CHIT-24 onward) may begin once the maintainer approves by merging the pull request that adds this file. Any later change needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending (Phase 6 baseline) | |
| rnair86 (maintainer) | approved (Phase 10 MCP content overrides activation) | 2026-12-24 |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-71 contract PR (Phase 11 MCP `theme_overrides` semantics and font check ordering) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges https://github.com/rnair86/chitragupta/pull/140 (`render_failed` when a save cannot list the installed fonts) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 `get_document` `revision.content` dispatch by `document.kind`) | |
