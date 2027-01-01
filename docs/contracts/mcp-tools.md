# mcp-tools

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §9.1 (scopes), §9.2 (contract rules), §9.3 (contract files), §10 (security), §11.3 (observability), §11.5 (limits) and §16 (open items). If this file and the design disagree, the design wins and this file is corrected.
* **Errors:** HTTP transport rejections and MCP tool errors both use the object shape in `errors.v1.md`.
* **Scope:** Transport, authentication, scopes, output-schema rules, error handling and tool/prompt registration for Phase 5 (`get_profile.v1.md`), Phase 6 (`save_resume.v1.md`), Phase 7 (`render_document.v1.md`), Phase 9 (`profile-write.v1.md`) and Phase 12 (`save_cover_letter.v1.md`) are binding detail. Later tools are listed by phase for planning only; each phase's own contract fixes their schemas and rules.
* **Out of scope:** API token REST routes and CLI (`rest-routes.md`, CHIT-21), MCP server implementation (CHIT-22), and Phase 14+ search tools.

## 1. Endpoint and transport

`/mcp` serves the Model Context Protocol over Streamable HTTP in stateless JSON mode using `github.com/modelcontextprotocol/go-sdk` (`Stateless: true`, `JSONResponse: true`, `DisableLocalhostProtection: true`).

* **Path:** exact `/mcp` only (outside `/api/v1`). Any subpath under `/mcp/` returns `404 not_found`.
* **Method:** `POST` only. Every other method (`GET`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`) returns `405 method_not_allowed` with header `Allow: POST` and the JSON error body from `errors.v1.md`; `HEAD` returns `405 Method Not Allowed` with `Allow: POST` and no response body. Stateless mode offers no SSE stream and no MCP session ID.
* **Headers and caching:** responses carry `Content-Type: application/json`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff` and `X-Request-ID`.
* **Body limit:** shared 1 MB request body cap across `/api/v1` and `/mcp`; larger requests fail with `413 invalid_input`.
* **Cross-origin protection:** wrapped by the shared `net/http.CrossOriginProtection` trusting `APP_BASE_URL`. Non-browser clients sending neither `Origin` nor `Sec-Fetch-Site` are allowed; a disallowed browser `Origin` or cross-site request fails with `403 forbidden`.
* **Host check:** `Host` must match `APP_BASE_URL`; a mismatch fails with `421 misdirected_request`.
* **Observability:** every `/mcp` request is logged with `request_id`, `user_id` and `api_token_id` (once authenticated), JSON-RPC method, registered tool or prompt name (unregistered names logged as `"(unknown)"`), outcome and duration, including `initialize`, `tools/list`, `prompts/list`, `prompts/get`, HTTP rejections and protocol rejections. Never log raw tokens, cookies, profile text, job descriptions, prompt arguments or Markdown bodies.

## 2. Authentication and HTTP rejection order

`/mcp` accepts **Bearer API tokens only** (`Authorization: Bearer cgt_<token>`).

* **No session cookies:** browser session cookies are never accepted on `/mcp`. A request carrying only a valid session cookie fails with `401 unauthorized`.
* **Member accounts only:** admin accounts cannot hold API tokens (design §4 rule 2). Any credential belonging to an admin account is rejected with `401 unauthorized`.
* **Invalid states:** a missing or malformed `Authorization` header, an unknown token digest, a revoked token, an expired token, a disabled user or an admin account all return the exact same `401 unauthorized` body so responses never reveal token or account state.
* **No password gate:** the `must_change_password` flag applies to browser `/api/v1` sessions only and does not block `/mcp` tokens (design §10, `errors.v1.md` section 4).
* **`last_used_at`:** a valid token updates `api_tokens.last_used_at` at most once per minute (design §11.5).

### Pre-MCP rejection order

The first check that fails returns an HTTP JSON response with the `errors.v1.md` body before the MCP SDK handles the request:

1. Host mismatch: `421 misdirected_request`.
2. Cross-origin check (unsafe HTTP methods): `403 forbidden`.
3. Declared body size over 1 MB (`Content-Length`): `413 invalid_input`.
4. HTTP method other than `POST`: `405 method_not_allowed` with `Allow: POST`.
5. Bearer token authentication: `401 unauthorized`.
6. Streaming body overflow over 1 MB (missing or inaccurate `Content-Length`): `413 invalid_input`.
7. MCP JSON-RPC handling (initialize, list, tool calls).

Because authentication runs at step 5, **MCP has no tool-level `unauthorized` error code**. Auth failures are always HTTP 401; scope denials on an authenticated token are always tool-level `forbidden` (section 5).

## 3. Scopes and presets

API tokens carry a non-empty set of scopes drawn from three names. Write scopes imply `read`.

| Scope | Implies | Grants |
| --- | --- | --- |
| `read` | none | Read-only profile, search, match, document and render tools |
| `documents:write` | `read` | Saving tailored resumes and cover letters, plus tailoring prompts |
| `profile:write` | `read` | Modifying the Master Profile, plus the profile-improvement prompt |

`documents:write` and `profile:write` do not imply each other. A token holding `documents:write` cannot invoke `profile:write` tools, and a token holding `profile:write` cannot invoke `documents:write` tools.

### Token presets (reference)

| Preset | Scopes | Expiry rule |
| --- | --- | --- |
| Read only | `read` | Optional expiry |
| Tailoring (default) | `read`, `documents:write` | Optional expiry |
| Profile import | `read`, `profile:write` | Capped at `PROFILE_TOKEN_TTL` (default `24h`) |
| Advanced | Any non-empty valid combination (normalized so write scopes imply `read`) | Any token holding `profile:write` expires within `PROFILE_TOKEN_TTL`, however created (UI or CLI) |

### Scope enforcement on `/mcp`

* **`tools/list`:** filters registered tools to those whose required scope is present in the authenticated token's normalized scope set. Out-of-scope tools are omitted from the list.
* **`tools/call`:** intercepts every call before the tool handler executes. If the named tool is registered on the server and its required scope is not in the token's scope set, the interceptor immediately returns a tool result with `isError: true` and `code: "forbidden"` (section 5) without running the tool handler.
* **Unknown tools:** calling a tool name that is not registered on the server at all (for example, a tool planned for a later phase) is not a scope denial and is handled as an MCP JSON-RPC protocol error by the SDK.
* **`prompts/list` and `prompts/get` (Phase 12+):** `prompts/list` filters registered prompts to those whose required scope is present in the token's normalized scope set. `prompts/get` intercepts disallowed prompts before handler execution and returns a JSON-RPC error (`code: -32003`, `data: { "error": { "code": "forbidden", "message": "This token does not have the required scope for this prompt" } }`) because `GetPromptResult` has no `isError` flag (`save_cover_letter.v1.md` section 4.4). Unregistered prompt names fall through to the SDK's standard JSON-RPC invalid-params error (`-32602`).

## 4. Tools and prompts matrix by phase

Each row is registered from its phase on; Phase 5, Phase 6, Phase 7, Phase 9 and Phase 12 rows are binding. Later rows are listed for planning and scope alignment; each tool's input and output schemas are fixed by its own contract before its phase.

| Name | Kind | Required scope | Phase | Contract | Notes |
| --- | --- | --- | --- | --- | --- |
| `get_profile` | tool | `read` | 5 | `get_profile.v1.md` | Full and `view: "summary"` layouts; versions and field definitions |
| `save_resume` | tool | `documents:write` | 6 | `save_resume.v1.md` | Creates, appends to or copies a tailored resume; freezes the selection; idempotent; subject to `WRITE_RATE` |
| `list_documents` | tool | `read` | 6 | `save_resume.v1.md` | Lists the member's saved documents |
| `get_document` | tool | `read` | 6 | `save_resume.v1.md` | Reads one saved document, one revision's frozen content and theme, and its revision list |
| `render_document` | tool | `read` | 7 | `render_document.v1.md` | Renders or reuses stored PDF; returns signed link (and optional `include_file`); subject to `RENDER_RATE` |
| `add_or_update_profile_entry` | tool | `profile:write` | 9 | `profile-write.v1.md` | Adds or updates one profile entry; requires `expected_version` on update; idempotent; subject to `WRITE_RATE` |
| `batch_upsert_profile_entries` | tool | `profile:write` | 9 | `profile-write.v1.md` | Upserts `basics`, `sections` and `entries`, all or nothing, in at most one revision; idempotent; subject to `WRITE_RATE` |
| `save_cover_letter` | tool | `documents:write` | 12 | `save_cover_letter.v1.md` | Saves a Markdown-subset cover letter revision; idempotent; subject to `WRITE_RATE` |
| `tailor_resume_for_jd` | prompt | `documents:write` | 12 | `save_cover_letter.v1.md` | Prompt workflow for tailoring a resume to a job description |
| `write_cover_letter` | prompt | `documents:write` | 12 | `save_cover_letter.v1.md` | Prompt workflow for writing a cover letter |
| `improve_profile` | prompt | `profile:write` | 12 | `save_cover_letter.v1.md` | Prompt workflow for improving Master Profile entries |
| `search_profile` | tool | `read` | 14 | `search_profile.v1` | Keyword search over `profile_chunks` |
| `match_job_description` | tool | `read` | 15 | `match_job_description.v1` | Hybrid keyword + vector matching with `mode` and `coverage` |

### Cross-tool contract rules (design §9.2)

These rules apply across all tools as each phase introduces them:

1. **User isolation:** every tool scopes reads and writes to the authenticated token's `user_id`. Unknown IDs and another user's IDs reject the whole call with `not_found` and list each bad ID identically as `{ "field": "<input name>", "message": "<id> not found" }` (with `index` for list inputs). A tool that resolves IDs in more than one step lists every bad ID of the first failing step; its contract fixes the step order (for `save_resume`, the target before the profile references, `save_resume.v1.md` section 2.7).
2. **Optimistic concurrency:** updates require `expected_version`; a stale version returns `conflict`.
3. **Idempotency (Phase 6+ write tools):** optional `idempotency_key` scoped per `(api_token_id, key)` for `IDEMPOTENCY_TTL`, checked before `expected_version`. Reusing a key with a different canonical input returns `idempotency_key_reused`.
4. **Rate limits (Phase 6+):** all write tools (`save_resume`, the two Phase 9 profile write tools and Phase 12 `save_cover_letter`) share one per-user `WRITE_RATE` limiter (default 60/min), where one batch call counts once; `render_document` shares the per-user `RENDER_RATE` limiter (default 30/min) with REST export. Throttled calls return `rate_limited` with `details: [{ "retry_after_s": N }]`.
5. **Audit attribution (Phase 6+):** agent writes record `created_by: "agent"` and `api_token_id`.
6. **Write order (Phase 6+):** a write re-checks the token inside its transaction, then looks for an idempotency replay, then checks targets and versions.

### Test-only tool (Phase 5)

Phase 5's exit requires verifying that `tools/list` hides a `documents:write` tool from a `read`-only token and that direct `tools/call` returns `forbidden` before execution (design §14.2). That probe tool is registered only in `_test.go` test builds, is never registered in production binaries, and is not part of this contract's tool matrix.

## 5. Tool results, errors and output schemas

### 5.1 Success and error envelopes

Every `tools/call` response carries both structured data and a JSON text content block (design §9.2 rule 6):

* **On success** (`isError` omitted or `false`):
  * `structuredContent` holds the tool's success JSON object (which never contains a top-level `error` key).
  * `content` holds `{ "type": "text", "text": "<compact JSON of structuredContent>" }` as `content[0]`; a tool's contract may append additional content blocks (for example, `render_document` appends an embedded PDF resource when `include_file: true`).
* **On tool error** (`isError: true`):
  * `structuredContent` holds `{ "error": <errors.v1 body> }`, where `<errors.v1 body>` has `code`, `message` and optional non-empty `details` (`errors.v1.md` section 1).
  * `content` holds `{ "type": "text", "text": "<compact JSON of structuredContent>" }` as `content[0]`; a tool's contract may append additional content blocks (for example, `render_document` appends an embedded PDF resource when `include_file: true`).

The HTTP status for an MCP `tools/call` error is `200 OK` (carrying a JSON-RPC result with `isError: true`), in contrast to pre-MCP HTTP rejections in section 2 (`401`, `403`, `405`, `413`, `421`).

### 5.2 Primary `outputSchema` (`type: object` + `oneOf`)

Every tool declares an `outputSchema` whose root is `"type": "object"` with a `"oneOf"` separating its mutually exclusive success shape(s) from the common error envelope (design §9.2 rule 6):

```json
{
  "type": "object",
  "oneOf": [
    {
      "type": "object",
      "description": "Tool-specific success object (no top-level error key)",
      "additionalProperties": false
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

The success branch(es) and the error branch are mutually exclusive: no success branch defines `error` and every branch sets `additionalProperties: false`, while the error branch requires `error`.

### 5.3 Documented compatibility fallback (probe-gated)

Design §16 holds an open Phase 5 probe to verify whether `github.com/modelcontextprotocol/go-sdk` and common MCP clients (Claude Code, Codex CLI, Gemini CLI, Cursor) accept:

1. a root `type: "object"` + `oneOf` `outputSchema` in `tools/list` and tool output validation; and
2. `structuredContent` alongside `isError: true` on tool error results.

If the Phase 5 probe (CHIT-22) shows that the SDK or target clients reject either construct, the documented compatibility fallback is:

* **Fallback A (`oneOf` output schema rejected):** replace the tool's `outputSchema` with a permissive object schema (`{ "type": "object", "additionalProperties": true }`). Runtime responses still return the exact same `structuredContent` object and matching JSON text content block defined by the tool contract.
* **Fallback B (`structuredContent` on `isError: true` rejected):** omit `structuredContent` when `isError` is `true`, and return the exact `{ "error": { "code", "message", "details"? } }` JSON object in the single `content[0]` text block with `isError: true`.

**Approval gate for fallback adoption:** run the probe in CHIT-22 before finalizing the `outputSchema` and error-result implementation (design §16). Neither fallback may be adopted silently. If the probe requires Fallback A, Fallback B, or both, record the probe evidence, update the affected contracts (`mcp-tools.md`, `get_profile.v1.md`, `errors.v1.md`) and `docs/system_design.md` §§9.2 and 16, and obtain maintainer reapproval before adopting the fallback.

## 6. Examples

### 6.1 HTTP 401 rejection (missing, invalid, cookie-only, revoked, expired, disabled or admin credential)

```http
POST /mcp HTTP/1.1
Host: chitragupta.example
Content-Type: application/json
Cookie: chitragupta_session=...

{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
```

Response (before MCP handling):

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json
Cache-Control: no-store

{ "code": "unauthorized", "message": "Valid API token required" }
```

### 6.2 HTTP 405 rejection (non-POST method)

```http
GET /mcp HTTP/1.1
Host: chitragupta.example
```

Response:

```http
HTTP/1.1 405 Method Not Allowed
Allow: POST
Content-Type: application/json
Cache-Control: no-store

{ "code": "method_not_allowed", "message": "This route does not accept that method" }
```

### 6.3 Tool-level `forbidden` (authenticated token lacks required scope)

A `read`-only token calls a `documents:write` tool (for example `save_resume`, or the Phase 5 test-only write probe). HTTP returns `200 OK` with a JSON-RPC `CallToolResult`:

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "forbidden",
      "message": "This token does not have the required scope for this tool"
    }
  },
  "content": [
    {
      "type": "text",
      "text": "{\"error\":{\"code\":\"forbidden\",\"message\":\"This token does not have the required scope for this tool\"}}"
    }
  ]
}
```

Compare with section 6.1: an invalid or missing token never reaches MCP and fails with HTTP 401 `unauthorized`; a valid token calling a disallowed tool is intercepted before tool execution and returns `isError: true` with `code: "forbidden"`.

## 7. Rules for implementers

* Mount `/mcp` behind the shared Host, cross-origin, no-store and 1 MB body-limit middleware in `internal/transport/http`.
* Keep token digest lookup, expiry, revocation, disabled-user and role checks in `internal/app` (design §3.2); the MCP transport calls the app authentication use case and never touches SQLite directly.
* Enforce scopes in one central MCP interceptor covering `tools/list` and `tools/call` (and `prompts/list` / `prompts/get` in Phase 12) so no tool handler repeats scope checks.
* Map sentinel errors and coded `domain.Error` values through one shared MCP error helper that matches `errors.v1.md`.
* Never log raw Bearer tokens, cookies, request bodies or profile text.
* Run the Phase 5 compatibility probe (CHIT-22) before choosing or implementing the affected `outputSchema` and error-result behavior (design §16), and obtain maintainer reapproval before adopting either fallback in section 5.3.

## Approval

Approved together with `get_profile.v1.md` and the Phase 5 update to `errors.v1.md`. Phase 5 implementation (CHIT-21 onward) may begin. Any later change to this file (including adopting a compatibility fallback from section 5.3 after probing) needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved, by merging https://github.com/rnair86/chitragupta/pull/45 | 2026-12-12 |
| rnair86 (maintainer) | pending (Phase 7 `render_document` and additional content blocks, together with `render_document.v1.md`) | |
| rnair86 (maintainer) | approved (Phase 9 profile write tools, together with `profile-write.v1.md`) | 2026-12-22 |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 `save_cover_letter` and scoped MCP prompts) | |
