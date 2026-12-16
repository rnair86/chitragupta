# rest-routes

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §4 (core rules), §9.2 and §9.3 (contract rules and files), §10 (security), §11.5 (limits) and §11.6 (user lifecycle). If this file and the design disagree, the design wins and this file is corrected.
* **Errors:** every failure uses the body in `errors.v1.md`. This file says which status and code a route returns; that file defines the shape.
* **Scope:** Phase 3, Phase 4, Phase 5, Phase 6 and Phase 7 routes are binding detail. Later routes are listed by phase for planning only; the contract that introduces each phase fixes its paths and DTOs.

## 1. Conventions

* All routes are under `/api/v1` unless the table says otherwise. JSON in and out (`Content-Type: application/json`), UTF-8.
* **Auth modes**

| Mode | Meaning |
| --- | --- |
| `none` | No credentials. |
| `session` | A valid session cookie from `POST /auth/login`. The cookie is `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when `COOKIE_SECURE` is true, lifetime `SESSION_TTL`. Session cookies are never accepted on `/mcp`. |
| `session`, role `admin` | As `session`, and the user's role is `admin`. |
| `session`, role `user` | As `session`, and the user's role is `user`. The admin gets 403 on these routes (design §4 rule 2). |
| `bearer` | API token on `/mcp` only. |
| `signed` | Signed link; the signature is the credential. |

* **Gate:** while the user's `must_change_password` is true, every `session` route returns the 403 in `errors.v1.md` section 4, except `POST /auth/change-password`, `POST /auth/logout` and `GET /auth/me`. `POST /auth/login` is `none` and is never gated: it ignores any session cookie the request carries, gated or not.
* **Roles:** a `session` route with no role named is open to both `admin` and `user`. `none` routes have no role.
* **Cross-origin:** every state-changing route (`POST`, `PUT`, `PATCH`, `DELETE`) is wrapped by `net/http.CrossOriginProtection`; a failure is 403 `forbidden`. Requests with neither `Origin` nor `Sec-Fetch-Site` are allowed.
* **Host:** `Host` must match `APP_BASE_URL` on every route here; a mismatch is 421 `misdirected_request`.
* **Order of rejection:** Host, cross-origin, authentication, gate, role, body and validation, business rules (`errors.v1.md` section 3).
* **Caching:** responses carry `Cache-Control: no-store`. Responses that contain a credential (login, create user) are never cached or logged.
* **Unmatched paths:** an unmatched `/api/*` path is 404 `not_found`; a known path with the wrong method is 405 `method_not_allowed` with `Allow`.
* **IDs** are UUIDv7 strings. **Timestamps** are RFC 3339 UTC strings.

## 2. Input rules

* **Username:** `[a-z0-9_.-]{3,32}`. Uppercase is not folded; it is rejected as 400 `invalid_input` on `field: username`.
* **Password:** at least 12 characters. No other composition rule. Passwords are never trimmed.
* **Body limit:** 1 MB across `/api/v1` and `/mcp` (413 `invalid_input`).
* **Unknown JSON fields** in a request body are rejected as 400 `invalid_input` with `field` set to the unknown name.

## 3. Phase 3 routes

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `POST /auth/login` | `none` | none | n/a (never gated) | 200 | 400, 401, 429 |
| `POST /auth/logout` | `session` | admin or user | yes | 204 | 401 |
| `GET /auth/me` | `session` | admin or user | yes | 200 | 401 |
| `POST /auth/change-password` | `session` | admin or user | yes | 204 | 400, 401 |
| `GET /admin/users` | `session` | admin | no | 200 | 401, 403 |
| `POST /admin/users` | `session` | admin | no | 201 | 400, 401, 403, 409 |

Every route can also return 413, 421, 500 and, for state-changing routes, a cross-origin 403.

### 3.1 `POST /auth/login`

Request:

```json
{ "username": "demo", "password": "correct horse battery" }
```

* Both fields are required strings. A missing field or a bad `username` pattern is 400 `invalid_input`; a short password is **not** rejected on login (the length rule applies only when a password is set), so a wrong password of any length is 401.
* Order: throttle first (IP bucket, then username bucket, `LOGIN_RATE`), then credential check. A throttled request is 429 `rate_limited` with `Retry-After`; it never reveals whether the password was right.
* Unknown username, wrong password and disabled account all return the same 401 `unauthorized` body.
* On success the server sets the session cookie, revokes nothing, and returns 200:

```json
{ "id": "01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60", "username": "demo", "role": "user", "must_change_password": false }
```

* A user who is already signed in may log in again; the new session is added and the old one is left alone.

### 3.2 `POST /auth/logout`

* Empty body. Revokes the current session only, expires the cookie, returns 204 with no body.
* No valid session is 401 `unauthorized`; the SPA treats that as already signed out.

### 3.3 `GET /auth/me`

* Returns 200 with the same object as login success. This is how the SPA learns `role` and `must_change_password` after a reload, and it works while the gate is on.
* No valid session is 401 `unauthorized`.

### 3.4 `POST /auth/change-password`

Request:

```json
{ "current_password": "the-temporary-password", "new_password": "a new password of 12+" }
```

* Both fields are required. Failures are 400 `invalid_input`:
  * `new_password` shorter than 12 characters: `field: new_password`.
  * `new_password` equal to `current_password`: `field: new_password`.
  * `current_password` wrong: `field: current_password`. This is 400, not 401, because the caller is signed in and the SPA must not treat it as a lost session.
* On success: sets the new password hash, sets `must_change_password` to false, **revokes the user's other sessions and keeps the current one** (design §10 and §11.6), and returns 204.
* Not subject to the gate. Throttling of repeated wrong `current_password` is not part of Phase 3.
* Works for both roles.

### 3.5 `GET /admin/users`

* Returns every user, ordered by `created_at` ascending. No pagination in 1.0 (household scale).

```json
{
  "users": [
    {
      "id": "01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60",
      "username": "admin",
      "role": "admin",
      "must_change_password": false,
      "can_edit_templates": false,
      "disabled_at": null,
      "created_at": "2026-12-09T22:00:00Z"
    }
  ]
}
```

* `disabled_at` is `null` or a timestamp. The response never contains a password hash.
* A signed-in non-admin is 403 `forbidden`.

### 3.6 `POST /admin/users`

Request:

```json
{ "username": "demo", "can_edit_templates": false }
```

* `username` is required. `can_edit_templates` is optional and defaults to false. The browser cannot choose a role or a password: the new user's role is always `user`.
* **Source of the temporary password:** the server generates it from `crypto/rand` (at least 12 characters, from letters and digits only, so it can be read aloud and typed) and returns it once. Nothing is stored in clear text and it can never be fetched again. This differs from the CLI, which reads a password from stdin (design §11.2, CLI passwords); the browser flow has no password field.
* The new user has `must_change_password = true`.
* Success is 201, with `Cache-Control: no-store`:

```json
{
  "user": {
    "id": "01960a3f-0a52-7b1e-9c33-6d41f2e88b07",
    "username": "demo",
    "role": "user",
    "must_change_password": true,
    "can_edit_templates": false,
    "disabled_at": null,
    "created_at": "2026-12-09T22:05:00Z"
  },
  "temporary_password": "<generated once by the server>"
}
```

* The SPA shows `temporary_password` once in a visible, selectable, read-only textarea with manual copy instructions (no clipboard API on plain HTTP).
* **Duplicate username:** 409 `conflict` with `details: [{ "field": "username", "message": ... }]` (`errors.v1.md` 5.8). No user is created and no password is generated or returned.
* Bad `username`: 400 `invalid_input` on `field: username`.
* Defaults created with a user (profile sections) arrive in Phase 4, not here.

## 4. Phase 4 routes

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `GET /profile` | `session` | user | no | 200 | 401, 403 |
| `PUT /profile/basics` | `session` | user | no | 200 | 400, 401, 403, 409 |
| `POST /profile/sections/{section_id}/entries` | `session` | user | no | 201 | 400, 401, 403, 404 |
| `PUT /profile/entries/{entry_id}` | `session` | user | no | 200 | 400, 401, 403, 404, 409 |
| `DELETE /profile/entries/{entry_id}` | `session` | user | no | 204 | 400, 401, 403, 404, 409 |

Every route can also return 413, 421, 500 and, for state-changing routes, a cross-origin 403.

### 4.1 `GET /profile`

* Returns 200 with the signed-in member's Master Profile: `basics` and every live section (`deleted_at IS NULL`) ordered by `sort_order` ascending then `id` ascending, each with its live entries ordered by `sort_order` ascending then `id` ascending.
* **Empty basics and initial version:** a newly created member or an existing member upgraded from schema `0002` has no `profile_basics` row until their first save. `GET /profile` returns an empty `basics` object with `name`, `title`, `email` and `phone` set to `""`, `location` set to `{}`, `links` set to `[]`, `summary_variants` set to `[]`, `custom` set to `{}`, and `version` set to `0`. The first basics save sends `expected_version: 0` and writes `version: 1`.
* **Default sections:** a new or migrated member receives the ten standard sections in default order (`work`, `education`, `projects`, `skills`, `certificates`, `awards`, `publications`, `volunteer`, `languages`, `interests`), each with `entries: []`.
* **Isolation and role:** only the authenticated member's rows are returned. A signed-in `admin` gets 403 `forbidden`.
* **Field definitions:** `field_definitions` lists all eleven entry types (design §6.2) in the order work, education, project, skill, certificate, award, publication, volunteer, language, interest, generic. Each item is `{ "entry_type", "fields" }`; each field is `{ "key", "label", "kind", "required" }` plus `enum_values` (the allowed values in order) for the `enum` kind only. Forms are built from these definitions, so the example below shows one type and one field.

```json
{
  "basics": {
    "name": "",
    "title": "",
    "email": "",
    "phone": "",
    "location": {},
    "links": [],
    "summary_variants": [],
    "custom": {},
    "version": 0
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
      "entries": [
        {
          "id": "01960a3e-9000-7b00-8000-000000000201",
          "data": {
            "name": "Example Robotics",
            "position": "Data Engineer",
            "startDate": "2022-03"
          },
          "display_style": "full",
          "is_featured": false,
          "sort_order": 0,
          "version": 1,
          "updated_at": "2026-12-10T22:00:00Z"
        }
      ]
    }
  ],
  "field_definitions": [
    {
      "entry_type": "work",
      "fields": [
        {
          "key": "employment_type",
          "label": "Employment Type",
          "kind": "enum",
          "required": false,
          "enum_values": ["full_time", "part_time", "contract", "internship", "freelance", "career_break", "other"]
        }
      ]
    }
  ]
}
```

### 4.2 `PUT /profile/basics`

Replaces the signed-in member's basics as one explicit save (design §6.3). Request:

```json
{
  "expected_version": 3,
  "name": "Jordan Example",
  "title": "Data Engineer",
  "email": "jordan@example.com",
  "phone": "",
  "location": { "city": "Springfield", "region": "IL", "countryCode": "US" },
  "links": [{ "label": "Portfolio", "url": "https://example.com/jordan" }],
  "summary_variants": [
    {
      "id": "01960a3e-b000-7d00-8000-000000000401",
      "name": "Default",
      "headline": "Builds reliable data pipelines for small teams",
      "summary": "First paragraph.\n\nSecond paragraph."
    }
  ],
  "custom": { "seeking": "Senior data engineering roles", "monogram": "JE" }
}
```

**Shapes.** This section fixes the shapes the snapshot contract leaves to the Phase 4 form (`profile-snapshot.v1.md` §1.1).

| Field | Type | Rules |
| --- | --- | --- |
| `expected_version` | integer, required | `0` when `GET /profile` reported `version: 0`, otherwise the `version` last read. |
| `name`, `title`, `email`, `phone` | string, required | Single line. Leading and trailing whitespace is trimmed. Maximum length after trimming: `name` and `title` 200 characters, `email` 254, `phone` 50. A non-empty `email` must contain exactly one `@` with text on both sides; it is not otherwise checked. |
| `location` | object, required | Optional string keys `address`, `postalCode`, `city`, `region`, `countryCode` (JSON Resume names). Each value is a single line, trimmed, at most 200 characters. A non-empty `countryCode` is two letters and is stored in uppercase (ISO 3166-1 alpha-2 form; not checked against the list). An importer with one free-text location such as "Springfield, IL" splits it at the last comma into `city` and `region`, or keeps the whole string in `city` when there is no comma. |
| `links` | array, required, at most 20 items | Each item is `{ "label", "url" }`, both required single lines, trimmed. `label` 1 to 100 characters; `url` 1 to 2048 characters and an absolute `http` or `https` URL. Stored in the given order. |
| `summary_variants` | array, required, at most 20 items | Each item is `{ "id"?, "name", "headline"?, "summary" }`. `id` is a UUID; when it is absent, empty or only whitespace, the server assigns a new UUIDv7. Two items may not share an `id`. `name` 1 to 100 characters and `headline` at most 200, both trimmed single lines. `summary` 1 to 10,000 characters: CRLF becomes LF and outer whitespace is trimmed, but blank lines between paragraphs are kept. Stored in the given order. |
| `custom` | object, required | Free-form JSON object, stored and returned as given, except that key order is not kept. Numbers follow `profile-snapshot.v1.md` section 2.4: a value beyond the double range or an integer above 2^53 − 1 is 400 `invalid_input` on the dotted path, for example `custom.stats.count`, and other numbers come back as written. Two keys are reserved for the basics form: `seeking` (string, what role the member is looking for) and `monogram` (string, at most 4 characters, a display initial). |

Browser clients parse `custom` as JavaScript numbers, so a save from the web form may respell number tokens (for example `1.0` as `1`). The snapshot hash is unaffected, so no revision is added for that change, but `version` can increase on an otherwise identical save. Clients that need exact tokens should send `custom` as written.

* **Where the extra fields live.** A one-line tagline is the `headline` of a summary variant; `title` stays the default headline (design §5.2). The "seeking" statement and the display monogram live in `custom.seeking` and `custom.monogram`. Importers use the same places.
* **Phase 4 form.** The form edits `name`, `title`, `email`, `phone`, `location.city`, `location.region`, `location.countryCode`, `links`, the first summary variant's `headline` (Tagline) and `summary`, and `custom.seeking` and `custom.monogram`. Summary gates that first variant: the form sends it only when Summary has text, creating it as `name: "Default"` when none exists. A Tagline with an empty Summary is caught in the form ("Add a summary to keep this tagline") and not sent. Clearing both Tagline and Summary of an existing first variant removes it. Every other variant and `custom` key goes back unchanged. Choosing between variants is Phase 9 (Introductions).
* **Validation.** A failed rule is 400 `invalid_input` with `field` set to the dotted path and `index` for a list item, for example `{ "field": "links.url", "index": 1, "message": ... }`. Unknown fields are rejected (section 2).
* **Version check.** `expected_version` must equal the stored version (`0` when no basics row exists). A mismatch is 409 `conflict` with `details: [{ "field": "expected_version", "message": "basics changed since you loaded them" }]` and writes nothing. The client recovers by reading `GET /profile` again.
* **One transaction.** The basics write, the snapshot and the revision append run in one transaction (design §3.4). If any step fails, nothing is committed.
* **Save, no-op and revisions.**
  * If a basics row exists and the validated input equals it field by field, the basics row is not written and the response reports the unchanged `version`. The revision rule below still runs, so an identical save appends no revision unless the latest revision's snapshot differs, which happens after a snapshot schema bump (`profile-snapshot.v1.md` section 3).
  * Otherwise the basics row is written with `version` incremented by one (the first save writes `version: 1`).
  * In both cases the server then builds the canonical snapshot (`profile-snapshot.v1.md`) and appends a `profile_revisions` row (`created_by: user`, `api_token_id` null, `snapshot_schema_version: 1`, next per-user revision version) unless its `content_hash` equals the member's latest revision's (`profile-snapshot.v1.md` section 3). Changing a value and later changing it back appends a revision each time. A cleared field and a never-set field hash the same, so a save that only swaps one for the other writes basics but appends no revision.
* **Response.** 200 with the saved basics, in the same shape as `basics` in `GET /profile` (section 4.1), including the new or unchanged `version`.

### 4.3 Entry data

`POST /profile/sections/{section_id}/entries` and `PUT /profile/entries/{entry_id}` both carry `data`, an object checked against the field definition of the entry's type (design §6.2, section 4.1). One validator serves all eleven types.

* **Keys.** `data` may hold the definition's keys and `custom`. Any other key is 400 `unsupported_field` with `field` set to `data.<key>`. Unknown keys are checked before any value.
* **Empty values.** A key whose value is `null`, `""` (after trimming) or `[]` is treated as absent and is not stored. A required key that is absent is 400 `invalid_input` ("is required"). A work entry with no `endDate` is a current role.
* **Kinds.**

| Kind | Rules |
| --- | --- |
| `text` | String, single line, trimmed, at most 200 characters. |
| `longtext` | String. CRLF becomes LF and outer whitespace is trimmed. At most 10,000 characters. |
| `date` | String `YYYY`, `YYYY-MM` or `YYYY-MM-DD` with a four-digit year, trimmed. Month and day must exist on the calendar (`2023-02-29` is rejected). |
| `url` | String, single line, trimmed, at most 2048 characters, an absolute `http` or `https` URL. |
| `list` | Array of strings, at most 100 items. Each item is a trimmed single line of 1 to 200 characters. Stored in the given order. |
| `enum` | String, exactly one of the field's `enum_values`. |
| `highlights` | Array of at most 100 items `{ "id"?, "text" }`. `text` is a trimmed single line of 1 to 2,000 characters. Stored in the given order. ID rules are below. |

* **`custom`.** A free-form object, stored and returned as given except for key order, with the number rules of section 4.2 on paths such as `data.custom.stats.count`.
* **Highlight IDs.** A highlight without `id` (absent, empty or only whitespace) gets a new UUIDv7. A supplied `id` must be a UUID that is already a highlight of the entry being updated, so a new entry may not supply one; otherwise 400 `invalid_input` on `data.highlights.id` with its `index`. Two highlights may not share an `id`. A highlight left out of an update is removed. Keeping an `id` keeps the highlight's identity across edits.
* **Errors.** A failed rule is 400 `invalid_input` with `field` set to the dotted path (`data.startDate`, `data.highlights.text`) and `index` for a list item. Wrong JSON types fail the same way. Only the first failure is reported.

### 4.4 `POST /profile/sections/{section_id}/entries`

Adds an entry to one of the member's live sections. Request:

```json
{
  "data": {
    "name": "Example Robotics",
    "position": "Data Engineer",
    "employment_type": "full_time",
    "startDate": "2022-03",
    "highlights": [{ "text": "Cut nightly batch time from 4 hours to 50 minutes." }]
  }
}
```

* `data` is required and follows section 4.3.
* An unknown, another member's or deleted `section_id` is 404 `not_found`.
* The entry takes the section's `entry_type`, `display_style: "full"`, `is_featured: false`, `version: 1`, and a `sort_order` one above the highest live entry in that section (`0` for the first).
* The entry write and the revision rule of section 4.2 run in one transaction.
* **Response.** 201 with the entry in the shape of an entry in `GET /profile` (section 4.1).

### 4.5 `PUT /profile/entries/{entry_id}`

Replaces one live entry's `data` as one explicit save. Request: `{ "expected_version": 1, "data": { ... } }`.

* `expected_version` is required, an integer of at least 1. `data` follows section 4.3.
* An unknown, another member's or deleted `entry_id` is 404 `not_found`.
* A stale `expected_version` is 409 `conflict` with `details: [{ "field": "expected_version", "message": "entry changed since you loaded it" }]` and writes nothing.
* `display_style`, `is_featured`, `sort_order` and the section do not change.
* If the validated `data` equals the stored `data`, the row is not written and the response keeps the `version`. Otherwise `version` goes up by one and `updated_at` is set. Either way the revision rule of section 4.2 runs in the same transaction.
* **Response.** 200 with the saved entry, in the same shape as section 4.4.

### 4.6 `DELETE /profile/entries/{entry_id}?expected_version=N`

Soft-deletes one live entry (design §6.4).

* The `expected_version` query parameter is required, an integer of at least 1.
* 404 and 409 follow section 4.5. Deleting an entry that is already deleted is 404.
* The entry's `deleted_at` is set and its `version` goes up by one. It no longer appears in `GET /profile` or in new snapshots, so the revision rule of section 4.2 appends a revision. Earlier revisions are never changed and stay readable.
* **Response.** 204 with no body.

## 5. Phase 5 routes

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `GET /tokens` | `session` | user | no | 200 | 401, 403 |
| `POST /tokens` | `session` | user | no | 201 | 400, 401, 403 |
| `DELETE /tokens/{token_id}` | `session` | user | no | 204 | 401, 403, 404 |

Every route can also return 413, 421, 500 and, for state-changing routes, a cross-origin 403.

### 5.1 `GET /tokens`

Lists the signed-in member's active (non-revoked, `revoked_at IS NULL`) API tokens ordered newest-first (`created_at` descending, then `id` descending), along with the instance's configured `PROFILE_TOKEN_TTL` in whole seconds.

```json
{
  "tokens": [
    {
      "id": "01960a3e-c000-7e00-8000-000000000501",
      "name": "Claude Code - Workstation",
      "scopes": ["read", "documents:write"],
      "expires_at": null,
      "last_used_at": null,
      "created_at": "2026-12-12T18:00:00Z"
    }
  ],
  "profile_token_ttl_seconds": 86400
}
```

* `expires_at` and `last_used_at` are RFC 3339 UTC timestamps or `null`.
* Plaintext tokens and SHA-256 digests are never returned by list.
* A signed-in `admin` gets 403 `forbidden`.

### 5.2 `POST /tokens`

Creates one scoped API token for the signed-in member and returns its plaintext value once, with `Cache-Control: no-store`. Request:

```json
{
  "name": "Claude Code - Workstation",
  "scopes": ["read", "documents:write"],
  "expires_in_seconds": null
}
```

| Field | Type | Rules |
| --- | --- | --- |
| `name` | string, required | Single line, trimmed, 1 to 100 characters. |
| `scopes` | array of strings, required | Non-empty list of scope names from `read`, `documents:write`, `profile:write`. Unknown scope names fail with 400 `invalid_input` on `field: scopes` with `index`. Write scopes imply `read`; the server normalizes and deduplicates the set into canonical order (`read`, `documents:write`, `profile:write`). |
| `expires_in_seconds` | integer or null, optional | Positive whole seconds. When `scopes` does **not** include `profile:write`, omitted or `null` creates a token that does not expire (`expires_at: null`), and an explicit value may be from `1` second up to `31536000` seconds (365 days). When `scopes` **includes** `profile:write`, `PROFILE_TOKEN_TTL` (default `86400` seconds / 24 hours) is both the default when omitted/`null` and the upper bound; a longer requested lifetime or a non-positive value fails with 400 `invalid_input` on `field: expires_in_seconds`. |

* **Token format:** `cgt_` followed by the unpadded base64url encoding of 32 `crypto/rand` bytes. Only its SHA-256 hex digest is stored.
* **Response.** 201 with `Cache-Control: no-store`:

```json
{
  "token": {
    "id": "01960a3e-c000-7e00-8000-000000000501",
    "name": "Claude Code - Workstation",
    "scopes": ["read", "documents:write"],
    "expires_at": null,
    "last_used_at": null,
    "created_at": "2026-12-12T18:00:00Z"
  },
  "plaintext": "<generated once by the server>"
}
```

* The SPA reveals `plaintext` and a minimal MCP configuration containing the full Bearer credential in separate, selectable, read-only textareas with manual copy instructions, kept in transient page state only.
* A signed-in `admin` gets 403 `forbidden` without minting a token.

### 5.3 `DELETE /tokens/{token_id}`

Revokes one active API token owned by the signed-in member by setting `revoked_at`.

* An unknown, another member's or already-revoked `token_id` returns 404 `not_found`.
* The row remains in `api_tokens` with `revoked_at` set so revision history can still display the token's name, while `GET /tokens` no longer lists it and digest verification rejects it.
* **Response.** 204 with no body.

## 6. Phase 6 routes

Read-only routes for the Documents list and the read-only document page. Documents are saved over MCP (`save_resume`) in Phase 6; browser export is in section 7 (Phase 7) and browser save arrives in Phase 10.

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `GET /documents` | `session` | user | no | 200 | 401, 403 |
| `GET /documents/{document_id}` | `session` | user | no | 200 | 400, 401, 403, 404 |

Every route can also return 413, 421 and 500.

### 6.1 `GET /documents`

* Returns 200 with the same object as the `list_documents` result (`save_resume.v1.md` section 5): `{ "documents": [ <document head> ] }`, newest `updated_at` first, then `id` descending. No pagination in 1.0.
* Only the signed-in member's documents are returned. A signed-in `admin` gets 403 `forbidden`.

### 6.2 `GET /documents/{document_id}?version=N`

* Returns 200 with the same object as the `get_document` result (`save_resume.v1.md` section 6): the head with `jd_text`, the requested revision with its frozen `content` and `theme`, and every revision's metadata newest first.
* `version` is optional, an integer of at least 1; omitted means the latest revision. A non-integer or a value below 1 is 400 `invalid_input` on `field: version`.
* An unknown, another member's document, or a `version` the document does not have, is 404 `not_found`. A signed-in `admin` gets 403 `forbidden`.
* The SPA prints `content` and `jd_text` as text only, never as HTML (`AGENTS.md`, Never).

## 7. Phase 7 routes

PDF export and signed-link download. Both share the export pipeline, signed-link format, uniform 404 verification rules, PDF headers and CSP probe/fallback defined in `render_document.v1.md`.

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `POST /documents/{document_id}/export` | `session` | user | no | 200 | 400, 401, 403, 404, 429, 500, 503 |
| `GET /dl/{token}` (**outside `/api/v1`**) | `signed` | none | yes | 200 | 404, 405, 421, 500 |

`POST /documents/{document_id}/export` can also return 413, 421 and a cross-origin 403.

### 7.1 `POST /documents/{document_id}/export`

Renders (or reuses the stored PDF artifact for) one saved revision of the signed-in member's document and returns a time-limited signed download link. Request body is optional (empty body or `{}` exports the latest saved revision):

```json
{ "version": 2 }
```

* `version` is optional, an integer of at least 1; omitted means the document's latest saved revision. Non-integer or `< 1` fails with 400 `invalid_input` on `field: version`. Unknown JSON fields fail with 400 `invalid_input` (section 2).
* Request validation runs before `RENDER_RATE` (matching `errors.v1.md` section 3), so requests rejected with 400 do not consume rate tokens. Once input is valid, the per-user `RENDER_RATE` limiter (default 30/min, shared with MCP `render_document`) runs before stored-artifact and document lookup; throttled requests return 429 `rate_limited` with `Retry-After` and `details: [{ "retry_after_s": N }]`.
* A malformed, unknown or another member's `document_id`, or a `version` the document does not have, returns 404 `not_found` with no `details` (matching `GET /documents/{document_id}`). A signed-in `admin` gets 403 `forbidden`.
* A stored-artifact hit returns without entering `RENDER_QUEUE`. A miss compiles through `sandbox-exec`; a full queue returns 503 `busy` with `Retry-After` and `details: [{ "retry_after_s": N }]`, and a compile failure returns 500 `render_failed` with `details: [{ "category": "<category>" }]` (`render_document.v1.md` section 6).
* **Response.** 200 with `Cache-Control: no-store`:

```json
{
  "download_url": "http://chitragupta.example/dl/<payload>.<signature>",
  "expires_at": "2026-12-13T15:15:00Z"
}
```

### 7.2 `GET /dl/{token}` (outside `/api/v1`)

Serves stored PDF bytes for a valid signed link `<payload>.<signature>` without requiring a session cookie or passing the `must_change_password` gate. Every path under `/dl/` (including `/dl/` and multi-segment paths) is handled here and never falls through to the SPA. Never triggers a render.

* **Host and method:** `Host` must match `APP_BASE_URL` (421 `misdirected_request`); any method other than `GET` returns 405 `method_not_allowed` with `Allow: GET`.
* **Verification and uniform 404:** token format (`u, d, v, f, exp`), HMAC-SHA256 verification before JSON decode or DB access, expiry check, enabled-user check, current ownership check and uniform `404 not_found` response follow `render_document.v1.md` section 4.
* **PDF headers and CSP probe:** `200 OK` response headers (`Content-Type: application/pdf`, `Content-Disposition: inline; filename="..."`, `X-Content-Type-Options: nosniff`, initial `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `Cache-Control: private, no-store`, `Referrer-Policy: no-referrer`), filename sanitization and the probe-gated CSP fallback follow `render_document.v1.md` section 5.

## 8. Test-only route

Phase 3's exit requires "admin gets 403 on a user-only test route". That route is registered only in test builds, is not part of this contract, and never appears in `openapi.json`.

## 9. Later routes by phase (planned, not binding)

Paths are fixed by each phase's own contract. Every route here follows the conventions in section 1.

| Phase | Area | Auth |
| --- | --- | --- |
| 4 | Profile basics, sections, entries and revisions (remaining write routes) | `session`, role `user` |
| 13 | Admin: temporary password, disable, hard delete, export, backup, status | `session`, role `admin` |
| 16 | Duplicates endpoint polled after a save (design §8.4); path and DTOs fixed by that phase's own contract | `session`, role `user` |

`/mcp` is not a REST route: `POST` only, `bearer` only, every other method is 405 with `Allow: POST` (design §10). Its tools are defined in `mcp-tools.md` (Phase 5).

## 10. Rules for implementers

* Handlers are registered with Huma; the OpenAPI document and the TypeScript client are generated from these types and a CI diff check fails when they drift.
* Role checks and the gate run in middleware before handlers; no handler repeats them.
* No route logs a request body, cookie, signed download token or password.
* A change to a route, status or DTO changes this file in the same pull request.

## Approval

Approved together with `errors.v1.md`. Phase 3 implementation may begin. Any later change to this file needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved, by merging https://github.com/rnair86/chitragupta/pull/26 | 2026-12-10 |
| rnair86 (maintainer) | pending (Phase 7 routes, together with `render_document.v1.md`) | |
