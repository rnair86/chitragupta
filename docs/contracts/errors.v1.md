# errors.v1

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §9.2 (contract rules), §10 (security) and §11.5 (limits). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** every `/api/v1` route (from Phase 3) and `/mcp` (from Phase 5).

## 1. Body

Every error carries one object. REST routes and pre-MCP HTTP rejections return it as the response body; MCP `tools/call` errors return it as `structuredContent.error` with `isError: true` and the same `{"error": ...}` object serialized as compact JSON in `content[0].text` (see `mcp-tools.md` section 5 for the `outputSchema` `oneOf` rule and the probe-gated compatibility fallback); from Phase 12, MCP `prompts/get` errors return a JSON-RPC error carrying `{ "error": <errors.v1 body> }` in `error.data` (`-32003` for `forbidden`, `-32602` for `invalid_input`; `save_cover_letter.v1.md` section 4.4), because `GetPromptResult` has no `isError` flag.

```json
{
  "code": "invalid_input",
  "message": "Some fields are not valid",
  "details": [{ "field": "username", "message": "Use 3 to 32 characters from a-z, 0-9, _ . -" }]
}
```

| Field | Type | Rule |
| --- | --- | --- |
| `code` | string | Required. One of the codes in section 2. Clients switch on this, never on `message`. |
| `message` | string | Required. Plain-language sentence for a person. It never contains tokens, cookies, passwords, profile text, job descriptions or Markdown bodies, and never the cause of an internal failure. |
| `details` | array of objects | Optional. **Omitted** when there is nothing to list; never `null` and never `[]`. When present it holds at least one object. |

Each `details` object may hold only these fields, and **a field with no value is omitted**:

| Field | Type | Meaning |
| --- | --- | --- |
| `index` | integer, 0-based | Position of the failing item in a list input such as a batch. Omitted for single-item input. **A real `0` is sent**: omission means "not a list input", never "first item". |
| `field` | string | Name of the input field at fault. A dotted path for nested fields (`links.url`). For a single-item input with nested lists (`save_resume`, Phase 6), the path carries zero-based bracketed positions, for example `content.sections[0].entries[1].highlight_ids[2]`, and `index` is omitted. |
| `message` | string | What is wrong with that field or item. |
| `retry_after_s` | integer, seconds | Used by `rate_limited` and `busy`. |
| `category` | string | Used by `render_failed`. Values are defined by `render_document.v1`. |

The body has no other fields. A response never sets `details` to an object, a string or a nested list.

## 2. Codes and HTTP statuses

| `code` | HTTP | Meaning | Extra headers | Details |
| --- | --- | --- | --- | --- |
| `invalid_input` | 400 | Malformed JSON, wrong type, missing or out-of-range field, failed rule. Also Huma's own 422 validation failures, which are remapped to 400. | | `field` and `message` when a field can be identified (omitted for malformed JSON); plus `index` for list input |
| `invalid_input` | 413 | Request body over the 1 MB cap. | | none |
| `unsupported_schema_version` | 400 | Phase 6 and later. | | `field`, `message` |
| `unsupported_field` | 400 | Phase 4 and later. A key outside an entry's field definition and outside `custom` (rest-routes section 4.3); from Phase 6 also a field for a phase not yet built. | | `field`, `message` |
| `unauthorized` | 401 | No valid credentials: missing, expired or revoked session, bad login; or on `/mcp`, missing, malformed, unknown, revoked or expired API token, cookie-only auth, disabled user or admin account. | | none |
| `forbidden` | 403 | Not allowed: a failed cross-origin check (made before credentials are checked), the `must_change_password` gate, or the wrong role; on `/mcp` `tools/call`, a registered tool outside the token's scopes (returned as an MCP tool error with `isError: true`, not HTTP 403); or from Phase 12 on `/mcp` `prompts/get`, a registered prompt outside the token's scopes (returned as JSON-RPC error `-32003` with `data.error`). | | see section 4 for the gate |
| `not_found` | 404 | Unknown ID, another user's ID, or an unmatched `/api/*` path. Unknown and foreign IDs are indistinguishable. | | none for REST. An MCP call that rejects bad IDs (design §9.2 rule 1) lists each one as `{ "field": "<input name>", "message": "<id> not found" }`, with `index` for list input, worded the same for unknown and foreign IDs |
| `method_not_allowed` | 405 | Known path, wrong method. | `Allow` | none |
| `conflict` | 409 | Version mismatch (`expected_version`), a stale restore preview, a browser save or preview whose newly added or refreshed profile source changed since displayed (`rest-routes.md` section 10.4), a live preview superseded by a newer request for the same `draft_id` (`rest-routes.md` section 11.1), a uniqueness clash such as a duplicate username, or a member header that does not match the session (section 5.16). | | `field` and `message` for each field or item at fault |
| `idempotency_key_reused` | 409 | Phase 6 and later (MCP `idempotency_key` and Phase 10 browser document `request_key`). Same key, different payload. | | none |
| `misdirected_request` | 421 | `Host` does not match `APP_BASE_URL` (except `/health` and `/ready`). | | none |
| `rate_limited` | 429 | A throttle refused the request. | `Retry-After` | `[{ "retry_after_s": N }]` |
| `busy` | 503 | Render queue or admission control is full. Phase 7 and later. | `Retry-After` | `[{ "retry_after_s": N }]` |
| `render_failed` | 500 | The renderer failed, or (Phase 11) an uncached export's frozen theme names an unavailable font. Phase 7 and later. | | `[{ "category": "..." }]` (plus server-written `"message"` naming the missing font for `missing_font`; never compiler stderr) |
| `internal_error` | 500 | Unexpected failure. Logged with the request ID; the cause is never returned. | | none |

Notes:

* `Retry-After` is whole seconds and equals `retry_after_s`.
* Sentinel mapping is fixed by design §9.2: `ErrNotFound` 404, `ErrConflict` 409, `ErrInvalidInput` 400, `ErrForbidden` 403, `ErrUnauthorized` 401. Every other code is a coded `domain.Error`.
* Every response carries `X-Request-ID`. For `internal_error` the client can quote it; the server logs the cause against it.
* Error responses are `application/json`. On `/mcp`, transport rejections (Host 421, cross-origin 403, non-`POST` 405 with `Allow: POST`, body cap 413, and bad/missing/revoked/expired/disabled/admin Bearer token 401) happen before MCP handling and return the plain HTTP error body. MCP has no tool-level `unauthorized` code. Scope denials and application failures inside `tools/call` return HTTP 200 with `isError: true`, `structuredContent.error` and a matching JSON text block (`mcp-tools.md` section 5). From Phase 12, scope denials and argument validation failures on `prompts/get` return HTTP 200 with a JSON-RPC error (`-32003` for `forbidden`, `-32602` for `invalid_input`) carrying `{ "error": <errors.v1 body> }` in `error.data` (`save_cover_letter.v1.md` section 4.4).

## 3. Rejection order

The first check that fails decides the response.

1. Host mismatch: 421 `misdirected_request`.
2. Cross-origin check (`net/http.CrossOriginProtection`, state-changing methods): 403 `forbidden`.
3. Authentication: 401 `unauthorized`.
4. Member check (`X-Chitragupta-Member`, `session` routes other than `GET /auth/me` and `POST /auth/logout`): 409 `conflict`.
5. `must_change_password` gate: 403 `forbidden`.
6. Role check: 403 `forbidden`.
7. Body size and validation. The shared body limiter rejects a declared `Content-Length` over 1 MB with 413 before any handler runs, so that case can precede authentication. A body that overflows while being read (no or wrong `Content-Length`) is detected at read time, after authentication. Then validation: 400.
8. Business rules: 404, 409, 429 and the rest.

Rejections in steps 1 to 6 are written by one shared helper. Huma's generated OpenAPI error schema and its own validation errors use the same body (`huma.NewError` is overridden once at setup).

On `/mcp`, the pre-MCP HTTP order is: Host (421), cross-origin on unsafe methods (403), declared `Content-Length` over 1 MB (413), method other than `POST` (405 with `Allow: POST`), Bearer token authentication (401), and streaming body overflow over 1 MB (413). The `must_change_password` gate does not apply to `/mcp`. Once inside `tools/call`, the scope interceptor runs before the tool handler and returns `isError: true` with `code: "forbidden"` for disallowed tools (`mcp-tools.md` sections 2 and 3).

Login throttling is the one business rule that runs before the password check: the IP bucket is checked first, then the username bucket, so a throttled request never reveals whether the password was right.

## 4. The `must_change_password` gate

A signed-in user whose `must_change_password` is true gets this response on every `/api/v1` route except `POST /auth/change-password`, `POST /auth/logout` and `GET /auth/me`:

```json
{
  "code": "forbidden",
  "message": "Change your password to continue",
  "details": [{ "field": "must_change_password", "message": "A new password is required" }]
}
```

The SPA recognizes the gate by `code: forbidden` plus `details[0].field == "must_change_password"` and sends the user to `/change-password`. No other 403 uses that field. The gate does not apply to `/mcp` tokens or to `/dl/` links.

## 5. Examples

Each example shows the status line, the headers that matter, and the body.

### 5.1 Success (for contrast): `GET /api/v1/auth/me`

```http
200 OK
Content-Type: application/json

{ "id": "01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60", "username": "demo", "role": "user", "must_change_password": false }
```

A success has no `code`, `message` or `details`.

### 5.2 Malformed JSON: `POST /api/v1/auth/login` with body `{"username":`

```http
400 Bad Request

{ "code": "invalid_input", "message": "The request body is not valid JSON" }
```

`details` is omitted because no single field is at fault.

### 5.3 Validation error on one field: `POST /api/v1/admin/users`

```http
400 Bad Request

{
  "code": "invalid_input",
  "message": "Some fields are not valid",
  "details": [{ "field": "username", "message": "Use 3 to 32 characters from a-z, 0-9, _ . -" }]
}
```

No `index` is sent because the input is a single item.

### 5.4 Validation error at index zero (list input, illustrative)

No Phase 3 route takes a list. This shape applies to any later route or MCP tool that takes a list (for example the Phase 9 batch upsert):

```http
400 Bad Request

{
  "code": "invalid_input",
  "message": "Some items are not valid",
  "details": [
    { "index": 0, "field": "entries.start_date", "message": "Use YYYY-MM or YYYY-MM-DD" },
    { "index": 2, "field": "entries.title", "message": "Required" }
  ]
}
```

`index: 0` is present. A client reads a missing `index` as "single-item input" and a present `0` as "the first item".

### 5.5 Authentication failure: `POST /api/v1/auth/login`

```http
401 Unauthorized

{ "code": "unauthorized", "message": "Username or password is not correct" }
```

The same body is returned for an unknown username, a wrong password and a disabled account, so the response reveals nothing about which usernames exist.

### 5.6 No session: `GET /api/v1/auth/me` without a cookie

```http
401 Unauthorized

{ "code": "unauthorized", "message": "Sign in to continue" }
```

### 5.7 Wrong role: a non-admin calls `GET /api/v1/admin/users`

```http
403 Forbidden

{ "code": "forbidden", "message": "You do not have access to this" }
```

### 5.8 Duplicate username: `POST /api/v1/admin/users`

```http
409 Conflict

{
  "code": "conflict",
  "message": "That username is already taken",
  "details": [{ "field": "username", "message": "Choose a different username" }]
}
```

Usernames are compared after the lowercase rule in section 2 of `rest-routes.md`, so `Demo` is rejected as invalid input and `demo` as a duplicate.

### 5.9 Throttled login: `POST /api/v1/auth/login`

```http
429 Too Many Requests
Retry-After: 42

{
  "code": "rate_limited",
  "message": "Too many sign-in attempts. Try again shortly",
  "details": [{ "retry_after_s": 42 }]
}
```

### 5.10 Unmatched path and wrong method

```http
404 Not Found

{ "code": "not_found", "message": "No such route" }
```

```http
405 Method Not Allowed
Allow: GET

{ "code": "method_not_allowed", "message": "This route does not accept that method" }
```

### 5.11 Host mismatch

```http
421 Misdirected Request

{ "code": "misdirected_request", "message": "Host does not match this server" }
```

### 5.12 Oversized body

```http
413 Content Too Large

{ "code": "invalid_input", "message": "The request body is larger than 1 MB" }
```

### 5.13 MCP HTTP 401 rejection (before MCP handling)

Missing, invalid, cookie-only, revoked, expired, disabled-user or admin credentials on `POST /mcp` fail at the HTTP layer before MCP runs:

```http
401 Unauthorized
Content-Type: application/json
Cache-Control: no-store

{ "code": "unauthorized", "message": "Valid API token required" }
```

### 5.14 MCP tool-level `forbidden` (disallowed scope on `tools/call`)

An authenticated token invoking a registered tool outside its scopes is intercepted before tool execution and gets an MCP tool error (HTTP `200 OK`):

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "forbidden",
      "message": "This token does not have the required scope for this tool"
    }
  },
  "content": [{ "type": "text", "text": "{\"error\":{\"code\":\"forbidden\",\"message\":\"This token does not have the required scope for this tool\"}}" }]
}
```

### 5.15 MCP tool-level `conflict` (same object with details)

```json
{
  "isError": true,
  "structuredContent": {
    "error": {
      "code": "conflict",
      "message": "This entry changed elsewhere",
      "details": [{ "field": "expected_version", "message": "Current version is 7" }]
    }
  },
  "content": [{ "type": "text", "text": "{\"error\":{\"code\":\"conflict\",\"message\":\"This entry changed elsewhere\",\"details\":[{\"field\":\"expected_version\",\"message\":\"Current version is 7\"}]}}" }]
}
```

### 5.16 Member mismatch: any `session` route with a missing or different `X-Chitragupta-Member`

```http
409 Conflict
Content-Type: application/json
Cache-Control: no-store

{
  "code": "conflict",
  "message": "The active account could not be confirmed. Reload and try again.",
  "details": [{ "field": "member", "message": "request member does not match the signed-in session" }]
}
```

The SPA recognizes this refusal by `code: conflict` plus `details[0].field == "member"`. No other 409 uses that field. It is checked before the gate and the role, so a gated user or an `admin` with a wrong header gets this response rather than 403; with no valid session the response is 401.

## 6. Rules for implementers

* Build `details` from `domain.Detail`. Numbers are pointers so a real `0` survives `omitempty`.
* Never put a secret, profile text or job-description text in `message` or `details`.
* Add a code only by changing this file and design §9.2 together.
* Regenerate `openapi.json` and the TypeScript client in the same change as any DTO or handler change.

## Approval

Phase 3 baseline approved together with `rest-routes.md`. Phase 5 MCP extension approved together with `mcp-tools.md` and `get_profile.v1.md`; Phase 5 implementation (CHIT-21 onward) may begin. Any later change to this file needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved (Phase 3 baseline), by merging https://github.com/rnair86/chitragupta/pull/26 | 2026-12-10 |
| rnair86 (maintainer) | approved (Phase 5 MCP extension), by merging https://github.com/rnair86/chitragupta/pull/45 | 2026-12-12 |
| rnair86 (maintainer) | pending (Phase 8 member check and rejection order) | |
| rnair86 (maintainer) | approved (Phase 10 browser source conflict and retry-key reuse wording) | 2026-12-24 |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-71 contract PR (Phase 11 superseded preview conflict wording) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 `prompts/get` JSON-RPC `-32003` / `-32602` `data.error` envelope) | |
