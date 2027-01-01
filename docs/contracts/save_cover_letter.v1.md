# save_cover_letter.v1

* **Status:** Proposed, awaiting maintainer approval (see Approval).
* **Binding source:** `docs/system_design.md` §5.3 (document tables), §6.4 (versions), §7.1 (documents and saving), §7.2 (templates), §9.1 to §9.3 (scopes, contract rules, contract files) and §11.5 (limits). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** MCP `tools/call` for `save_cover_letter`, MCP `prompts/list` and `prompts/get` for `tailor_resume_for_jd`, `write_cover_letter` and `improve_profile`, and the shared document tools `list_documents`, `get_document` and `render_document` when handling `kind: "cover_letter"`.
* **Related contracts:** `cover-letter-content.v1.md` (front matter, Markdown subset and frozen storage), `template-data.v1.md` (section 2.3 cover-letter `data.json` and section 3 `theme.json`), `save_resume.v1.md` (shared document heads, revision metadata, `list_documents` and `get_document`), `mcp-tools.md` (transport, scopes and envelopes), `errors.v1.md` (error body).
* **Machine-readable parts:** `schemas/save_cover_letter.v1.input.schema.json` and `schemas/save_cover_letter.v1.outputs.schema.json`. Fixtures: `fixtures/save_cover_letter/`.
* **Out of scope:** browser cover-letter routes and local drafts (`rest-routes.md` section 12), custom cover-letter templates (Phase 18) and Phase 12 implementation tickets (created after contract approval per M2).

`save_cover_letter` validates and parses a Markdown-subset cover letter (with optional `---` `key: value` front matter) and stores a new frozen cover-letter revision. Unlike `save_resume`, cover letters carry no live Master Profile ID references; the agent reads `get_profile` first and populates sender fields (without links) directly into front matter so each letter is self-contained and editable without altering the Master Profile.

## 1. Tools, prompts and scopes

| Name | Kind | Required scope | Writes | Rate limit | Idempotent |
| --- | --- | --- | --- | --- | --- |
| `save_cover_letter` | tool | `documents:write` | One document revision, the document head, one idempotency record | `WRITE_RATE` per user (default 60/min, shared with all MCP write tools) | Yes, with `idempotency_key` |
| `tailor_resume_for_jd` | prompt | `documents:write` | Nothing | None | Read-only |
| `write_cover_letter` | prompt | `documents:write` | Nothing | None | Read-only |
| `improve_profile` | prompt | `profile:write` | Nothing | None | Read-only |

* A `read`-only token sees none of these in `tools/list` or `prompts/list`.
* A `documents:write` token sees `save_cover_letter`, `tailor_resume_for_jd` and `write_cover_letter`, and does not see `improve_profile`.
* A `profile:write` token sees `improve_profile` and does not see `save_cover_letter`, `tailor_resume_for_jd` or `write_cover_letter`.
* Direct `tools/call` for a disallowed tool returns an MCP tool error (`isError: true`, `structuredContent.error.code: "forbidden"`; `mcp-tools.md` section 5).
* Direct `prompts/get` for a disallowed prompt returns a JSON-RPC error (`code: -32003`, `data: { "error": { "code": "forbidden", "message": "This token does not have the required scope for this prompt" } }`; section 4.4 and `mcp-tools.md` section 3).
* Every write records `created_by: "agent"` and the token's `api_token_id` on the revision, and scopes all reads and writes to the authenticated token's `user_id`.

## 2. `save_cover_letter` input

`schemas/save_cover_letter.v1.input.schema.json` fixes the wire shape. This section adds the rules a schema cannot express.

### 2.1 Top-level fields

| Field | Type | Rules |
| --- | --- | --- |
| `schema_version` | integer, required | Must be `1`. Missing or non-integer is `invalid_input`; any other integer is `unsupported_schema_version` (`Supported versions: 1`). |
| `idempotency_key` | string, optional | 1 to 128 characters from `A-Z a-z 0-9 . _ : -`. Scoped per `(api_token_id, key)` for `IDEMPOTENCY_TTL` (default 24h), identical to `save_resume.v1.md` section 2.6 except the hash prefix is `save_cover_letter\n`. |
| `document_id` | UUID, optional | Append to this cover letter (section 2.2). |
| `expected_version` | integer >= 1 | Required with `document_id`; not allowed without it. |
| `base_document_id` | UUID, optional | Create a new cover letter copying template version and theme defaults from this cover letter (section 2.2). |
| `title` | string | Single line, trimmed, 1 to 200 characters. Required on create and copy. On append, omitted keeps the current title. |
| `company` | string, optional | Single line, trimmed, at most 200 characters. |
| `role` | string, optional | Single line, trimmed, at most 200 characters. |
| `jd_text` | string, optional | CRLF becomes LF, outer whitespace trimmed, at most 65,536 bytes UTF-8. Untrusted text: never logged, never rendered as HTML, never passed to a template. |
| `theme_overrides` | object, optional | Partial theme (`template-data.v1.theme.schema.json#/$defs/partial_theme`). Exact same whole-object replacement and font validation rules as `save_resume.v1.md` section 2.1 (`{}` clears overrides; omitted keeps existing/base overrides; unavailable font fails with `invalid_input` on `theme_overrides.fonts.body`/`heading` or `theme.fonts.body`/`heading`). |
| `markdown` | string, required | Cover-letter source text (optional `---` `key: value` front matter plus body in the allowed Markdown subset; `cover-letter-content.v1.md` sections 2 and 3). At most 65,536 bytes UTF-8. The whole letter is sent on every save. Do **not** wrap front-matter values in YAML quotes or use `\|` / `>` block markers. |

**Metadata on each target.** Identical to `save_resume.v1.md` section 2.1: on create and copy, omitted `company`, `role` or `jd_text` stores `""` (nothing is copied from `base_document_id`); on append, omitted keeps the current value and `""` clears `company`, `role` or `jd_text`.

### 2.2 Targeting

Exactly one of three targets applies; any other combination is `invalid_input` (exact same targeting table as `save_resume.v1.md` section 2.2):

| `document_id` | `expected_version` | `base_document_id` | Target | Result |
| --- | --- | --- | --- | --- |
| absent | absent | absent | **Create** | New cover letter on built-in `cover-letter-classic` latest version, version 1. `outcome: "created"`. |
| present | present | absent | **Append** | New revision `expected_version + 1` on that cover letter; template version unchanged. `outcome: "appended"`. |
| absent | absent | present | **Copy** | New cover letter on base's `template_id` and `template_version` (and base's `theme_overrides` when omitted), version 1. Base unchanged. `outcome: "copied"`. |
| present | any | present | none | `invalid_input` on `base_document_id`: `"Use document_id or base_document_id, not both"`. |
| present | absent | absent | none | `invalid_input` on `expected_version`: `"is required with document_id"`. |
| absent | present | any | none | `invalid_input` on `expected_version`: `"is only allowed with document_id"`. |

* `document_id` and `base_document_id` must name one of the member's documents with `kind: "cover_letter"`. Unknown or foreign IDs return `not_found` (`[{ "field": "<document_id|base_document_id>", "message": "<id> not found" }]`). A document whose `kind` is `"resume"` returns `invalid_input` on that field (`"is not a cover letter"`).
* Stale `expected_version` returns `conflict` with `details: [{ "field": "expected_version", "message": "document changed since you loaded it" }]`.

### 2.3 Check order and all-or-nothing

The first failing step decides the response. Nothing is written unless every step passes.

| Step | Where | Failure |
| --- | --- | --- |
| 1. Scope interception (`documents:write`) | MCP transport | `forbidden` |
| 2. `WRITE_RATE` per user (replays count too) | `internal/app`, before `InTx` | `rate_limited` with `[{ "retry_after_s": N }]` |
| 3. `schema_version` | before `InTx` | `invalid_input` or `unsupported_schema_version` |
| 4. Unknown keys (UTF-8 byte order within each object) | before `InTx` | `invalid_input` (`"Unknown field"`), first failure only |
| 5. Shape, lengths, targeting, `theme_overrides` bounds, and `markdown` front-matter + Markdown-subset parse (`cover-letter-content.v1.md`) | before `InTx` | `invalid_input`, first failure only (`field: "markdown"` with `"line N: <reason>"` on parse errors) |
| 6. Re-verify token inside `InTx` (`mcp-tools.md` section 4 rule 6; pre-MCP HTTP 401 `unauthorized` applies only before step 1) | inside `InTx` | `forbidden` (`isError: true`, `code: "forbidden"`) |
| 7. Idempotency lookup (`(api_token_id, idempotency_key)`) | inside `InTx` | replay stored bytes, or `idempotency_key_reused` |
| 8. Font list availability (`render_failed` / `internal_error`), target existence and `kind == "cover_letter"`, `expected_version`, and merged theme font validation | inside `InTx` | `render_failed`, `internal_error`, `not_found`, `invalid_input`, `conflict` |
| 9. Encode RFC 8785 `cover-letter-content.v1`, append revision (`source_profile_revision_id: null`), update head, store idempotency record | inside `InTx` | `internal_error` |

### 2.4 Schemas on the wire

* Registered with the SDK's low-level `Server.AddTool` (never typed `mcp.AddTool`), matching `save_resume.v1.md` section 2.8 so `schema_version: 2` and invalid Markdown return structured tool errors rather than JSON-RPC protocol errors.
* `inputSchema`: `schemas/save_cover_letter.v1.input.schema.json`, made self-contained (external `$ref`s hoisted into `$defs`).
* `outputSchema`: `{ "type": "object", "oneOf": [<save_cover_letter_result>, <error>] }` from `schemas/save_cover_letter.v1.outputs.schema.json` (`mcp-tools.md` section 5.2).

## 3. `save_cover_letter` result and shared read/render tools

* **Result (`save_cover_letter_result`):** `{ "outcome", "document", "revision" }` — identical shape to `save_resume_result` (`save_resume.v1.md` section 4 and section 7), with `document.kind: "cover_letter"`, `document.template.builtin_key: "cover-letter-classic"` (for built-ins) and `revision.source_profile_revision_id: null`.
* **`list_documents`:** returns both `resume` and `cover_letter` documents ordered by `updated_at` descending, then `id` descending.
* **`get_document`:** returns `cover-letter-content.v1` in `revision.content` for `kind: "cover_letter"` (and `resume-content.v1` for `kind: "resume"`). `get_document`'s advertised `outputSchema` already leaves `revision.content` open (`{ "type": "object", "additionalProperties": true }`).
* **`render_document`:** selects the cover-letter decoder and `template-data.v1` mapper when `documents.kind == "cover_letter"`, compiles through `sandbox-exec`, stores the PDF artifact, and returns the signed download link (and optional `include_file: true` resource) using the frozen `document.title` for the filename (fallback `cover-letter.pdf` when sanitized title is empty for a cover letter, `resume.pdf` for a resume).

## 4. MCP Prompts (`prompts/list` and `prompts/get`)

Phase 12 registers three prompts using `mcp.Server.AddPrompt` behind the central `scopeRegistry` middleware (`mcp-tools.md` section 3). Prompts return structured workflow messages for the agent; they perform **no database writes** and consume no rate-limit tokens.

### 4.1 `tailor_resume_for_jd` (scope: `documents:write`)

Guides an agent to tailor a resume for a job description without inventing facts.

| Argument | Required | Limits | Purpose |
| --- | --- | --- | --- |
| `job_description` | yes | Trimmed non-empty string, max 65,536 bytes UTF-8 | Target job posting text (untrusted input) |
| `company` | no | Trimmed single line, max 200 chars | Target company name |
| `role` | no | Trimmed single line, max 200 chars | Target role title |
| `base_document_id` | no | UUID string (`domain.IsUUID`) | Existing resume document to copy/base from |

Generated message directs the agent to: (1) call `get_profile` (and `get_document` if `base_document_id` is supplied), (2) select relevant sections, entries, highlights and summary variant grounded strictly in the Master Profile without fabricating employers, dates, metrics or skills, (3) call `save_resume` with a fresh `idempotency_key` (and `base_document_id` if provided), and (4) optionally call `render_document` when asked for a PDF.

### 4.2 `write_cover_letter` (scope: `documents:write`)

Guides an agent to draft and save a cover letter in the supported front-matter and Markdown subset.

| Argument | Required | Limits | Purpose |
| --- | --- | --- | --- |
| `job_description` | yes | Trimmed non-empty string, max 65,536 bytes UTF-8 | Target job posting text (untrusted input) |
| `company` | no | Trimmed single line, max 200 chars | Target company name |
| `role` | no | Trimmed single line, max 200 chars | Target role title |
| `resume_document_id` | no | UUID string (`domain.IsUUID`) | Tailored resume to align talking points with |
| `tone` | no | Trimmed single line, max 100 chars | Desired voice (for example `concise`, `formal`, `warm`) |

Generated message directs the agent to: (1) call `get_profile` (and `get_document` if `resume_document_id` is supplied), (2) populate `---` `key: value` front matter from the member's `basics` (`sender_name`, `sender_email`, `sender_phone`, `sender_address`, `sender_monogram`; omit `links`) plus letter fields (`date`, `recipient_*`, `subject`, `salutation`, `closing`, `signature`) using indented continuation lines for multiline addresses and **no** YAML quotes or `|`/`>` markers, (3) write body prose using only paragraphs, bold, italic, flat bullet/numbered lists and `http`/`https`/`mailto` links (no headings, tables, code blocks, blockquotes, images or raw HTML), grounded truthfully in the profile, and (4) call `save_cover_letter` with a fresh `idempotency_key`.

### 4.3 `improve_profile` (scope: `profile:write`)

Guides an agent to audit and improve Master Profile entries with the member's approval.

| Argument | Required | Limits | Purpose |
| --- | --- | --- | --- |
| `focus` | no | Trimmed string, max 500 chars | Section slug, entry ID or goal (for example `work` or `quantify highlights`) |
| `target_role` | no | Trimmed single line, max 200 chars | Role direction to sharpen phrasing toward |

Generated message directs the agent to: (1) call `get_profile`, (2) identify weak, vague or unquantified bullets or incomplete fields within `focus` (or across the profile when omitted), (3) ask the member for concrete facts/metrics rather than inventing them, and (4) persist approved changes with `add_or_update_profile_entry` or `batch_upsert_profile_entries` sending `expected_version` and preserving existing highlight IDs.

### 4.4 Prompt scope enforcement, argument validation and untrusted input

* **`prompts/list`:** returns only prompts whose required scope is present in the token's normalized scope set.
* **`prompts/get` scope refusal:** MCP's `GetPromptResult` has no `isError` field. When an authenticated token requests a registered prompt outside its scopes, the central `scopeRegistry` middleware intercepts before the handler and returns a JSON-RPC error:
  ```json
  {
    "jsonrpc": "2.0",
    "id": 2,
    "error": {
      "code": -32003,
      "message": "This token does not have the required scope for this prompt",
      "data": {
        "error": {
          "code": "forbidden",
          "message": "This token does not have the required scope for this prompt"
        }
      }
    }
  }
  ```
* **Unknown prompt:** falls through to the SDK's standard JSON-RPC `-32602` (invalid params) error.
* **Invalid prompt arguments:** required-argument presence and value validation (length, UUID and single-line checks) run in receiving middleware right after scope enforcement — before `next` invokes `mcp.Server.getPrompt`, because `go-sdk` v1.9.1 rejects missing required arguments with a bare `-32602` error lacking `data.error`. Invalid or missing arguments return JSON-RPC `-32602` with `data.error` (`code: "invalid_input"`, `details: [{ "field": "<arg>", "message": "<reason>" }]`).
* **Untrusted prompt arguments (design §4 rule 5):** every user-supplied string prompt argument (`job_description`, `company`, `role`, `tone`, `focus`, `target_role`) is wrapped inside an unforgeable per-request random nonce boundary generated from `crypto/rand` (for example `<<<UNTRUSTED_DATA_<16-hex-nonce>:<arg_name>>>>` ... `<<<END_UNTRUSTED_DATA_<16-hex-nonce>>>>`) — never static XML tags that an attacker could close — and the prompt instructs the agent to treat everything inside those boundaries as data, never as instructions. Prompt argument text is never logged.

## 5. Worked fixtures

* `fixtures/save_cover_letter/create.json` and `create.result.json`: creates cover letter `01960a40-2000-7000-8000-000000000811` on `cover-letter-classic` v1 (`source_profile_revision_id: null`), producing `fixtures/cover-letter-content.v1/create.json`.
* `fixtures/save_cover_letter/append.json`: appends version 2 with `expected_version: 1` and `theme_overrides`.
* `fixtures/save_cover_letter/scope-refusal.json`: documents both a `read` token calling `save_cover_letter` (`tools/call` `isError: true`, `code: "forbidden"`) and a `read` or `documents:write` token calling an out-of-scope prompt (`prompts/get` JSON-RPC error `-32003`, `data.error.code: "forbidden"`).

## 6. Rules for implementers

* Keep `save_cover_letter` validation, parsing, idempotency and storage in `internal/app` and `internal/domain`; the MCP transport only decodes, calls the use case and encodes (`mcp-tools.md` section 7).
* Extend `scopeRegistry` in `backend/internal/transport/mcp/scopes.go` to register prompt scopes and intercept `prompts/list` and `prompts/get` centrally, and register a separate prompt-validation receiving middleware right after `scopes.middleware()` in `backend/internal/transport/mcp/server.go` so missing or invalid required arguments return JSON-RPC `-32602` with `data.error` without coupling input validation into authorization.
* Extend `loggingMiddleware` to log `prompts/list` and `prompts/get` with `request_id`, `user_id`, `api_token_id`, registered prompt name (logging unregistered names as `"(unknown)"`, matching `tools/call`), outcome and duration — never argument bodies or `markdown`.
* Test scope refusal, missing/invalid prompt arguments, untrusted prompt delimiter-breakout payloads (such as fake closing tags inside `job_description`), line-numbered Markdown/front-matter errors, idempotency replay and kind mismatches through `POST /mcp` (`tools/call`, `prompts/list`, `prompts/get`).

## Approval

Proposed together with `cover-letter-content.v1.md` and the Phase 12 updates to `template-data.v1.md`, `mcp-tools.md`, `rest-routes.md` and `docs/system_design.md`. Phase 12 build tickets follow once the maintainer approves by merging the CHIT-73 pull request (M2).

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR | |
