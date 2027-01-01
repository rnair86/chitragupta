# rest-routes

* **Status:** Approved through Phase 10 (see Approval).
* **Binding source:** `docs/system_design.md` §4 (core rules), §9.2 and §9.3 (contract rules and files), §10 (security), §11.5 (limits) and §11.6 (user lifecycle). If this file and the design disagree, the design wins and this file is corrected.
* **Errors:** every failure uses the body in `errors.v1.md`. This file says which status and code a route returns; that file defines the shape.
* **Scope:** Phase 3, Phase 4, Phase 5, Phase 6, Phase 7, Phase 8, Phase 9, Phase 10 (section 10), Phase 11 (section 11, awaiting approval) and Phase 12 (section 12, awaiting approval) routes are binding detail. Later routes are listed by phase for planning only; the contract that introduces each phase fixes its paths and DTOs.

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
* **Member check:** after the page knows the active member, the SPA sends `X-Chitragupta-Member: <user_id>` on every request. It applies to every `session` route, reads and writes, in every phase (including `POST /auth/change-password`), so any such route can return this 409 although the tables below do not all list it. The only exempt `session` routes are `GET /auth/me` and `POST /auth/logout`; `POST /auth/login` is exempt too. `GET /dl/{token}` and `POST /mcp` are unaffected. The exemption is its own middleware flag, separate from the gate. A missing or different value is 409 `conflict` on `field: member` (`errors.v1.md` section 5.16). Authentication runs first and may renew the session cookie; nothing else is written or returned.

```http
X-Chitragupta-Member: 01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60
```

* **Member check in the SPA:** the client keeps the `id` from `GET /auth/me` (or login) and sends it on all later calls. A refused read puts nothing into page state or local drafts and shows the account-confirmation notice. On a saved or new resume, a refused compare, restore, export or save (this 409, or 401) instead removes the whole page and reloads it, keeping stored drafts under their member. A layout reload that finds a different member clears page state.
* **Cross-origin:** every state-changing route (`POST`, `PUT`, `PATCH`, `DELETE`) is wrapped by `net/http.CrossOriginProtection`; a failure is 403 `forbidden`. Requests with neither `Origin` nor `Sec-Fetch-Site` are allowed.
* **Host:** `Host` must match `APP_BASE_URL` on every route here; a mismatch is 421 `misdirected_request`.
* **Order of rejection:** Host, cross-origin, authentication, member check, gate, role, body and validation, business rules (`errors.v1.md` section 3).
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
* **Section version (from Phase 9):** each section object also carries `version` (integer, `>= 1`), sent back as `expected_version` by the section routes (section 9). It is not part of snapshots.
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
      "version": 1,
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
* **Starting profile revision (from Phase 8).** When the member has no `profile_revisions` rows, a changing profile write first captures the untouched profile in the same transaction as `version: 1`, `created_by: system`, `api_token_id` null, `change_summary: "Starting profile"`, and then appends its own revision as `version: 2`. This applies to every profile write (basics and entries). A write whose snapshot `content_hash` equals the pre-write one, such as an all-empty first basics save (which still writes basics `version: 1`), appends no revision at all. Existing 0.x databases are not backfilled.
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
* **Flags (from Phase 9):** optional `display_style` (`"full"` or `"compact"`, `work` and `volunteer` only) and `is_featured` (boolean, `skill` only). On another type, or a wrong value, it is 400 `invalid_input` on that field.
* The entry takes the section's `entry_type`, `display_style: "full"` and `is_featured: false` unless sent, `version: 1`, and a `sort_order` one above the highest live entry in that section (`0` for the first).
* The entry write and the revision rule of section 4.2 run in one transaction.
* **Response.** 201 with the entry in the shape of an entry in `GET /profile` (section 4.1).

### 4.5 `PUT /profile/entries/{entry_id}`

Replaces one live entry's `data` as one explicit save. Request: `{ "expected_version": 1, "data": { ... } }`.

* `expected_version` is required, an integer of at least 1. `data` follows section 4.3.
* An unknown, another member's or deleted `entry_id` is 404 `not_found`.
* A stale `expected_version` is 409 `conflict` with `details: [{ "field": "expected_version", "message": "entry changed since you loaded it" }]` and writes nothing.
* **Flags (from Phase 9):** the request may also carry `display_style` and `is_featured`, with the rules of section 4.4. Omitted means unchanged. Before Phase 9 neither is accepted and both keep their values.
* `sort_order` and the section do not change.
* If the validated `data` and flags equal the stored ones, the row is not written and the response keeps the `version`. Otherwise `version` goes up by one and `updated_at` is set. Either way the revision rule of section 4.2 runs in the same transaction.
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

* Returns 200 with the same object as the `list_documents` result (`save_resume.v1.md` section 5): `{ "documents": [ <document head> ] }`, newest `updated_at` first, then `id` descending, plus the REST-only Phase 11 `document.template.latest_version` field (section 11.3). No pagination in 1.0.
* Only the signed-in member's documents are returned. A signed-in `admin` gets 403 `forbidden`.

### 6.2 `GET /documents/{document_id}?version=N`

* Returns 200 with the same object as the `get_document` result (`save_resume.v1.md` section 6): the head with `jd_text`, the requested revision with its frozen `content` and `theme`, and every revision's metadata newest first, plus the REST-only Phase 11 additions in section 11.3 (`document.template.latest_version`, `document.theme_overrides`, `revision.theme_overrides`, `revision.template_default_theme`, `revision.toolchain_stale`).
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
* A stored-artifact hit returns without entering `RENDER_QUEUE`. On a miss, from Phase 11 the server verifies the revision's frozen theme font families against the discovered font list before entering `RENDER_QUEUE` (returning 500 `render_failed` with `details: [{ "category": "missing_font", "message": "font family \"<name>\" is not available" }]` if missing). Otherwise it compiles through `sandbox-exec`; a full queue returns 503 `busy` with `Retry-After` and `details: [{ "retry_after_s": N }]`, and a compile failure returns 500 `render_failed` with `details: [{ "category": "<category>" }]` (`render_document.v1.md` section 6).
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

## 8. Phase 8 routes

Profile history, restore and checkpoints. All four routes require the member header (section 1) and return `Cache-Control: no-store`. MCP scopes are unchanged: no tool or resource exposes profile history, and there is no standalone single-entry restore.

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `GET /profile/revisions` | `session` | user | no | 200 | 400, 401, 403, 409 |
| `GET /profile/revisions/{revision_id}` | `session` | user | no | 200 | 401, 403, 404, 409 |
| `POST /profile/revisions/{revision_id}/restore` | `session` | user | no | 200 | 400, 401, 403, 404, 409 |
| `POST /profile/revisions/{revision_id}/checkpoints` | `session` | user | no | 201 | 400, 401, 403, 404, 409 |

Every route can also return 413, 421, 500 and, for `POST` routes, a cross-origin 403. A signed-in `admin` gets 403 `forbidden`. An unknown, malformed or another member's `revision_id` is 404 `not_found` with no `details`.

### 8.1 Shared shapes

A **checkpoint** is `{ "name", "created_at" }`:

```json
{ "name": "Before import", "created_at": "2026-12-17T18:00:00.123Z" }
```

A **revision summary**:

```json
{
  "id": "01960a3e-c000-7e00-8000-000000000512",
  "version": 12,
  "created_at": "2026-12-17T17:55:12.450Z",
  "created_by": "agent",
  "api_token_id": "01960a3e-d000-7f00-8000-000000000601",
  "token_name": "Resume Importer",
  "change_summary": "Imported 8 entries",
  "checkpoints": [{ "name": "Before import", "created_at": "2026-12-17T18:00:00.123Z" }]
}
```

* `created_at`, on revisions and checkpoints, is RFC 3339 UTC with millisecond precision, so that burst grouping (gaps strictly under 10 minutes) is exact.
* `created_by` is `user`, `agent` or `system`.
* `api_token_id` and `token_name` are both `null` when no API token performed the write. A revoked token still shows its name.
* `checkpoints` is always an array (`[]` when there are none), ordered by `created_at` ascending, then `name` ascending.

### 8.2 `GET /profile/revisions?before_version=N`

Returns up to 25 revision summaries of the signed-in member, ordered by `version` descending, without loading `snapshot_json`.

* `before_version` is optional, an integer of at least 1, and is an exclusive upper bound: only revisions with `version < before_version` are returned. A non-integer or a value below 1 is 400 `invalid_input` on `field: before_version`:

```json
{ "code": "invalid_input", "message": "Some fields are not valid", "details": [{ "field": "before_version", "message": "Use a whole number of at least 1" }] }
```

* **Response.** 200. `next_before_version` is the `version` of the last returned revision when at least one older revision exists, otherwise `null`. A member with no revisions gets `{ "revisions": [], "next_before_version": null }`.

```json
{
  "revisions": [
    {
      "id": "01960a3e-c000-7e00-8000-000000000512",
      "version": 12,
      "created_at": "2026-12-17T17:55:12.450Z",
      "created_by": "agent",
      "api_token_id": "01960a3e-d000-7f00-8000-000000000601",
      "token_name": "Resume Importer",
      "change_summary": "Imported 8 entries",
      "checkpoints": []
    },
    {
      "id": "01960a3e-c000-7e00-8000-000000000511",
      "version": 11,
      "created_at": "2026-12-16T09:12:03.007Z",
      "created_by": "user",
      "api_token_id": null,
      "token_name": null,
      "change_summary": "",
      "checkpoints": [{ "name": "Before import", "created_at": "2026-12-17T18:00:00.123Z" }]
    }
  ],
  "next_before_version": 11
}
```

The example is shortened; a full page holds 25 items. The History drawer loads the newest page and appends older ones with **Load older** without resetting the active selection. Because the cursor is a version number, saves made while browsing neither skip nor duplicate older items.

### 8.3 `GET /profile/revisions/{revision_id}`

Returns 200 with every field of the revision summary plus `snapshot`, the decoded `profile-snapshot.v1` object (`snapshot_schema_version`, `basics`, `sections`).

```json
{
  "id": "01960a3e-c000-7e00-8000-000000000511",
  "version": 11,
  "created_at": "2026-12-16T09:12:03.007Z",
  "created_by": "user",
  "api_token_id": null,
  "token_name": null,
  "change_summary": "",
  "checkpoints": [{ "name": "Before import", "created_at": "2026-12-17T18:00:00.123Z" }],
  "snapshot": {
    "snapshot_schema_version": 1,
    "basics": { "name": "Jordan Example", "title": "Data Engineer" },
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
            "data": { "name": "Example Robotics", "position": "Data Engineer", "startDate": "2022-03" },
            "display_style": "full",
            "is_featured": false,
            "sort_order": 0
          }
        ]
      }
    ]
  }
}
```

Only `snapshot_schema_version: 1` exists. The stored column and the field inside `snapshot_json` must agree; a mismatch or an unknown version is 500 `internal_error`.

### 8.4 `POST /profile/revisions/{revision_id}/restore`

Restores the signed-in member's live profile to the target revision, either directly (`restore_only`) or with explicit section and entry merges (`restore_and_merge`), in one transaction. Restore is forward-only: it never edits or removes a revision. Request:

```json
{
  "current_revision_id": "01960a3e-c000-7e00-8000-000000000512",
  "mode": "restore_and_merge",
  "merge": {
    "section_pairs": [
      {
        "restored_section_id": "01960a3e-8000-7a00-8000-000000000103",
        "current_section_id": "01960a3e-8000-7a00-8000-000000000199"
      }
    ],
    "entry_pairs": [
      {
        "restored_entry_id": "01960a3e-9000-7b00-8000-000000000205",
        "current_entry_id": "01960a3e-9000-7b00-8000-000000000288"
      }
    ],
    "conflict_resolutions": [
      { "entry_id": "01960a3e-9000-7b00-8000-000000000201", "keep": "restored" },
      { "entry_id": "01960a3e-9000-7b00-8000-000000000288", "keep": "current" }
    ],
    "keep_current_entry_ids": ["01960a3e-9000-7b00-8000-000000000290"]
  }
}
```

A direct restore:

```json
{ "current_revision_id": "01960a3e-c000-7e00-8000-000000000512", "mode": "restore_only" }
```

| Field | Type | Rules |
| --- | --- | --- |
| `current_revision_id` | UUIDv7 string, required | The latest revision the user previewed against. |
| `mode` | string, required | `restore_only` or `restore_and_merge`. |
| `merge` | object | Omitted or `null` for `restore_only` (otherwise 400 on `field: merge`). Required for `restore_and_merge`. Each inner array is optional and defaults to `[]`. |
| `merge.section_pairs` | array | `{ "restored_section_id", "current_section_id" }`. |
| `merge.entry_pairs` | array | `{ "restored_entry_id", "current_entry_id" }`. |
| `merge.conflict_resolutions` | array | `{ "entry_id", "keep" }`, `keep` is `restored` or `current`. |
| `merge.keep_current_entry_ids` | array of strings | Current live entries to carry forward. |

**Stale preview.** Inside the transaction, `current_revision_id` is compared with the member's latest revision ID before anything else that depends on live state. If it differs, the response is 409 and nothing is written:

```json
{ "code": "conflict", "message": "Your profile changed since this preview", "details": [{ "field": "current_revision_id", "message": "not the latest revision" }] }
```

**Validation.** Every rule is checked before any write. A violation is 400 `invalid_input` with `field` set to the dotted path (for example `merge.entry_pairs.current_entry_id`) and `index` for a list item, and writes nothing.

1. **Target snapshot:** must decode and match `snapshot_schema_version: 1`; otherwise 500 `internal_error`.
2. **`merge.section_pairs`:**
   * `restored_section_id` exists in the target snapshot. `current_section_id` is a live section that is **not** in the target snapshot (a newer section).
   * Both sections have the same `entry_type`.
   * One-to-one: no section ID appears twice on either side.
3. **`merge.entry_pairs`:**
   * `restored_entry_id` exists in the target snapshot and is **not** live under that ID. `current_entry_id` is live and **not** in the target snapshot.
   * Both entries are in sections of the same `entry_type` that either share a section ID or are paired in `section_pairs`.
   * One-to-one: no entry ID appears twice on either side, and no `current_entry_id` is also in `keep_current_entry_ids`.
4. **`merge.keep_current_entry_ids`:**
   * No duplicates.
   * Each ID is a live entry that is not in the target snapshot and not in `entry_pairs`.
   * Its current section exists in the target snapshot or is the `current_section_id` of an item in `section_pairs`.
5. **`merge.conflict_resolutions`:**
   * A conflict is either an entry ID live both in the target snapshot and now (whichever section it sits in) whose canonical `data`, `display_style` or `is_featured` differs, or a manual pair in `entry_pairs`, identified by its `current_entry_id`.
   * Every conflict appears exactly once. A missing, duplicate or non-conflicting `entry_id` is 400 on `field: merge.conflict_resolutions`.
   * `restore_only` takes no resolutions: the restored side wins.

```json
{ "code": "invalid_input", "message": "Some fields are not valid", "details": [{ "field": "merge.conflict_resolutions", "message": "every conflict needs exactly one choice" }] }
```

**Canonical equality.** Both sides are compared in canonical snapshot form (`profile-snapshot.v1.md` section 2: RFC 8785 with absent values pruned), both to detect conflicts and to decide whether a row changed. Empty versus nil fields, or `1.0` versus `1`, never cause a conflict or a version bump.

**Apply rules**, in one transaction:

* **Basics:** overwritten or cleared to match the target snapshot. The row is never deleted. If neither side has basics, it is left alone.
* **`restore_only`:**
  * Sections in the target snapshot are un-deleted if needed and get its `title`, `sort_order` and `is_hidden`.
  * Newer sections are hidden (`is_hidden: true`) and their entries soft-deleted. A newer section that is already hidden with no live entries is left alone.
  * Entries in the target snapshot are un-deleted if needed (same entry and highlight IDs), moved back if they changed section, and get its `data`, `display_style`, `is_featured` and `sort_order`. Entries added since are soft-deleted.
* **Additionally for `restore_and_merge`:**
  * Paired newer sections are hidden and their entries that are not kept are soft-deleted.
  * **Manual entry pairs:** the `current_entry_id` row stays live in the restored section at the restored entry's position, with the complete `data`, `display_style` and `is_featured` of the chosen side (`restored` or `current`). The `restored_entry_id` row stays soft-deleted.
  * **Same-ID conflicts:** the row keeps the complete `data`, `display_style` and `is_featured` of the chosen side, in the restored position.
  * **Ordering:** restored and paired entries keep the restored section's order. Kept newer entries are moved there if they come from a paired newer section, then appended after the restored entries in their current relative order (`sort_order`, then `id`), with contiguous `sort_order` values.
* **Row versions:** a basics, section or entry row is written, and its `version` increases by 1, only if a stored column value changes. Sections gain `version` in migration `0008_profile_section_version.sql`.
* **Revision:** the server builds the canonical snapshot of the post-restore state. If its `content_hash` equals the latest revision's, nothing is appended and the response is `restored: false` with the latest revision. Otherwise one revision is appended (`created_by: user`, `api_token_id` null, `change_summary: "Restored from v<target version>"`) and the response is `restored: true` with it.
* Saved document revisions and PDF artifacts are never modified.

**Response.** 200; `revision` is the revision summary of the member's latest revision:

```json
{
  "restored": true,
  "revision": {
    "id": "01960a3e-c000-7e00-8000-000000000513",
    "version": 13,
    "created_at": "2026-12-17T18:05:40.210Z",
    "created_by": "user",
    "api_token_id": null,
    "token_name": null,
    "change_summary": "Restored from v11",
    "checkpoints": []
  }
}
```

### 8.5 `POST /profile/revisions/{revision_id}/checkpoints`

Adds a named checkpoint to any of the member's saved revisions. It changes no profile data and appends no revision. Request:

```json
{ "name": "Before import" }
```

* `name` is required and trimmed. It is 1 to 100 Unicode characters (runes) on a single line: no control characters, no Unicode line or paragraph separators (U+2028, U+2029) and no bidirectional override marks (the set a token name refuses); otherwise 400 `invalid_input` on `field: name`:

```json
{ "code": "invalid_input", "message": "Some fields are not valid", "details": [{ "field": "name", "message": "Use 1 to 100 characters on one line" }] }
```

* The same `name` (exact match after trimming) already on this revision is 409:

```json
{ "code": "conflict", "message": "That checkpoint name is already used on this revision", "details": [{ "field": "name", "message": "Choose a different name" }] }
```

* A revision holds at most 50 checkpoints, which bounds every history read. Naming a 51st is 409 `conflict` on `field: name` with message `A revision can have at most 50 checkpoints`; the check runs before the duplicate check, in the same transaction as the insert.
* **Response.** 201:

```json
{ "name": "Before import", "created_at": "2026-12-17T18:00:00.123Z" }
```

* **Storage.** Migration `0009_profile_checkpoints.sql` adds `profile_checkpoints(revision_id, name, created_at)`: `STRICT`, primary key `(revision_id, name)`, a foreign key to `profile_revisions(id)` with no cascade, and no `user_id` column (design §5.0). Ownership is checked through `profile_revisions.user_id`. User hard delete removes that user's checkpoints (by subselect on `revision_id`) before their revisions.

### 8.6 Required checks

* Each route: anonymous (401), password-gated (403), admin (403), another member's `revision_id` (404), missing or mismatched member header (409 on `member`), cross-origin `POST` (403).
* Snapshot version unknown or out of step with its column (500).
* Restore: rollback on a failure mid-transaction, stale `current_revision_id` (409), repeat restore (`restored: false`), a manual pair keeps `current_entry_id` and leaves `restored_entry_id` inactive, incompatible pair (400), unresolved conflict (400), and saved documents byte-identical before and after.
* Hard delete removes only the target member's checkpoints and revisions.

## 9. Phase 9 routes

Section management, reorder and profile entry flags. The request and response shapes for MCP writes are in `profile-write.v1.md`. All routes are `session`, role `user`, require the member header and are not gate exempt.

| Method and path | Success | Failures |
| --- | --- | --- |
| `POST /profile/sections` | 201 | 400, 401, 403, 409 |
| `PUT /profile/sections/{section_id}` | 200 | 400, 401, 403, 404, 409 |
| `DELETE /profile/sections/{section_id}?expected_version=N` | 204 | 400, 401, 403, 404, 409 |
| `PUT /profile/section-order` | 200 | 400, 401, 403, 404, 409 |
| `PUT /profile/sections/{section_id}/entry-order` | 200 | 400, 401, 403, 404, 409 |

Every route can also return 413, 421, 500 and a cross-origin 403. An unknown, malformed, deleted or another member's ID is 404 `not_found`. Each write and its revision (`created_by: user`, the rules of section 4.2) share one transaction. Browser writes have no idempotency key and do not count against `WRITE_RATE`.

**Credential re-check.** From Phase 9 these operations check the credential again inside their write transaction, before any target is read. The handlers as built check it only in middleware.

* `POST /profile/sections`, `PUT /profile/sections/{section_id}`, `DELETE /profile/sections/{section_id}`
* `PUT /profile/section-order`, `PUT /profile/sections/{section_id}/entry-order`
* `PUT /profile/basics`
* `POST /profile/sections/{section_id}/entries`, `PUT /profile/entries/{entry_id}`, `DELETE /profile/entries/{entry_id}`

In this order: a session that is gone or expired, or an account that is gone or disabled, is 401 `unauthorized`; then `must_change_password` is 403 `forbidden` (`errors.v1.md` section 4); then a role other than `user` is 403 `forbidden`. Nothing is written. Restore and checkpoints (sections 8.4 and 8.5), document export and token routes are not changed by this contract.

Introductions are summary variants and are saved through `PUT /profile/basics` (section 4.2), which keeps replacing the list: a variant left out is deleted. Grouped skills are `skill` entries and need no route.

### 9.1 `POST /profile/sections`

Adds a custom section. Request: `{ "title": "Conference Talks" }`. Title, slug, `entry_type`, placement and the creation-only 50-section cap follow `profile-write.v1.md` section 3.2. Passing the cap is 400 `invalid_input` on `field: title`. Response: 201 with the section in the shape of section 4.1, `entries: []`.

### 9.2 `PUT /profile/sections/{section_id}`

Renames, hides or shows a standard or custom section. Request, all required: `{ "expected_version": 1, "title": "Experience", "is_hidden": false }`. `slug`, `entry_type`, `is_custom` and `sort_order` never change here. A stale version is 409 `conflict` on `field: expected_version` ("section changed since you loaded it"). An equal request writes nothing and keeps the version. Response: 200 with the section and its live entries.

### 9.3 `DELETE /profile/sections/{section_id}?expected_version=N`

Soft-deletes an empty custom section. Checks in order:

1. The section exists (404).
2. It is custom; a standard section is 400 `invalid_input` on `field: section_id` ("standard sections cannot be deleted").
3. The version matches (409 on `expected_version`).
4. It has no live entry; otherwise 409 `conflict` on `field: section_id` ("section still has entries").

`deleted_at` is set and `version` rises by 1. The row is kept, so its slug stays reserved and a later restore can bring the section back.

### 9.4 Reorder

Both reorder routes take the complete new order, plus the ID and version of each row that moves or is renumbered:

```json
{
  "order": ["01960a3e-9000-7b00-8000-000000000202", "01960a3e-9000-7b00-8000-000000000201", "01960a3e-9000-7b00-8000-000000000203"],
  "moved": [
    { "id": "01960a3e-9000-7b00-8000-000000000202", "expected_version": 2 },
    { "id": "01960a3e-9000-7b00-8000-000000000201", "expected_version": 7 }
  ]
}
```

* The scope is every live section of the member (hidden ones included), or every live entry of the section in the path. `order` has no length cap.
* A row **moves** when its position in `order` differs from its position now (`sort_order`, then `id`). It is **renumbered** when its new position, counted from `0`, differs from its stored `sort_order`. `moved` must list every row that does either, so shifted neighbors are listed, and so is a row that stays in place but sits after a gap or in a tie.
* Checks in order, all before any write:
  1. Shape: no ID twice in either list, and each `moved.id` is in `order` (400 `invalid_input`).
  2. Every ID is a live row in the scope (404).
  3. `order` holds every live row in the scope; otherwise 409 `conflict` on `field: order` (a row was added since the page loaded).
  4. Every `moved` item has the current version, whether or not it still moves; otherwise 409 `conflict` on `field: moved.expected_version` with its `index`, listing all stale items.
  5. Every row that moves or is renumbered is in `moved`; otherwise 409 `conflict` on `field: order`.
* Any failure moves nothing. An `order` equal to the current order writes nothing. Otherwise each renumbered row's `sort_order` becomes its position and its `version` rises by 1. No other row is written, so no row changes without a version check. Restore and deletion can leave gaps or ties: with stored values `0, 1, 3`, swapping the first two also renumbers the third to `2`, so all three are listed.
* A row whose version changed for another reason (a text edit) blocks a reorder only if it is in `moved`.
* Response: 200 with `{ "items": [ { "id", "sort_order", "version" } ] }` for every row in the scope, in the new order.

### 9.5 Stale reorder example

An agent renamed the second section, so it is at version 2. The page, loaded earlier, swaps it with the first and sends version 1:

```http
409 Conflict

{
  "code": "conflict",
  "message": "Your profile changed since you loaded it",
  "details": [{ "index": 0, "field": "moved.expected_version", "message": "changed since you loaded it" }]
}
```

No section moves. The SPA reads `GET /profile` again.

## 10. Phase 10 routes (browser tailoring editor and saves)

Browser resume create, copy, append and restore, plus the `localStorage` draft contract. All four routes are `session`, role `user`, require `X-Chitragupta-Member` (section 1), are not gate exempt, are wrapped by `CrossOriginProtection` and return `Cache-Control: no-store`. Browser document writes do not count against MCP `WRITE_RATE`.

| Method and path | Success | Failures |
| --- | --- | --- |
| `POST /documents` | 201 | 400, 401, 403, 404, 409 |
| `POST /documents/{document_id}/copy` | 201 | 400, 401, 403, 404, 409 |
| `POST /documents/{document_id}/revisions` | 200 | 400, 401, 403, 404, 409 |
| `POST /documents/{document_id}/revisions/{version}/restore` | 200 | 400, 401, 403, 404, 409 |

Every route can also return 413, 421, 500 and a cross-origin 403. A signed-in `admin` gets 403 `forbidden`. An unknown, malformed or another member's `document_id`, or a missing `base_version` or restore `version`, is 404 `not_found`. Before Phase 12, a document whose `kind` is not `resume` is 400 `invalid_input` on `field: document_id` ("is not a resume"); from Phase 12 all four routes also handle `kind: "cover_letter"` (section 12).

### 10.1 Storage additions (Phase 10)

Migration `0010_document_revision_save_metadata.sql` adds three nullable columns to `document_revisions`:

* `request_key TEXT` (browser per-attempt retry key; `NULL` for MCP and pre-Phase 10 revisions), with a partial index `document_revisions_request_key ON document_revisions(request_key) WHERE request_key IS NOT NULL`.
* `request_hash TEXT` (lowercase hex SHA-256 of the canonical request; `NULL` when `request_key` is `NULL`).
* `theme_overrides_json TEXT CHECK (theme_overrides_json IS NULL OR json_valid(theme_overrides_json))` (explicit theme overrides stored per revision; `NULL` on pre-Phase 10 revisions, which fall back to `documents.theme_overrides_json`).

The token-scoped `idempotency_keys` table is not used for browser saves.

### 10.2 Per-attempt retry key and check order

Every browser document write requires `request_key`: a string of 1 to 128 characters from `A-Z a-z 0-9 . _ : -`, generated once per save attempt with `crypto.getRandomValues`.

* **Request hash:** lowercase hex SHA-256 of `<operation>\n<target>\n<RFC 8785 canonical JSON of the decoded body without request_key>`, taken before trimming. `<operation>` is `create`, `copy`, `append` or `restore`; `<target>` is `""` for create, `<document_id>` for copy and append, and `<document_id>:<version>` for restore.
* **Profile ownership rule:** carried units (`refresh*: false`) resolve IDs directly from `base_version` without a live profile lookup, so soft-deleted or removed profile items stay usable in append and copy. For newly added or refreshed units (`refresh*: true`, or `POST /documents` create), every profile lookup (`summary_variant_id`, `section_id`, `entry_id`, `highlight_ids`) is scoped to the signed-in member's `user_id`. An unknown or foreign profile ID always returns 404 `not_found` (indistinguishable from missing). Soft-deleted or removed source conflicts (section 10.4) apply only to rows owned by the signed-in member or IDs proven by `base_version`.
* **Check order inside the single-writer transaction (`InTx`):**
  1. Re-check the session and user credential (section 9): 401 if gone/expired/disabled, 403 if password-gated or wrong role.
  2. Look up `request_key` across the signed-in member's `document_revisions` (joined through `documents.user_id`):
     * Same `request_key` and `request_hash`: rebuild and return `{ outcome, document, revision }` from the originally created revision and the current document head with the operation's success status (201 or 200), and write nothing, even if another revision was appended since.
     * Same `request_key` with a different `request_hash`: 409 `idempotency_key_reused` and write nothing.
  3. Target document exists, belongs to the member and has `kind: "resume"` (before Phase 12; from Phase 12 `copy`, `append` and `restore` also accept `kind: "cover_letter"` per section 12).
  4. `expected_version` equals `documents.version` (append, restore); mismatch is 409 `conflict` on `field: expected_version`.
  5. `base_version` (copy, append) or path `{version}` (restore) exists on the target document (404).
  6. Resolve draft against `base_version` and the signed-in member's live profile, enforcing ownership (404 for unknown/foreign IDs) and source-change checks (section 10.4).
  7. Insert `document_revisions` (`created_by: "user"`, `api_token_id: null`, `request_key`, `request_hash`, `theme_overrides_json`) and update `documents` head in the same transaction.

### 10.3 Browser draft `content` shape

Used by create, copy and append (and reused by Phase 11 preview). One server function resolves the draft into `resume-content.v1` (`resume-content.v1.md` section 2.3).

```json
{
  "basics": {
    "refresh_contact": false,
    "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
    "refresh_introduction": false,
    "headline_override": "Principal Data Engineer",
    "summary_override": "Builds resilient streaming platforms."
  },
  "sections": [
    {
      "section_id": "01960a3e-8000-7a00-8000-000000000101",
      "refresh_title": false,
      "title_override": "Experience",
      "entries": [
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000201",
          "refresh": false,
          "highlight_ids": [
            "01960a3e-a000-7c00-8000-000000000303",
            "01960a3e-a000-7c00-8000-000000000301"
          ],
          "display_style": "full",
          "field_overrides": { "position": "Senior Data Engineer" },
          "highlight_overrides": [
            { "id": "01960a3e-a000-7c00-8000-000000000301", "text": "Cut nightly batch runtime by 79%." }
          ]
        }
      ]
    }
  ]
}
```

* **`basics` (required):**
  * `refresh_contact` (boolean, required; must be `true` on `POST /documents` create). When `true`, `expected_contact` (`{ name, email, phone, location, links, custom }`, the pre-override live profile contact values loaded by the editor) is required so the server can detect contact changes without false positives from unrelated `profile_basics` edits.
  * `summary_variant_id` (UUID, optional; omitted means no summary variant).
  * `refresh_introduction` (boolean, required; must be `true` on create, whenever `summary_variant_id` differs from `base_version`, or whenever `base_version`'s `basics.overrides.headline` is present while `headline_override` is absent from this request, or `basics.overrides.summary` is present while `summary_override` is absent from this request; sending `""` is an active override and does not require a refresh). When `true`, `expected_introduction` (`{ headline, summary? }`, the pre-override live profile Introduction values loaded by the editor) is required for source-change checks.
  * `headline_override` and `summary_override` (optional strings): same length and clearing rules as `save_resume.v1.md` section 2.3.
* **`sections` (required array, max 50, in print order):**
  * `section_id` (UUID, required, unique across `sections`).
  * `refresh_title` (boolean, required; must be `true` for a section not in `base_version` or when `base_version`'s section `overrides.title` is present while `title_override` is absent from this request). When `true`, `expected_section_title` (the pre-override live profile section `title` loaded by the editor) is required for source-change checks.
  * `title_override` (optional string, 1 to 200 trimmed single line; `""` is 400 `invalid_input`).
  * `entries` (required array, max 200, in print order):
    * `entry_id` (UUID, required, unique across the whole resume). A newly added entry (`entry_id` not in `base_version`) must be a live entry of the enclosing `section_id`, and a carried entry (`entry_id` in `base_version`) must sit in a section with the same `entry_type` as its section in `base_version`; violating either is 400 `invalid_input` on `content.sections[i].entries[j].entry_id`.
    * `refresh` (boolean, required; must be `true` for an entry not in `base_version`, when adding a highlight not carried in `base_version`, when any overridden attribute (`display_style`, `is_featured`) or field key (in `overrides.fields`) present in `base_version`'s entry `overrides` is absent from the corresponding field (`display_style`, `is_featured`, `field_overrides`) of this request, or when a highlight in `base_version`'s `overrides.highlights` stays selected and has no item in `highlight_overrides`). A highlight is selected when `highlight_ids` lists it, or when `highlight_ids` is omitted and the base entry carries it. Deselecting an overridden highlight needs no refresh: the highlight and its override are left off the new revision, even if the entry's profile source has been soft-deleted. When `true`, `expected_entry` (`{ display_style, is_featured, data }`, the pre-override live profile entry values loaded by the editor) is required for source-change checks (comparing canonical content ensures a profile reorder that only bumps `profile_entries.version` never blocks a save).
    * `highlight_ids` (optional array of UUIDs, max 100, in print order), `display_style` (`work`/`volunteer` only), `is_featured` (`skill` only), `field_overrides` and `highlight_overrides`: same validation rules as `save_resume.v1.md` section 2.3. On a carried entry (`refresh: false`), omitting `highlight_ids` keeps the base revision's carried highlights in carried order (never pulling live profile highlights), any supplied `highlight_ids` item must exist in the base revision's carried highlights for that entry, and `highlight_overrides` IDs are validated against that effective carried highlight selection.
* Breaking any "must be `true`" refresh rule or omitting a required `expected_*` field returns 400 `invalid_input` on that flag or expectation path (for example `content.sections[0].entries[1].expected_entry`).
* The server never stores `expected_contact`, `expected_introduction`, `expected_section_title` or `expected_entry`; it compares them canonically against the live profile and freezes directly from the live profile or the stored `base_version`.

### 10.4 Source conflicts

For every unit with `refresh_contact`, `refresh_introduction`, `refresh_title` or `refresh` set to `true` (and every unit on `POST /documents` create), the server first verifies profile ownership scoped to the signed-in member's `user_id` (unknown or foreign IDs return 404 `not_found`, never leaking cross-user rows), and then checks the loaded pre-override expectation against the member's live profile inside the write transaction:

* `content.basics.contact`: canonical `expected_contact` differs from live `profile_basics` contact fields.
* `content.basics.introduction`: `summary_variant_id` is absent from live `profile_basics.summary_variants` **and** was carried by `base_version` (proving prior ownership; otherwise an absent `summary_variant_id` returns 404 `not_found`), or canonical `expected_introduction` differs from what the live profile resolves for `summary_variant_id` (including `basics.title` when the variant has no headline).
* `content.sections[i].title`: the member's own `profile_sections` row was soft-deleted, or `expected_section_title` differs from live section `title`.
* `content.sections[i].entries[j]`: the member's own `profile_entries` row was soft-deleted, or canonical `expected_entry` differs from live `{ display_style, is_featured, data }`. When an entry is refreshed (`refresh: true`), any highlight carried by `base_version` that was deleted from the live entry is dropped along with its `highlight_overrides` item (`resume-content.v1.md` section 2.3), while an unknown highlight ID never carried by `base_version` returns 404 `not_found`.

If one or more checks fail, the server writes nothing and returns 409 `conflict` listing every changed item:

```http
409 Conflict

{
  "code": "conflict",
  "message": "Your profile changed since the editor loaded it",
  "details": [
    { "field": "content.basics.contact", "message": "profile contact details changed since you loaded them" },
    { "field": "content.sections[0].entries[1]", "message": "profile entry changed since you loaded it" }
  ]
}
```

The document head does not move. The editor reloads `GET /profile`, keeps the draft, shows the updated profile text for review, and the user saves again as the same next version (with a new `request_key`) or removes the item. Unrelated profile edits never block a save.

### 10.5 Routes

All four routes return a browser document write result `{ "outcome", "document", "revision" }`:

* `outcome`: `"created"`, `"copied"`, `"appended"` or `"restored"` (a browser-specific enum separate from `save_resume.v1.md` section 4).
* `document`: the document head in the shape of `save_resume.v1.md` section 7.1.
* `revision`: the revision metadata in the shape of `save_resume.v1.md` section 7.2 (`created_by: "user"`, `api_token_id: null`, `api_token_name: null`).

Validation and untrusted-text rules for `title`, `company`, `role` and `jd_text` follow `save_resume.v1.md` section 2.1 (200-character trimmed single line for `title`, `company` and `role`; 65,536-byte UTF-8 cap with CRLF normalization for `jd_text`, never logged, never rendered as HTML and never passed to templates).

* **`POST /documents` (create, 201):**
  * Request: `{ request_key, title, company?, role?, jd_text?, theme_overrides?, content }`. `title` is required; omitted `company`, `role` or `jd_text` defaults to `""`.
  * Creates a new resume on the built-in `resume-classic` latest version with `theme_overrides_json: "{}"` (or from Phase 11, the supplied `theme_overrides` merged into `theme_snapshot_json`, section 11.3) and `outcome: "created"`. All units resolve from the live profile; `source_profile_revision_id` is the member's latest profile revision (or `null` if none).
* **`POST /documents/{document_id}/copy` (copy, 201):**
  * Request: `{ request_key, base_version, title, company?, role?, jd_text?, template_version?, theme_overrides?, content }`. `title` is required; omitted `company`, `role` or `jd_text` defaults to `""` (nothing is copied from the source head's `jd_text`).
  * Creates a new resume (`outcome: "copied"`) using `base_version`'s `template_id`, `template_version` and `theme_overrides_json` (falling back to head `theme_overrides_json` if `NULL`) when `template_version` and `theme_overrides` are omitted, reusing `base_version`'s `theme_snapshot_json`. From Phase 11 (section 11.3), supplying `template_version` or `theme_overrides` overrides those defaults and re-merges `theme_snapshot_json` from the resolved template version's default theme and effective overrides. Carries frozen text from `base_version`; source document is unchanged.
* **`POST /documents/{document_id}/revisions` (append, 200):**
  * Request: `{ request_key, base_version, expected_version, title, company?, role?, jd_text?, template_version?, theme_overrides?, content }`. `title` is required; omitted `company` or `role` defaults to `""` (so clearing them in the draft always clears them on the saved head). On a normal append (`base_version == expected_version`), omitted `jd_text` keeps the head's `jd_text` and a supplied value replaces it.
  * Appends revision `expected_version + 1` (`outcome: "appended"`). Carries frozen text from `base_version`.
  * **Normal append template and theme (`base_version == expected_version`):** when `template_version` and `theme_overrides` are omitted, keeps the document head's current `template_id`, `template_version` and `theme_overrides_json` (the head's template version never auto-upgrades on save); from Phase 11 (section 11.3), supplying `template_version` or `theme_overrides` updates the head and revision accordingly, and freezes `theme_snapshot_json` from the resolved template version's default theme merged with the effective `theme_overrides_json`.
  * **Stale save (`base_version < expected_version`):** when the user chooses "Save mine as vN+1" after comparing against a newer version, the new revision takes `title`, `company` and `role` from the request, and defaults `template_id`, `template_version` and `theme_overrides_json` (falling back to head if `NULL`) from `base_version`, reusing `base_version`'s `theme_snapshot_json` when both `template_version` and `theme_overrides` are omitted. From Phase 11 (section 11.3), supplying `template_version` or `theme_overrides` overrides those defaults and re-merges `theme_snapshot_json`. In either case, the document head's `template_id`, `template_version` and `theme_overrides_json` update to match the new revision. `documents.jd_text` stays as on the current head: `jd_text` must be omitted when `base_version < expected_version` (supplying `jd_text` on a stale append is 400 `invalid_input` on `field: jd_text`).
  * A stale `expected_version` returns 409 `conflict`:

```http
409 Conflict

{
  "code": "conflict",
  "message": "The document changed since you loaded it",
  "details": [{ "field": "expected_version", "message": "document changed since you loaded it" }]
}
```

* **`POST /documents/{document_id}/revisions/{version}/restore` (restore, 200):**
  * Request: `{ request_key, expected_version }`.
  * Appends revision `expected_version + 1` (`outcome: "restored"`), copying `content_json`, `content_schema_version`, `template_id`, `template_version`, `theme_overrides_json` (falling back to head if `NULL`), `theme_snapshot_json` and `source_profile_revision_id` from `{version}`. Updates head `title`, `company` and `role` from the restored revision's frozen `content.document`, updates head template and theme overrides, and leaves `documents.jd_text` unchanged.

### 10.6 Example exchanges

**Reorder-only append after a profile edit:** version 1 is `fixtures/resume-content.v1/create.json`, and entry `…0201` was edited in the profile afterwards. The browser swaps the order of `…0203` and `…0201` while keeping section `…0104` (entry `…0205`) intact and setting all `refresh*` flags to `false` (`fixtures/browser_documents/reorder-only.request.json`):

```http
POST /api/v1/documents/01960a40-2000-7000-8000-000000000801/revisions
X-Chitragupta-Member: 01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e60

{
  "request_key": "req-reorder-01",
  "base_version": 1,
  "expected_version": 1,
  "title": "Acme Corp - Senior Data Engineer",
  "company": "Acme Corp",
  "role": "Senior Data Engineer",
  "content": {
    "basics": {
      "refresh_contact": false,
      "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
      "refresh_introduction": false
    },
    "sections": [
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000101",
        "refresh_title": false,
        "entries": [
          { "entry_id": "01960a3e-9000-7b00-8000-000000000203", "refresh": false },
          { "entry_id": "01960a3e-9000-7b00-8000-000000000201", "refresh": false }
        ]
      },
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000104",
        "refresh_title": false,
        "entries": [
          { "entry_id": "01960a3e-9000-7b00-8000-000000000205", "refresh": false }
        ]
      }
    ]
  }
}
```

Response: `200 OK` with `outcome: "appended"`, `document.version: 2`, `revision.version: 2`, `revision.source_profile_revision_id: null`, and frozen content matching `fixtures/browser_documents/reorder-only.content.json` (every carried field and highlight text byte-identical to `fixtures/resume-content.v1/create.json`).

**Lost response retry:** the connection drops before the browser reads the `200 OK` above, and an agent meanwhile appends version 3. When the browser resends the exact stored request with `"request_key": "req-reorder-01"`, the server matches `request_key` and `request_hash` before checking `expected_version`, writes no revision, and returns `200 OK` with `outcome: "appended"`, `document.version: 3` (current head) and `revision.version: 2` (the revision originally created by `req-reorder-01`).

**Reused retry key with a different payload:** sending `"request_key": "req-reorder-01"` with a changed `title`:

```http
409 Conflict

{
  "code": "idempotency_key_reused",
  "message": "This request key was already used with a different request"
}
```

### 10.7 Local draft storage contract (`localStorage`)

Unsaved editor drafts live only in the browser's `localStorage` (plain HTTP has no `navigator.locks` or `crypto.randomUUID()`, so IDs use `crypto.getRandomValues`).

* **Keys:**
  * Draft: `chitragupta.draft.<user_id>.<draft_id>` (`<draft_id>` is a 32-hex-character random ID).
  * Sign-out epoch: `chitragupta.signout.<user_id>` (monotonic token written on explicit sign out).
* **Stored JSON record:** `{ schema_version: 1, draft_id, user_id, writer_tab_id, claimed_at, signout_epoch, operation, document_id, source_document_id, base_version, expected_version, draft_generation, updated_at, metadata, content, pending_request }`.
  * `operation` is `"create"`, `"copy"` or `"append"`. For `"create"`, `document_id`, `source_document_id`, `base_version` and `expected_version` are `null`. For `"copy"`, `document_id` is `null` and `source_document_id` + `base_version` identify the source revision being copied (so a recovered copy draft never saves into the source document). For `"append"`, `source_document_id` is `null` and `document_id`, `base_version` and `expected_version` identify the target document and versions.
  * `draft_generation` is a monotonic integer incremented on every local edit and persisted with every draft write so reopened tabs can compare it against `pending_request.draft_generation`.
  * `updated_at` is an ISO 8601 time that is strictly later on every write of a record, even within one millisecond.
  * `metadata` is the editor's `{ title, company, role, jdText }`. `content` is the rest of the editor's draft (the selection, the overrides and the refresh flags). It is not the section 10.3 request body, which carries live profile values that a draft never holds.
  * `opened_jd_text` (optional) is the job description the editor opened the draft on. A recovered `"append"` draft measures its `jdText` edit from it, so a job description that changed on the head since is not read as the member's edit.
* **Tab ownership, claim and forking:** each tab generates a fresh `writer_tab_id` in memory on every page load (never stored in `sessionStorage`, which browsers clone when a tab is duplicated).
  * **Distinct draft key per editing session:** a tab never writes into a draft key created by another tab. When a user opens a recovered draft from the picker, the tab immediately forks on Open (before any edit or pending-request replay), allocating a fresh `draft_id` with its own `writer_tab_id` and `claimed_at`, copying the complete source record including `pending_request`, and recording `recovered_from: { draft_id, writer_tab_id, draft_generation, updated_at }`. Two live tabs opening or editing the same draft therefore never race on the same `localStorage` key and never overwrite an idle live tab's draft. The original `recovered_from.draft_id` record is removed only when the user explicitly discards it or after the forked draft saves cleanly and the original record's `writer_tab_id`, `draft_generation` and `updated_at` all still match `recovered_from`. Any write by the original tab since Open, including starting or settling a save that changes `pending_request`, therefore keeps the original.
  * **After a clean save:** the saved draft is finished. A later change starts a new draft under a new `draft_id` without `recovered_from`, and an edit that changes nothing stores no draft.
  * **Writing an active draft:** before every write to `chitragupta.draft.<user_id>.<draft_id>`, the tab reads `chitragupta.signout.<user_id>` and the current draft record. If the sign-out marker differs from the tab's `signout_epoch`, the tab aborts the write and clears in-memory draft state. If the stored record exists with a different `writer_tab_id`, the tab allocates a new `draft_id` and writes under the new key. Immediately after writing, the tab re-reads `chitragupta.signout.<user_id>`; if sign out raced with the write, the tab deletes the key it just wrote and clears in-memory state.
* **Recovery picker:** opening a document scans `chitragupta.draft.<user_id>.*` for `"append"` drafts matching `document_id`; opening the Copy flow or New Resume screen scans `"copy"` drafts (matching `source_document_id` or all copies, clearly labelled as a copy) and `"create"` drafts. Any record whose `signout_epoch` differs from the current `chitragupta.signout.<user_id>` marker is deleted and excluded during recovery. When more than one draft exists, the editor offers a picker showing title, operation, `base_version` and `updated_at`, with Open and Discard actions. Another user signing in on the same browser only scans their own `<user_id>` prefix and is never offered another member's drafts.
* **Pending request replay and cleanup:** before sending a save, the editor writes `pending_request` (`{ operation, target, body, draft_generation, unsaved_jd_text? }`) into the draft record. `unsaved_jd_text: true` marks a stale save whose job description change was left out of `body`, so a replay after a reload still keeps the draft.
  * Network error, lost response, 5xx, 401, password-gate 403 or member-mismatch 409 keeps `pending_request`. While `pending_request` is set, the editor replays that exact request before any new save; edits typed afterwards increment `draft_generation` and stay unsaved.
  * Success (200/201) clears `pending_request`, sets `operation` to `"append"`, sets `document_id` to `document.id` and `source_document_id` to `null` (for `create` and `copy`), and advances both `base_version` and `expected_version` to `revision.version` (never `document.version`, so a replayed save after a concurrent append still triggers stale-save compare on the next save). If this was a stale save (`base_version < expected_version`) whose draft had an unsaved `jd_text` change (omitted from the stale append to keep the head's `jd_text`), the draft is kept in `localStorage` against the newly saved revision with only that unsaved `jd_text` edit remaining, even when `draft_generation` matches `pending_request.draft_generation`, so the user can explicitly save or discard it on the new head. Otherwise, if `draft_generation` still matches `pending_request.draft_generation`, the draft is removed from `localStorage`; if newer edits were typed while the save was in flight, they remain as a draft on `revision.version`.
  * Any other 4xx (`invalid_input`, `not_found`, `idempotency_key_reused`, `conflict` on `expected_version` or source) clears `pending_request` and keeps the draft open for user action.
  * **Resuming a new or copied resume:** opening New Resume, or Copy of the same source revision, takes up a `create` or `copy` draft that still has a `pending_request` (forking it as on Open), so an unanswered save is replayed under its own `request_key` instead of being sent again under a new one. The member can save or discard it. When that request is answered, other drafts holding the same `request_key` are removed unless edited since it was built; Discard removes all of them.
  * **Late responses:** each request is tagged with a monotonic client `attempt_id` and `member_id`; a response arriving after discard, sign-out, member switch or a newer attempt is ignored.
* **Sign out vs session expiry:** explicit sign out warns when any `chitragupta.draft.<user_id>.*` key exists, or when this page holds an unsaved draft that storage refused (an unstored draft in another tab cannot be seen, so it does not warn). The drafts are cleared once the server has ended the session, never after a failed sign-out request. Clearing runs in order: (1) broadcast a sign-out signal on a same-origin `BroadcastChannel` (`chitragupta.auth`) so active tabs immediately stop autosaving and clear in-memory drafts even if storage writes fail (a broadcast that fails does not stop the remaining steps), (2) delete all `chitragupta.draft.<user_id>.*` keys, (3) write a new `chitragupta.signout.<user_id>` epoch (catching `QuotaExceededError` rather than aborting), and (4) unconditionally run a final deletion sweep of `chitragupta.draft.<user_id>.*`. Other tabs also listen to `window`'s `storage` event for `chitragupta.signout.<user_id>` as a fallback, and a tab that hears either signal deletes its own draft key as well as its in-memory draft.
  * **Accepted limit:** there is no acknowledgement between tabs, so one draft can survive sign out when all of these happen: writing the new epoch fails, another tab writes its draft after the sweeps (browsers may share `localStorage` between tabs with a delay), and that tab never processes the signal (for example it closes or crashes first). The surviving `chitragupta.draft.<user_id>.*` record holds that member's unsaved draft, including the job description, overrides and any pending request body. It stays readable to anyone with access to this browser profile, and because the epoch did not change, the same member is offered it again after signing in. Another member is never offered it. Session expiry (401) leaves all drafts untouched so signing back in recovers them; drafts have no automatic expiry (on a shared device, members should sign out explicitly to clear local drafts).
* **Storage blocked or full:** `QuotaExceededError` or `SecurityError` shows an "Autosave is off" notice (stating that edits and any pending retry survive only while the tab stays open, and to check saved versions after reopening). Saving continues normally using in-memory `pending_request` state; the editor never silently evicts another draft.

### 10.8 Required checks

* Each route: anonymous (401), password-gated (403), admin (403), unknown or foreign `document_id` (404), unknown or foreign profile IDs (404), non-resume document kind (400), wrong-section or wrong-`entry_type` entry (400), missing or mismatched member header (409 on `member`), cross-origin `POST` (403), and credential re-check inside the write transaction.
* Cross-user retry isolation: another member sending the same `request_key` never replays or collides with the first member's revision.
* Reorder-only append after a profile edit keeps carried text byte-identical (`fixtures/browser_documents/reorder-only.request.json`, `fixtures/browser_documents/reorder-only.content.json`).
* Stale head (`expected_version` 409), source conflict (409 listing each changed unit, and reorder-only profile version bumps do not trigger 409), reused retry key (`idempotency_key_reused` 409), and lost-response exact replay (200 returning original `revision.version` without creating a second revision).
* Local draft tests: two tabs editing or recovering the same document never overwrite each other's key, sign out racing a tab write leaves no draft behind, and sign out still deletes drafts when writing the epoch marker throws `QuotaExceededError`.

## 11. Phase 11 routes (live preview, fonts and theme controls)

Live multi-page SVG preview, available font listing, browser theme overrides and opt-in template version updates. Both new routes are `session`, role `user`, require `X-Chitragupta-Member` (section 1), are not gate exempt and return `Cache-Control: no-store`. `POST /documents/preview` is wrapped by `CrossOriginProtection`. Preview requests do not consume `RENDER_RATE` (no separate preview rate limit unless Phase 11 measurement shows a need) and never write to SQLite.

| Method and path | Auth | Role | Gate exempt | Success | Failures |
| --- | --- | --- | --- | --- | --- |
| `POST /documents/preview` | `session` | user | no | 200 | 400, 401, 403, 404, 409, 500, 503 |
| `GET /fonts` | `session` | user | no | 200 | 401, 403, 409, 500 |

Every route can also return 413, 421 and a cross-origin 403 (on `POST`). A signed-in `admin` gets 403 `forbidden`.

### 11.1 `POST /documents/preview`

Compiles an unsaved browser resume draft (or an existing revision with proposed theme or template-version changes) into SVG pages through `chitragupta sandbox-exec` and returns them in JSON without storing any revision or artifact.

**Request body:**

```json
{
  "draft_id": "a1b2c3d4e5f60718293a4b5c6d7e8f90",
  "document_id": "01960a40-2000-7000-8000-000000000801",
  "base_version": 2,
  "title": "Acme Corp - Senior Data Engineer",
  "company": "Acme Corp",
  "role": "Senior Data Engineer",
  "template_version": 2,
  "theme_overrides": {
    "page": { "margins_mm": { "top": 14, "bottom": 14 } },
    "fonts": { "body": "Inter", "heading": "IBM Plex Serif", "size_pt": 10 },
    "colors": { "accent": "#1e3a5f" },
    "layout": { "company_grouping": true }
  },
  "content": { "...same shape as section 10.3..." }
}
```

* `draft_id` (string, required): 1 to 128 characters from `A-Z a-z 0-9 . _ : -`. Identifies the browser tab's active draft so latest-wins cancellation scopes to `(user_id, draft_id)` only and never cancels another tab's preview.
* `document_id` (UUID, optional) and `base_version` (integer >= 1, optional): must be supplied together or both omitted (supplying only one is 400 `invalid_input` on the missing or unexpected field). Omit both when previewing a new unsaved document. When supplied, `document_id` must name one of the member's `resume` documents (before Phase 12; from Phase 12 `kind: "cover_letter"` is also supported per section 12; unknown or foreign is 404 `not_found`), and `base_version` must exist on it (404 `not_found`).
* `title` (string, required): trimmed single line, 1 to 200 characters. `company` and `role` (optional strings): trimmed single lines, at most 200 characters, defaulting to `""`. `jd_text` is never accepted on preview (unknown key is 400 `invalid_input`).
* `template_version` (integer >= 1, optional): allowed only when `document_id` (and `base_version`) is supplied; supplying `template_version` without `document_id` is 400 `invalid_input` on `template_version`. When omitted, uses `base_version`'s template version (when `document_id` is set) or the latest built-in `resume-classic` version (when creating). When supplied, selects that version of the same template (allowing before/after preview when a template update is available); an unknown version is 404 `not_found`.
* `theme_overrides` (object, optional): partial theme (`template-data.v1.theme.schema.json#/$defs/partial_theme`). When omitted, uses `base_version`'s `theme_overrides_json` (falling back to head `theme_overrides_json` if `NULL`) or `{}` for a new resume. When supplied, `{}` clears overrides to the template default and a non-empty object replaces the entire overrides object. Merged with the selected template version's default theme and validated against the full theme schema and available font families (`template-data.v1.md` section 3.2–3.3). One exception to the merge: with `document_id` set and both `theme_overrides` and `template_version` omitted, the preview keeps `base_version`'s frozen theme snapshot, as a copy or stale save does. Both `fonts.body` and `fonts.heading` of the **merged** theme are checked even when `theme_overrides` is omitted (catching a custom font removed from `CUSTOM_FONTS_DIR` after an earlier save); a missing font family returns 400 `invalid_input` on `theme_overrides.fonts.body`/`heading` (or `theme.fonts.body`/`heading` when inherited) naming the missing font.
* `content` (object, required): exact browser draft shape of section 10.3, resolved by the **same server resolve function** as browser save in a single read snapshot (`Store.View`) so SVG preview and PDF export receive identical `data.json` and `theme.json` inputs.
* **Source conflicts:** if any unit with `refresh*` set to `true` (or any unit on a new resume) changed since the editor loaded it (section 10.4), preview returns 409 `conflict` listing every changed item. The editor keeps the last good preview pages marked out of date and lists the changes.

**Admission control and cancellation (limits kept after the Phase 11 measurement, `system_design.md` section 7.3):**

1. **Debounce:** the browser debounces preview requests by 300 ms after an edit.
2. **Latest wins per `(user_id, draft_id)`:** when a new valid preview request arrives for a `(user_id, draft_id)` that already has a queued or compiling preview and the replacement can be admitted, the server immediately cancels the older request's context. A queued preview is removed from the preview queue and the replacement takes its place in the queue (keeping the same queue position); a compiling preview's `sandbox-exec` Typst subprocess is killed immediately so its render worker slot is released without waiting for it to finish, and the replacement runs on a free worker or queues if the preview queue has space. If the older request is compiling, no worker is free and the preview queue is full, the new request returns `503 busy` (item 4) without cancelling the older request. If the older request's HTTP connection is still open, the superseded request returns `409 conflict` with `details: [{ "field": "draft_id", "message": "preview superseded by a newer request" }]`. The browser ignores superseded responses. A preview from another tab (different `draft_id`) is never cancelled.
3. **Per-user cap and response write bound:** at most **2** active previews per user at once, held from admission until the handler returns and its response buffer is released. Only a replaced `(user_id, draft_id)` request that is still queued or compiling (not yet writing its response) is exempt from double-counting; if the prior request has already started writing its response, it keeps its slot until the write finishes or its 30-second write deadline fires, so a new request for that `draft_id` consumes the second slot (or returns `503 busy` if both slots are occupied). Each preview response write is bounded by a 30-second write deadline so a slow reader cannot accumulate unbounded SVG buffers in server memory. Exceeding the cap returns `503 busy` with `Retry-After` and `details: [{ "retry_after_s": N }]`.
4. **Separate preview queue and export priority:** waiting previews use their own bounded queue of capacity `max(1, floor(RENDER_QUEUE / 2))` (default 4 when `RENDER_QUEUE = 8`, and still 1 when `RENDER_QUEUE = 1`), counted apart from the export queue (`RENDER_QUEUE`). Whenever a render worker frees up, any waiting PDF export is dequeued ahead of waiting previews, so queued previews never starve or cause `busy` on an export. A full preview queue returns `503 busy` with `Retry-After` and `details: [{ "retry_after_s": N }]`; this includes a replacement for a compiling same-draft preview when no worker is free (see item 2), while a queued same-draft replacement reuses the old queue place and is not refused for capacity. There is no separate preview rate limit: tight-loop `draft_id` replacement stays within the member's own slots.

**SVG compilation, size counting and response:**

* Compiles through `chitragupta sandbox-exec` using `typst compile --format svg` to numbered page files (`page-{p}.svg`) in a fresh per-compile temp root (removed on return, including on cancellation or timeout). Uses the same `--ignore-system-fonts`, `--font-path`, empty read-only `--package-path` and `--package-cache-path`, `--jobs 2`, and `RENDER_TIMEOUT` / `RENDER_MEM_MB` limits as PDF export.
* **Multi-page size counting:** after Typst exits 0, the renderer lists all generated `page-*.svg` files in numeric page order (`1..N`) and sums their raw byte sizes via `os.Stat` **before reading any file into memory**. If the sum exceeds 20 MB (`MaxArtifactBytes = 20,971,520` bytes) — or if any page hits `SIGXFSZ` — the renderer removes the temp directory without reading the files and returns `500 render_failed` with `details: [{ "category": "output_too_large" }]`. Other compile failures map to the remaining compile `render_failed` categories in `render_document.v1.md` section 6 (`timeout`, `memory_limit`, `template_error`, `missing_binary`; `missing_font` is rejected earlier with 400 `invalid_input`).
* **Success (`200 OK`, `Cache-Control: no-store`):**

```json
{
  "pages": [
    "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 612 792\">...</svg>",
    "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 612 792\">...</svg>"
  ],
  "page_count": 2,
  "theme": {
    "theme_version": 1,
    "page": { "paper": "us-letter", "margins_mm": { "top": 14, "right": 15, "bottom": 14, "left": 15 } },
    "fonts": { "body": "Inter", "heading": "IBM Plex Serif", "size_pt": 10 },
    "colors": { "text": "#1a1c1e", "accent": "#1e3a5f" },
    "layout": { "company_grouping": true }
  },
  "template_default_theme": {
    "theme_version": 1,
    "page": { "paper": "us-letter", "margins_mm": { "top": 15, "right": 16, "bottom": 15, "left": 16 } },
    "fonts": { "body": "Source Sans 3", "heading": "Source Sans 3", "size_pt": 10.5 },
    "colors": { "text": "#1a1a1a", "accent": "#1f4e79" },
    "layout": { "company_grouping": false }
  },
  "template": {
    "id": "01960a3f-1000-7000-8000-000000000a01",
    "builtin_key": "resume-classic",
    "name": "Classic",
    "version": 2
  }
}
```

* `pages` holds raw UTF-8 SVG strings (not base64) in page order; `page_count` equals `len(pages)`.
* `theme` is the complete resolved theme the preview compiled with. `template_default_theme` is the selected template version's complete default theme (`template_versions.default_theme_json`) independent of the document's `theme_overrides`, so the browser theme panel can show and reset inherited defaults for a pending opt-in before it is saved.
* **Browser rendering rule (`AGENTS.md`, Never):** the SPA converts each SVG string into a `Blob` (`image/svg+xml`) and renders it solely through `<img src={blobUrl}>` on white paper, revoking previous `blob:` URLs on update or unmount. Never inject SVG via `{@html}`, inline `<svg>`, `<object>` or `<iframe>`.
* **Failure UX:** on `503 busy`, `500 render_failed`, `409` source conflict or network error, the editor keeps the last good preview pages marked out of date with a Retry action (or lists changed profile items on source conflict) and never discards draft edits.

**Error examples:**

Superseded preview (older request still connected when a newer preview for the same `draft_id` arrives):

```http
409 Conflict
Cache-Control: no-store

{
  "code": "conflict",
  "message": "Preview was replaced by a newer request",
  "details": [{ "field": "draft_id", "message": "preview superseded by a newer request" }]
}
```

Preview queue full or per-user preview cap reached (PDF exports are still accepted):

```http
503 Service Unavailable
Cache-Control: no-store
Retry-After: 5

{
  "code": "busy",
  "message": "Preview queue is full. Try again shortly",
  "details": [{ "retry_after_s": 5 }]
}
```

Oversized multi-page SVG output (sum of raw SVG files exceeds 20 MB):

```http
500 Internal Server Error
Cache-Control: no-store

{
  "code": "render_failed",
  "message": "The document could not be rendered",
  "details": [{ "category": "output_too_large" }]
}
```

Missing custom font in `theme_overrides`:

```http
400 Bad Request
Cache-Control: no-store

{
  "code": "invalid_input",
  "message": "Some fields are not valid",
  "details": [{ "field": "theme_overrides.fonts.body", "message": "font family \"Garamond Custom\" is not available" }]
}
```

### 11.2 `GET /fonts`

Returns the font families installed on the server's Typst font path (`BUNDLED_FONTS_DIR` plus optional `CUSTOM_FONTS_DIR`, default `/fonts`).

* **Discovery:** discovered once at startup via `typst fonts --ignore-system-fonts --font-path ...` through `sandbox-exec` and cached alongside `font_fingerprint` (which hashes both directories when `CUSTOM_FONTS_DIR` is present). If `CUSTOM_FONTS_DIR` does not exist or contains no font files, the server starts normally with bundled fonts only.
* **Response (`200 OK`, `Cache-Control: no-store`):**

```json
{
  "fonts": [
    { "family": "IBM Plex Serif", "source": "bundled" },
    { "family": "Inter", "source": "bundled" },
    { "family": "Lato", "source": "bundled" },
    { "family": "Newsreader", "source": "custom" },
    { "family": "Source Sans 3", "source": "bundled" },
    { "family": "Source Serif 4", "source": "bundled" }
  ]
}
```

* Sorted alphabetically by `family`. If a custom font shares a family name with a bundled font, the family appears once with `"source": "bundled"`.

### 11.3 Phase 11 extensions to document read, save and draft contracts

* **`GET /documents` and `GET /documents/{document_id}` (section 6):**
  * All five Phase 11 response additions below are **REST-only** (not added to MCP `list_documents`, `get_document`, or `save_resume.v1.outputs.schema.json`, so MCP schemas and pre-Phase 11 idempotent replays remain unchanged):
    * `document.template.latest_version` (integer `>= version`, on both `GET /documents` and `GET /documents/{document_id}`): the newest version of that template on the server. When `latest_version > version`, the UI shows "Update available" with a before/after preview. To avoid self-cancellation on `(user_id, draft_id)` and stay within the per-user cap of 2 even when another tab is open, the before/after comparison issues its two `POST /documents/preview` requests **sequentially** (pinned version first, then `latest_version`) using one ephemeral in-memory `draft_id` generated via `crypto.getRandomValues` (never persisted to `localStorage` for an unedited document).
    * `document.theme_overrides` (object, `{}` when none, on `GET /documents/{document_id}`): the head's explicit `theme_overrides_json`.
    * `revision.theme_overrides` (object, `{}` when none, on `GET /documents/{document_id}`): the requested revision's explicit `theme_overrides_json` (falling back to head if `NULL` on pre-Phase 10 revisions).
    * `revision.template_default_theme` (object, complete `theme.json`, on `GET /documents/{document_id}`): the default theme of `revision.template.version`, used by the browser theme panel for inherited defaults and Reset actions (including when viewing or copying an older revision whose template version differs from head).
    * `revision.toolchain_stale` (boolean, on `GET /documents/{document_id}`): `true` when a stored PDF artifact exists for this revision and its `typst_version` or `font_fingerprint` differs from the current renderer toolchain (design §7.4), else `false`. When `true`, the UI shows an older-toolchain notice and still offers the stored PDF unchanged.
* **Browser save routes (`POST /documents`, `POST /documents/{document_id}/copy`, `POST /documents/{document_id}/revisions`, section 10.5):**
  * Add optional `theme_overrides` (`$defs.partial_theme`): whole-object replacement. On `create`, omitted or `{}` stores `{}`; non-empty stores overrides. On `copy` and `append` (including stale save `base_version < expected_version`), omitted keeps `base_version`'s `theme_overrides_json` (falling back to head if `NULL`), `{}` clears overrides to `{}`, and a non-empty object replaces the entire `theme_overrides` object.
  * Add optional `template_version` (integer `>= 1`, on `copy` and `append` only; unknown key on `create`): omitted keeps `base_version`'s `template_version` (never auto-upgrades); supplied switches the new revision (and document head on `append`) to that version of the same template. Unknown version returns 404 `not_found`.
  * **Re-merging `theme_snapshot_json` and font check:** whenever `theme_overrides` or `template_version` is supplied (or on `create`), the server re-merges `theme_snapshot_json` from the resolved template version's `default_theme_json` and effective `theme_overrides_json`; `copy` and stale save reuse `base_version`'s `theme_snapshot_json` only when both are omitted. On every browser save (after the section 10.2 `request_key` replay check), the server validates the **merged** theme's `fonts.body` and `fonts.heading` against the discovered font list so an inherited removed custom font is also refused with 400 `invalid_input` naming the missing font (`theme_overrides.fonts.body`/`heading` when supplied, or `theme.fonts.body`/`heading` when inherited).
  * **Font list unavailable:** the font check needs the discovered font list. If the server cannot read it, a new save returns 500 `render_failed` with `details: [{ "category": "<category>" }]` (`render_document.v1.md` section 6), or 500 `internal_error` when the renderer cannot categorise the failure, and writes nothing. This is reported after the `request_key` replay check, so a replay still succeeds.
  * Both fields are covered automatically by `request_hash` (section 10.2).
* **Local draft storage (section 10.7):** the draft record persists optional `theme_overrides` and `template_version` alongside `metadata` and `content` so theme edits and a pending template update survive tab reload and stale-save compare.

### 11.4 Required checks and CI timing benchmark

* **Auth and isolation:** anonymous (401), password-gated (403), admin (403), missing or mismatched `X-Chitragupta-Member` (409 on `member`), cross-origin `POST /documents/preview` (403), unknown or foreign `document_id` / `base_version` / `template_version` / profile IDs (404), and `template_version` without `document_id` on preview (400).
* **Admission and cancellation:** full preview queue still accepts and prioritizes PDF exports; per-user preview cap (2, held until handler returns with a 30-second write deadline) returns 503 `busy` with `Retry-After`, including when a prior request for the same `draft_id` is already writing its response; a newer preview for the same `draft_id` cancels an older queued or compiling preview immediately when the replacement can be admitted (a queued preview is replaced in its queue position; a compiling preview is replaced when a worker is free or the preview queue has space), while a compiling-preview replacement with no free worker and a full preview queue returns 503 `busy` without cancelling the older preview; the superseded request returns 409 on `draft_id`; another tab's `draft_id` is never cancelled; `RENDER_QUEUE = 1` still gives a preview queue capacity of 1; sequential before/after template comparison previews render without self-cancellation.
* **Parity, fonts and caps:** SVG preview and PDF export use the same resolve output and match page count; supplying `theme_overrides` or `template_version` on `create`, `copy`, normal `append` or stale save re-merges `theme_snapshot_json`; missing custom font (supplied or inherited after removal from `CUSTOM_FONTS_DIR`) returns 400 naming the missing font on preview and save, and `render_failed` (`missing_font`) naming the font on uncached PDF export; multi-page SVG output exceeding 20 MB returns 500 `render_failed` (`output_too_large`) without reading files into memory; temp directories are removed after success, error, timeout and cancellation.
* **CI timing benchmark:** runs in its own CI step on the `arm64` runner **without `-race`**, with default `RENDER_WORKERS` (2) and nothing else running or queued, compiling a fictional 3-page resume from preview request receipt to complete JSON SVG response: 1 warm-up run followed by 20 sequential runs, asserting **p95 < 500 ms**. Contention, export priority and tight-loop `draft_id` churn are verified in separate unit/integration tests and Phase 11 measurement.

## 12. Phase 12 extensions (cover letters on `/documents`)

Browser cover-letter create, copy, append, restore, preview and local drafts reuse the existing `/documents` routes (sections 10 and 11) and share one retry (`request_key`), theme, template-version, admission and export pipeline across both document kinds. Auth (`session`, role `user`), `X-Chitragupta-Member`, `CrossOriginProtection`, `Cache-Control: no-store` and `documents.kind` dispatch (`cover-letter-content.v1.md` section 4) apply identically.

### 12.1 Kind selection and browser cover-letter `content` shape

* **Cover-letter `content` object:** `{ "markdown": "<string>" }` (`additionalProperties: false`, required `markdown`, UTF-8 up to 65,536 bytes). Because sender contact details are pre-populated into front matter on creation and edited per letter (never bound to live Master Profile rows), cover letters carry no `refresh*` or `expected_*` fields and never return profile source conflicts.
* **Route dispatch by kind:**
  * **`POST /documents` (create, 201):** adds optional `kind` (`"resume"` or `"cover_letter"`, defaulting to `"resume"` when omitted so existing resume callers stay unchanged). Any other value is 400 `invalid_input` on `field: kind`. `request_hash` (section 10.2) covers the full request body without `request_key`, so `kind` is included automatically. When `kind: "cover_letter"`, `content` must match `{ "markdown" }`, the new document uses built-in `cover-letter-classic` latest version, `source_profile_revision_id` is `null`, and the response returns `outcome: "created"` with `document.kind: "cover_letter"`.
  * **`POST /documents/{document_id}/copy` (copy, 201) and `POST /documents/{document_id}/revisions` (append, 200):** dispatch automatically by the stored `documents.kind` (`"resume"` -> section 10.3 `content`; `"cover_letter"` -> `{ "markdown" }`; neither route accepts a `kind` body field). Sending a resume-shaped `content` for a cover letter (or vice versa) returns 400 `invalid_input`. `base_version`, `expected_version`, stale-save compare (`base_version < expected_version` with `jd_text` omitted so head `jd_text` stays unchanged), `request_key` exact-request replay (section 10.2 unchanged), `template_version`, `theme_overrides` and font checks all follow sections 10.2, 10.5 and 11.3 unchanged. `source_profile_revision_id` is `null`.
  * **`POST /documents/{document_id}/revisions/{version}/restore` (restore, 200):** works for both `resume` and `cover_letter`. Copies `content_json`, `content_schema_version`, `template_id`, `template_version`, `theme_overrides_json`, `theme_snapshot_json` and `source_profile_revision_id` verbatim, updates head `title`, `company` and `role` from frozen `content.document`, and leaves head `jd_text` unchanged.
  * **`POST /documents/preview` (preview, 200):** adds optional `kind` (`"resume"` or `"cover_letter"`, defaulting to `"resume"` when `document_id` is omitted; any other value is 400 `invalid_input` on `field: kind`). When `document_id` is omitted and `kind` is `"cover_letter"`, preview uses built-in `cover-letter-classic` latest version. When `document_id` is supplied, dispatches by stored `documents.kind` (if `kind` is also supplied and differs from stored `documents.kind`, returns 400 `invalid_input` on `field: kind`). When `kind` is `"cover_letter"`, parses `content.markdown` with the exact same parser (`cover-letter-content.v1.md`) and `template-data.v1` mapper used by saves and PDF export, compiles SVG pages through `sandbox-exec` under the same per-`(user_id, draft_id)` admission control, and returns `{ pages, page_count, theme, template_default_theme, template }`.
* **Markdown and front-matter rejection errors:** on both save and preview, any invalid front matter or unsupported Markdown construct (`cover-letter-content.v1.md` sections 2 and 3) returns 400 `invalid_input` with `details: [{ "field": "content.markdown", "message": "line <N>: <reason>" }]`. On preview, the editor keeps the last good SVG pages marked out of date and preserves the draft.
* **Unknown stored kind or schema version:** if a stored cover letter has an unrecognized `documents.kind` or `content_schema_version`, read, preview, restore and export return 500 `internal_error`.

### 12.2 Browser editor pre-population and local draft storage

* **New Cover Letter pre-population:** when a member starts a new cover letter in the browser, the SPA reads `GET /profile` and seeds the plain Markdown text box with an initial `---` front-matter block built from `basics` (`sender_name`, `sender_email`, `sender_phone`, `sender_address` from `basics.location`, `sender_monogram` from `basics.custom.monogram`, omitting empty keys and never copying `basics.links`) plus starter `date`, `salutation` and `closing` lines. The member can edit or delete any line without affecting the Master Profile.
* **Local draft record (`localStorage`, section 10.7):** adds optional `kind` (`"resume"` when omitted, or `"cover_letter"`). For `"cover_letter"` drafts, `content` holds `{ markdown }`. Per-tab `writer_tab_id`, fork-on-Open, recovery picker (labelled as Cover Letter vs Resume), `pending_request` replay, sign-out clearing, session-expiry retention and storage-blocked fallback apply identically.
* **Export from the editor:** uses the same two-step flow as resumes (save unsaved edits first, stop on any refusal or line-numbered Markdown error, then `POST /documents/{id}/export` with the exact returned `revision.version`). Download filenames follow `render_document.v1.md` section 5.2 (empty-title fallback `cover-letter.pdf` for cover letters, `resume.pdf` for resumes).

### 12.3 Worked fixtures and required checks

* Fixtures: `fixtures/browser_documents/cover-letter-create.request.json`, `cover-letter-preview.request.json` and `cover-letter-invalid-markdown.error.json`.
* Required checks: auth/role/member/cross-origin matrix on all unified `/documents` routes with `kind: "cover_letter"`; unknown `kind` (400); kind mismatch on preview or wrong `content` shape on copy/append (400); line-numbered rejections (heading, table, raw HTML, malformed front matter, YAML `|`) on save and preview; literal `#`, `@`, colons and Unicode round-trip to SVG and PDF with matching page count; stale-save compare (`base_version < expected_version`), lost-response `request_key` replay, `restore`, `export` and mobile-viewport J4 flow (including storage-blocked and multi-tab draft isolation).

## 13. Test-only route

Phase 3's exit requires "admin gets 403 on a user-only test route". That route is registered only in test builds, is not part of this contract, and never appears in `openapi.json`.

## 14. Later routes by phase (planned, not binding)

Paths are fixed by each phase's own contract. Every route here follows the conventions in section 1.

| Phase | Area | Auth |
| --- | --- | --- |
| 13 | Admin: temporary password, disable, hard delete, export, backup, status | `session`, role `admin` |
| 16 | Duplicates endpoint polled after a save (design §8.4); path and DTOs fixed by that phase's own contract | `session`, role `user` |

`/mcp` is not a REST route: `POST` only, `bearer` only, every other method is 405 with `Allow: POST` (design §10). Its tools are defined in `mcp-tools.md` (Phase 5).

## 15. Rules for implementers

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
| rnair86 (maintainer) | pending (Phase 8 member check, starting profile revision and history routes) | |
| rnair86 (maintainer) | approved (Phase 9 section, reorder and entry-flag routes, together with `profile-write.v1.md`) | 2026-12-22 |
| rnair86 (maintainer) | approved (Phase 10 browser document save routes and local draft contract, together with `resume-content.v1.md` and `save_resume.v1.md`) | 2026-12-24 |
| rnair86 (maintainer) | approved (deselecting an overridden highlight needs no refresh, together with `resume-content.v1.md`; by merging https://github.com/rnair86/chitragupta/pull/116) | 2026-12-25 |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-71 contract PR (Phase 11 preview, fonts, theme overrides and template update routes, together with `template-data.v1.md`, `save_resume.v1.md`, `render_document.v1.md` and `errors.v1.md`) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges https://github.com/rnair86/chitragupta/pull/140 (`render_failed` when a browser save cannot list the installed fonts) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 unified `/documents` cover-letter create/copy/append/restore/preview and draft storage) | |
