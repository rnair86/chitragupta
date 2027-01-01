# render_document.v1

* **Status:** Proposed, awaiting maintainer approval (see Approval).
* **Binding source:** `docs/system_design.md` §7.3 (rendering sandbox, failure categories, admission control), §7.4 (stored PDFs and signed links), §9.1–§9.3 (scopes, contract rules, contract files), §10 (security, signing key), §11.5 (limits), §11.6 (user lifecycle) and §16 (open probes). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** MCP `tools/call` for `render_document`, REST `POST /api/v1/documents/{document_id}/export`, and `GET /dl/<payload>.<signature>` (`rest-routes.md` section 7), from Phase 7 on.
* **Related contracts:** `save_resume.v1.md` (saved documents and revisions), `mcp-tools.md` (MCP transport, scopes, output-schema envelope), `errors.v1.md` (error body, HTTP status mapping), `rest-routes.md` (REST conventions and Phase 7 routes).
* **Out of scope:** HTTP/MCP handlers, artifact persistence, Typst sandbox implementation and browser verification (implemented in subsequent Phase 7 tickets).

`render_document` and `POST /api/v1/documents/{document_id}/export` share one export pipeline: both render a saved revision (default: latest) into a **stored artifact** in `document_artifacts` and return a time-limited **signed link** served at `GET /dl/<payload>.<signature>`. Neither endpoint saves a draft; only a dirty browser editor (Phase 10) saves a revision before calling export.

## 1. Shared export pipeline

Both MCP `render_document` and REST `POST /api/v1/documents/{document_id}/export` run the same use case in `internal/app`. The **first failing step** decides the response.

| Step | Check | On failure |
| --- | --- | --- |
| 1 | Transport checks (MCP: Host, cross-origin, body cap, `POST`, Bearer auth, `read` scope; REST: Host, cross-origin, session auth, `must_change_password` gate, `user` role, body cap, then request JSON validation per `errors.v1.md` section 3) | See `mcp-tools.md` section 2–3 or `rest-routes.md` section 1 |
| 2 | Per-user `RENDER_RATE` limiter (default 30/min, shared by MCP and REST; every call reaching this step consumes one token, including stored-artifact hits and `404`/`503`/`500` outcomes; REST requests rejected at step 1 do not) | `rate_limited` with `[{ "retry_after_s": N }]` (REST 429 + `Retry-After`) |
| 3 | MCP input validation (unknown keys, `document_id` UUID format, `version >= 1`, `include_file` boolean; REST body validation already ran in step 1, and a malformed REST `{document_id}` path resolves to `not_found` in step 4) | `invalid_input` with `field` and `message`, first failure only |
| 4 | Document and revision lookup in one read snapshot, scoped to the authenticated `user_id`; omitted `version` resolves to the document's latest saved revision | `not_found` (REST 404, no `details`; MCP lists the failing `document_id` or `version`) |
| 5 | **Stored artifact** lookup in `document_artifacts` for `(document_revision_id, "pdf")` on a reader connection | **Hit:** skip steps 5a–7 and proceed to step 8 without entering the render queue or acquiring a worker |
| 5a | **Font availability check (Phase 11):** verify the revision's frozen `theme_snapshot_json` `fonts.body` and `fonts.heading` exist in the server's discovered font list (`BUNDLED_FONTS_DIR` + `CUSTOM_FONTS_DIR`) before entering the render queue | `render_failed` with `[{ "category": "missing_font", "message": "font family \"<name>\" is not available" }]` (REST 500) |
| 6 | Render admission control: bounded queue `RENDER_QUEUE` (default 8), exports prioritized over previews, worker pool `RENDER_WORKERS` (default 2) | Queue full: `busy` with `[{ "retry_after_s": N }]` (REST 503 + `Retry-After`) |
| 7 | Compile via `chitragupta sandbox-exec` with `--creation-timestamp <revision.created_at unix seconds>` and persist into `document_artifacts` via insert-or-ignore followed by re-read | Known render failure: `render_failed` with `[{ "category": "<category>" }]` (REST 500); any other unexpected exit or signal: `internal_error` (REST 500) |
| 8 | Mint **signed link** valid for `LINK_TTL` (default `15m`) and return response | `internal_error` (REST 500) |

* **Deterministic bytes:** `--creation-timestamp` uses the revision's `created_at` in whole Unix seconds, so re-rendering the same revision on the same toolchain produces byte-identical PDFs.
* **Concurrent first exports:** two simultaneous misses for the same revision may both compile; insert-or-ignore followed by re-read guarantees both callers receive the exact same stored bytes, `size_bytes` and `sha256`.
* **No draft saving:** `render_document` renders only a previously saved revision.

## 2. MCP tool: `render_document`

### 2.1 Identity and scope

| Property | Value |
| --- | --- |
| Tool name | `render_document` |
| Required scope | `read` (also satisfied by `documents:write` and `profile:write`, which imply `read`) |
| Side effects | May store a compiled PDF in `document_artifacts` on first render of a revision; never modifies documents or revisions |
| Rate limit | `RENDER_RATE` per user (shared with REST export) |
| Idempotency | None (`idempotency_key` is not accepted); repeated calls reuse the stored artifact and issue a fresh signed link |

### 2.2 Input schema

Registered with the low-level `Server.AddTool` so invalid arguments return a tool error (`isError: true`, `code: "invalid_input"`) rather than an SDK protocol error (`save_resume.v1.md` section 2.8). Unknown keys fail with `invalid_input` ("Unknown field").

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["document_id"],
  "properties": {
    "document_id": {
      "type": "string",
      "pattern": "^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$",
      "description": "UUID of the saved document to render."
    },
    "version": {
      "type": "integer",
      "minimum": 1,
      "description": "Saved revision version to render. Omit to render the latest saved revision."
    },
    "include_file": {
      "type": "boolean",
      "default": false,
      "description": "When true, also return the PDF bytes as an MCP embedded resource."
    }
  }
}
```

| Field | Type | Default | Rules |
| --- | --- | --- | --- |
| `document_id` | UUID string, required | none | Must name a document owned by the authenticated member. Unknown or foreign ID fails with `not_found` on `field: "document_id"`, message `"<id> not found"`. |
| `version` | integer >= 1, optional | latest saved revision | Omitted selects the document's latest saved revision. A version the document does not have fails with `not_found` on `field: "version"`, message `"version N not found"`. Non-integer or `< 1` fails with `invalid_input` on `field: "version"`. |
| `include_file` | boolean, optional | `false` | When `true`, appends an MCP embedded resource (section 2.3) alongside the JSON text block. Wrong type fails with `invalid_input` on `field: "include_file"`. |

### 2.3 Output schema and `content` blocks

`outputSchema` uses the root `type: "object"` + `oneOf` envelope separating the success object below from the common error object (`mcp-tools.md` section 5.2).

Success `structuredContent` (`additionalProperties: false`, all fields required):

| Key | Type | Meaning |
| --- | --- | --- |
| `document_id` | UUID string | Rendered document ID. |
| `version` | integer >= 1 | Resolved saved revision version (always populated, including when `version` was omitted in input). |
| `format` | `"pdf"` | Rendered artifact format (`"pdf"` in 1.0). |
| `download_url` | string | Absolute signed link: `<APP_BASE_URL>/dl/<payload>.<signature>`. |
| `expires_at` | RFC 3339 UTC string | Exact link expiry instant matching `exp` in the signed payload. |
| `size_bytes` | integer >= 1 | Byte length of the stored PDF artifact. |
| `sha256` | string (64 lowercase hex) | SHA-256 hex digest of the stored PDF bytes. |
| `filename` | string | Server-sanitized ASCII filename matching the download `Content-Disposition` header (section 5.2). |

`content` array on success:

1. `content[0]` (always present): `{ "type": "text", "text": "<compact JSON of structuredContent>" }`.
2. `content[1]` (present **only** when `include_file: true`): MCP `EmbeddedResource`:
   ```json
   {
     "type": "resource",
     "resource": {
       "uri": "chitragupta://documents/<document_id>/versions/<version>.pdf",
       "mimeType": "application/pdf",
       "blob": "<standard base64 of the stored PDF bytes>"
     }
   }
   ```

* **`include_file` size probe (design §16):** Phase 7 verifies whether inline `blob` sizes are acceptable in common MCP clients. Keeping `include_file` default `false` ensures agents receive the lightweight signed link unless they explicitly request inline bytes.

## 3. REST export: `POST /api/v1/documents/{document_id}/export`

Full route table and auth conventions live in `rest-routes.md` section 7. Summary of the contract shape:

* **Auth:** `session`, role `user`, subject to the `must_change_password` gate and `CrossOriginProtection`.
* **Request body:** optional JSON object `{ "version"?: <integer >= 1> }`. An empty body, `{}` or omitted `version` exports the latest saved revision. Unknown keys fail with 400 `invalid_input`.
* **Success (`200 OK`, `Cache-Control: no-store`):**
  ```json
  {
    "download_url": "<APP_BASE_URL>/dl/<payload>.<signature>",
    "expires_at": "<RFC 3339 UTC>"
  }
  ```
* The browser navigates directly to `download_url`; the export button disables itself while the request is in flight (design §7.4).

## 4. Signed download link: `GET /dl/<payload>.<signature>`

Mounted for the entire `/dl/` prefix **outside `/api/v1`**. Every path under `/dl/` — including `/dl/` and multi-segment paths such as `/dl/a/b` — is handled here and never falls through to the SPA; non-matching shapes return the same **uniform 404** (section 4.2). The signature is the credential: the handler ignores any session cookie and bypasses the `must_change_password` gate.

### 4.1 Token structure

The `{token}` path segment is `<payload>.<signature>`: two non-empty segments joined by a single ASCII `.`.

* **`<payload>`:** unpadded base64url (`base64.RawURLEncoding`, RFC 4648 §5; alphabet `A-Z a-z 0-9 - _`, no `=`) of compact UTF-8 JSON with these exact five fields:

| Field | Type | Meaning |
| --- | --- | --- |
| `u` | UUID string | Owning user's stored lowercase `user_id`. |
| `d` | UUID string | Document's stored lowercase `document_id`. |
| `v` | integer >= 1 | Saved revision version. |
| `f` | string | Artifact format; `"pdf"` in 1.0. |
| `exp` | integer | Expiry as Unix timestamp in whole UTC seconds. Computed at signing time as `now.Truncate(time.Second).Add(LINK_TTL).Unix()`; `expires_at` in export responses formats this exact instant as RFC 3339 UTC. |

* **`<signature>`:** unpadded base64url (`base64.RawURLEncoding`, 43 characters for 32 raw bytes) of `HMAC-SHA256(signing_key, []byte("<payload>"))`, computed over the exact ASCII bytes of the `<payload>` segment (excluding the `.`).
* **`signing_key`:** 32 random bytes from `crypto/rand`, stored in SQLite. Rotating it via `chitragupta admin rotate-signing-key` takes effect at next server start and immediately invalidates all outstanding links (design §10).

### 4.2 Verification order and **uniform 404**

1. **Host check:** `Host` must match `APP_BASE_URL`; mismatch returns `421 misdirected_request`.
2. **Method check:** `GET` only; any other method returns `405 method_not_allowed` with `Allow: GET`.
3. **Token framing:** split on `.`; require exactly two non-empty segments, both valid unpadded base64url (`RawURLEncoding`), and decoded signature length of exactly 32 bytes.
4. **Signature check (before JSON decode or DB access):** compute `HMAC-SHA256(signing_key, payloadSegment)` and compare with the decoded signature using constant-time `hmac.Equal`.
5. **Payload decode:** decode `<payload>` JSON strictly (reject unknown fields, missing fields, wrong types, non-UUID `u` or `d`, `v < 1`, or `f != "pdf"`).
6. **Expiry check:** valid while `now.Unix() < exp`; expired when `now.Unix() >= exp`.
7. **Live database checks (read-only; never renders):**
   * User `u` exists, is not deleted, and is enabled (`disabled_at IS NULL`).
   * Document `d` exists and is currently owned by user `u` (`documents.user_id == u`), catching discontinued ownership and deleted documents.
   * Revision `(d, v)` exists and has a stored artifact in `document_artifacts` for format `f`.

**Uniform 404 rule:** Every failure in steps 3 through 7 (malformed token, padded or invalid base64url, bad signature, rotated key, malformed JSON, unsupported format, expired `exp`, disabled or deleted user, discontinued ownership / owner mismatch, missing document, missing revision, or missing stored artifact) returns the exact same `404 Not Found` response so the server never reveals whether a user, document, revision or link exists:

```http
HTTP/1.1 404 Not Found
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
X-Request-ID: <request_id>

{"code":"not_found","message":"Download link is not valid"}
```

## 5. PDF download headers and CSP probe

### 5.1 Response headers (`200 OK`)

Every successful `GET /dl/<payload>.<signature>` response sends stored PDF bytes with these exact headers:

| Header | Value |
| --- | --- |
| `Content-Type` | `application/pdf` |
| `Content-Length` | Exact byte length of the stored PDF |
| `Content-Disposition` | `inline; filename="<safe-name>.pdf"` (no `filename*` parameter) |
| `X-Content-Type-Options` | `nosniff` |
| `Content-Security-Policy` | `default-src 'none'; frame-ancestors 'none'` (initial; see section 5.3) |
| `Cache-Control` | `private, no-store` |
| `Referrer-Policy` | `no-referrer` |
| `X-Request-ID` | Request ID |

### 5.2 Server-built filename

Built on the server from the **frozen `title` of revision `(d, v)`** (`resume-content.v1.md` section 1, `cover-letter-content.v1.md` section 1, design §7.4), so later edits to the document's head title never alter an older revision's download filename:

1. Replace runs of ASCII whitespace with `-`.
2. Keep only ASCII letters (`A-Z`, `a-z`), digits (`0-9`), `-` and `_`; drop all other characters.
3. Collapse consecutive `-` into a single `-` and trim leading and trailing `-` and `_`.
4. Truncate to at most 80 characters and trim any trailing `-` or `_`.
5. If empty, use `cover-letter` for `kind: "cover_letter"` (Phase 12) and `resume` for `kind: "resume"`; append `.pdf`.

Example: `"Acme Corp - Senior Data Engineer"` becomes `Acme-Corp-Senior-Data-Engineer.pdf`; `"   / !? "` becomes `resume.pdf` for a resume or `cover-letter.pdf` for a cover letter.

### 5.3 Download CSP compatibility probe and fallback (design §16)

* **Initial CSP:** `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`.
* **Planned Phase 7 probe:** manually verify that built-in PDF viewers in desktop Chrome, desktop Firefox and iOS Safari display an inline PDF served with that header over plain HTTP.
* **Documented fallback (probe-gated):** if a target browser's built-in PDF viewer refuses to render inline under `default-src 'none'`, relax the download CSP to `frame-ancestors 'none'` only.
* **Approval gate:** do not adopt the fallback silently. Record the manual probe outcome in `docs/system_design.md` §7.4, remove the open row from §16, update this file if the fallback is needed, and obtain maintainer approval.

## 6. Shared errors and `render_failed` categories

All failures follow `errors.v1.md`. MCP returns HTTP `200 OK` with `isError: true`, `structuredContent.error` and matching `content[0].text`; REST returns the HTTP status below.

| `code` | REST HTTP | When | Extra headers (REST) | `details` |
| --- | --- | --- | --- | --- |
| `invalid_input` | 400 | Malformed JSON, unknown field, invalid UUID, `version < 1`, non-boolean `include_file` | | `[{ "field", "message" }]`, first failure only (omitted for malformed JSON) |
| `unauthorized` | 401 | Missing or invalid session (REST) or Bearer token (pre-MCP HTTP) | | none |
| `forbidden` | 403 / MCP tool | Cross-origin failure, `must_change_password` gate, or `admin` role (REST); token lacks `read` scope (MCP) | | `[{ "field": "must_change_password", "message": "..." }]` for gate only; otherwise none |
| `not_found` | 404 | Unknown or foreign document, missing version (export), or any rejected `/dl/` link | | none for REST and `/dl/`; MCP lists `[{ "field": "document_id", "message": "<id> not found" }]` or `[{ "field": "version", "message": "version N not found" }]` |
| `method_not_allowed` | 405 | Wrong HTTP method on export or `/dl/` | `Allow` | none |
| `misdirected_request` | 421 | `Host` does not match `APP_BASE_URL` | | none |
| `rate_limited` | 429 | Per-user `RENDER_RATE` exceeded | `Retry-After` | `[{ "retry_after_s": N }]` |
| `busy` | 503 | `RENDER_QUEUE` is full, or on `/dl/` every one of the 8 download slots is taken (a verified link only) | `Retry-After` | `[{ "retry_after_s": N }]` |
| `render_failed` | 500 | Typst render failed in `sandbox-exec`, or (Phase 11) frozen theme names a missing font | | `[{ "category": "<category>" }]` (plus `"message"` naming the font for `missing_font`) |
| `internal_error` | 500 | Unexpected server or storage failure | | none |

### `render_failed` categories (`errors.v1.md` section 1)

`details` carries one object `{ "category": "<category>" }` (plus `"message"` naming the unavailable font family for `missing_font`). Neither `message` nor `details` ever exposes raw Typst stderr, file paths, profile text or job descriptions. Any compile failure that matches none of these categories (such as an unexpected exit status or signal) maps to `internal_error` (REST 500, no `details`, logged against `X-Request-ID`).

| `category` | Cause (design §7.3) |
| --- | --- |
| `timeout` | Render exceeded `RENDER_TIMEOUT` or hit `RLIMIT_CPU`. |
| `memory_limit` | Allocation failure under `RENDER_MEM_MB` (`setrlimit`). |
| `template_error` | Typst exited with status 1 with template or data diagnostics. |
| `missing_binary` | Typst binary missing (`sandbox-exec` exited 127). |
| `output_too_large` | `SIGXFSZ`, a compiled PDF over 20 MB, or (Phase 11) a multi-page SVG preview whose raw page files sum to over 20 MB (checked before reading into memory). |
| `missing_font` | Phase 11: an uncached PDF export's frozen `theme_snapshot_json` names a font family not present on the current font path (`BUNDLED_FONTS_DIR` + `CUSTOM_FONTS_DIR`), checked before invoking Typst so a wrong-font PDF is never stored. `details[0].message` names the missing font (`font family "<name>" is not available`). |

## 7. Examples

All examples use the fictional member `01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60` and document `01960a40-2000-7000-8000-000000000801` (`"Acme Corp - Senior Data Engineer"`, latest saved revision `2`) from `save_resume.v1.md`. `size_bytes` and `sha256` values are illustrative. The illustrative signature below was computed with a 32-byte all-zero key over the exact `<payload>` segment; production uses the database-stored random `signing_key`.

### 7.1 MCP `render_document` (default latest revision, `include_file` omitted)

Input:

```json
{
  "document_id": "01960a40-2000-7000-8000-000000000801"
}
```

Result (`isError` omitted / `false`):

```json
{
  "structuredContent": {
    "document_id": "01960a40-2000-7000-8000-000000000801",
    "version": 2,
    "format": "pdf",
    "download_url": "http://chitragupta.example/dl/eyJ1IjoiMDE5NjBhM2UtN2MxYi03ZDJhLThmNGUtM2I5YzVhMWQyZTYwIiwiZCI6IjAxOTYwYTQwLTIwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDgwMSIsInYiOjIsImYiOiJwZGYiLCJleHAiOjE3OTcxNzQ5MDB9.0uXhQc5ox9lqiuL-Txnivd0PsVMdNcJhHDwUwsnxif0",
    "expires_at": "2026-12-13T15:15:00Z",
    "size_bytes": 48219,
    "sha256": "4f8b2c1a9e7d6f50321456789abcdef0123456789abcdef0123456789abcdef0",
    "filename": "Acme-Corp-Senior-Data-Engineer.pdf"
  },
  "content": [
    {
      "type": "text",
      "text": "{\"document_id\":\"01960a40-2000-7000-8000-000000000801\",\"version\":2,\"format\":\"pdf\",\"download_url\":\"http://chitragupta.example/dl/eyJ1IjoiMDE5NjBhM2UtN2MxYi03ZDJhLThmNGUtM2I5YzVhMWQyZTYwIiwiZCI6IjAxOTYwYTQwLTIwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDgwMSIsInYiOjIsImYiOiJwZGYiLCJleHAiOjE3OTcxNzQ5MDB9.0uXhQc5ox9lqiuL-Txnivd0PsVMdNcJhHDwUwsnxif0\",\"expires_at\":\"2026-12-13T15:15:00Z\",\"size_bytes\":48219,\"sha256\":\"4f8b2c1a9e7d6f50321456789abcdef0123456789abcdef0123456789abcdef0\",\"filename\":\"Acme-Corp-Senior-Data-Engineer.pdf\"}"
    }
  ]
}
```

### 7.2 MCP `render_document` (explicit revision with `include_file: true`)

Input:

```json
{
  "document_id": "01960a40-2000-7000-8000-000000000801",
  "version": 1,
  "include_file": true
}
```

Result (`structuredContent` reports `"version": 1` and a link signed for `v: 1`; `content` includes both the JSON text block and the embedded PDF resource):

```json
{
  "structuredContent": {
    "document_id": "01960a40-2000-7000-8000-000000000801",
    "version": 1,
    "format": "pdf",
    "download_url": "http://chitragupta.example/dl/<payload-for-v1>.<signature>",
    "expires_at": "2026-12-13T15:15:00Z",
    "size_bytes": 46104,
    "sha256": "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
    "filename": "Acme-Corp-Senior-Data-Engineer.pdf"
  },
  "content": [
    {
      "type": "text",
      "text": "{\"document_id\":\"01960a40-2000-7000-8000-000000000801\",\"version\":1,\"format\":\"pdf\",\"download_url\":\"http://chitragupta.example/dl/<payload-for-v1>.<signature>\",\"expires_at\":\"2026-12-13T15:15:00Z\",\"size_bytes\":46104,\"sha256\":\"2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae\",\"filename\":\"Acme-Corp-Senior-Data-Engineer.pdf\"}"
    },
    {
      "type": "resource",
      "resource": {
        "uri": "chitragupta://documents/01960a40-2000-7000-8000-000000000801/versions/1.pdf",
        "mimeType": "application/pdf",
        "blob": "<standard base64 of the 46104 PDF bytes>"
      }
    }
  ]
}
```

### 7.3 MCP `render_document` errors

Unknown or foreign document (`isError: true`, HTTP `200 OK`):

```json
{
  "error": {
    "code": "not_found",
    "message": "Document not found",
    "details": [{ "field": "document_id", "message": "01960a40-2000-7000-8000-000000000999 not found" }]
  }
}
```

Render failure (`isError: true`, HTTP `200 OK`):

```json
{
  "error": {
    "code": "render_failed",
    "message": "The document could not be rendered",
    "details": [{ "category": "timeout" }]
  }
}
```

Queue full (`isError: true`, HTTP `200 OK`):

```json
{
  "error": {
    "code": "busy",
    "message": "Renderer is busy. Try again shortly",
    "details": [{ "retry_after_s": 5 }]
  }
}
```

### 7.4 REST `POST /api/v1/documents/{document_id}/export`

Request (omitted `version` exports latest saved revision `2`; send `{"version": 1}` to export revision `1`):

```http
POST /api/v1/documents/01960a40-2000-7000-8000-000000000801/export HTTP/1.1
Host: chitragupta.example
Content-Type: application/json
Cookie: chitragupta_session=...

{}
```

Success response:

```http
HTTP/1.1 200 OK
Content-Type: application/json
Cache-Control: no-store
X-Request-ID: 01960a40-4000-7000-8000-000000000001

{
  "download_url": "http://chitragupta.example/dl/eyJ1IjoiMDE5NjBhM2UtN2MxYi03ZDJhLThmNGUtM2I5YzVhMWQyZTYwIiwiZCI6IjAxOTYwYTQwLTIwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDgwMSIsInYiOjIsImYiOiJwZGYiLCJleHAiOjE3OTcxNzQ5MDB9.0uXhQc5ox9lqiuL-Txnivd0PsVMdNcJhHDwUwsnxif0",
  "expires_at": "2026-12-13T15:15:00Z"
}
```

Rate-limited response:

```http
HTTP/1.1 429 Too Many Requests
Content-Type: application/json
Cache-Control: no-store
Retry-After: 12
X-Request-ID: 01960a40-4000-7000-8000-000000000004

{
  "code": "rate_limited",
  "message": "Too many export requests. Try again shortly",
  "details": [{ "retry_after_s": 12 }]
}
```

### 7.5 Signed download: `GET /dl/<payload>.<signature>`

Decoded `<payload>` JSON for the link above:

```json
{"u":"01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60","d":"01960a40-2000-7000-8000-000000000801","v":2,"f":"pdf","exp":1797174900}
```

Valid request (no cookie needed):

```http
GET /dl/eyJ1IjoiMDE5NjBhM2UtN2MxYi03ZDJhLThmNGUtM2I5YzVhMWQyZTYwIiwiZCI6IjAxOTYwYTQwLTIwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDgwMSIsInYiOjIsImYiOiJwZGYiLCJleHAiOjE3OTcxNzQ5MDB9.0uXhQc5ox9lqiuL-Txnivd0PsVMdNcJhHDwUwsnxif0 HTTP/1.1
Host: chitragupta.example
```

Success response:

```http
HTTP/1.1 200 OK
Content-Type: application/pdf
Content-Length: 48219
Content-Disposition: inline; filename="Acme-Corp-Senior-Data-Engineer.pdf"
X-Content-Type-Options: nosniff
Content-Security-Policy: default-src 'none'; frame-ancestors 'none'
Cache-Control: private, no-store
Referrer-Policy: no-referrer
X-Request-ID: 01960a40-4000-7000-8000-000000000002

<48219 bytes of PDF>
```

Rejected link (expired `exp`, tampered signature, malformed token, disabled user, discontinued ownership or missing artifact):

```http
HTTP/1.1 404 Not Found
Content-Type: application/json
Cache-Control: no-store
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
X-Request-ID: 01960a40-4000-7000-8000-000000000003

{"code":"not_found","message":"Download link is not valid"}
```

## 8. Rules for implementers

* Keep export orchestration, rate limiting, admission control, link signing and link verification in `internal/app` and `internal/domain`; transports decode, call the use case and write headers/bodies without touching SQLite.
* Check `RENDER_RATE` before looking up a stored artifact; on a stored-artifact hit, return without touching the render queue or worker pool.
* Run every Typst compile through `chitragupta sandbox-exec` with `--creation-timestamp <revision.created_at unix seconds>`; never invoke `typst` directly from application or adapter code.
* Verify the HMAC-SHA256 signature with `hmac.Equal` before decoding `<payload>` JSON or querying SQLite.
* Return the exact uniform `404 not_found` response for every rejected `/dl/` link; never log the signed token, `signing_key`, cookies, or PDF/profile content.
* Extend the `DeleteUser` hard-delete contract test for `document_artifacts` when adding its migration (design §11.6).
* Regenerate `openapi.json` and the TypeScript client in the same change as the Phase 7 REST export handler.
* Complete the Phase 7 browser CSP probe and `include_file` client size check in design §16 before marking Phase 7 done.

## Approval

Proposed together with the Phase 7 updates to `rest-routes.md`, `mcp-tools.md` and `docs/system_design.md`. Phase 7 implementation (CHIT-28 onward) may begin once the maintainer approves by merging the pull request that adds this file. Any later change (including adopting the download CSP fallback in section 5.3 after probing) needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-71 contract PR (Phase 11 `missing_font` category and SVG `output_too_large` wording) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 `cover-letter.pdf` fallback filename for `kind: "cover_letter"`) | |
