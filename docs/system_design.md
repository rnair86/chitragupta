# Chitragupta Design

*A self-hosted career record and tailored document renderer.*

* **Status:** Accepted design for release 1.0 and the 1.x line.
* **Authority:** This document is the source of truth for the design. `AGENTS.md` holds coding rules and must not contradict it. Any design change is made here in the same change that implements it.

## 1. Terms

| Term | Meaning |
| --- | --- |
| 0.x | Pre-release versions. Their databases are disposable and do not upgrade to 1.0. |
| 1.0 | The first stable release, aimed at a household instance. |
| 1.x | Later releases (custom templates, sharing, open signup, DOCX). |
| `.v1` (on a contract) | The contract's own version, not the app release. |
| Master Profile | One user's career record: basics, sections, entries and highlights. |
| Highlight | One bullet point on an entry, with a stable ID: `{ id, text }`. |
| Field definition | An embedded list of fields (key, label, kind) that defines an entry type (§6.2). |
| Revision | An immutable snapshot. Profile revisions snapshot the Master Profile; document revisions snapshot a tailored resume or cover letter. |
| Checkpoint | A named marker pointing at a profile revision. |
| Burst | Consecutive profile revisions by the same actor with gaps under the grouping gap (§11.5); the history view groups them. |
| Draft | A document's unsaved edits in the web editor. Drafts live only in the browser (§7.1). |
| Template version | One immutable version of a template's source and default theme. |
| Artifact | A stored rendered file (PDF) for one document revision. |
| Signed link | A time-limited download URL whose signature is the credential (§7.4). |
| Scope preset | A named set of token scopes offered on the token page (§9.1). |
| Chunk | One searchable piece of profile text (usually a highlight with its `<Company> — <Role>:` prefix). |
| Chunk scheme | The version of the rules that turn entries into chunks. |
| Generation | One embedding setup: model name, model digest, vector dimension and chunk scheme. |
| Reconcile loop | The background task that keeps vectors in step with chunks (§8.2). |
| Parked chunk | A chunk that failed to embed repeatedly and is skipped until its text changes. |
| Upgrade backup | The backup the app writes at startup before migrating to a new version (§11.2). |
| Compact role | An entry shown on one line (title, company, dates) instead of with highlights (`display_style: compact`). |
| Featured skills | Skill entries marked `is_featured`, shown first by templates. |
| Company grouping | Template option that groups consecutive roles at the same company under one heading. |
| Milestones | Walking skeleton (Phases 1-7), Daily use (8-12), Household admin (13), Search (14-16), Release 1.0 (17), 1.x (18-21). |

## 2. Problem and Users

Keeping one up-to-date career history while tailoring resumes and cover letters for each job leads to diverging copies, copy-paste drift and repeated formatting work. Cloud resume builders require handing personal career data to a third party.

Chitragupta stores one Master Profile per user, lets local AI agents (Claude Code, Codex CLI, Gemini CLI, Cursor and others) read it and save tailored documents over MCP using the user's own AI subscriptions, and renders those documents to PDF with Typst.

* **Users:** a household first (a few people on one instance), public self-hosters later.
* **Agents:** connect over Streamable HTTP MCP at `/mcp` with scoped Bearer tokens.

### 2.1 Release 1.0 goals

* Multi-user accounts with a system-only admin; admin-created users (no open signup).
* Master Profile with sections, typed entries, stable highlight IDs and append-only revision history.
* MCP tools to read and search the profile, match a job description, save tailored resumes and cover letters, and render PDFs.
* Web editor for tailoring, live SVG preview, theme controls, revision diff and restore.
* Keyword and semantic search, job-description matcher, duplicate warnings.
* Household admin: users, temporary passwords, disable, hard delete, export (including `profile.json` in JSON Resume format), backup, restore, status.
* One multi-arch container (`linux/amd64`, `linux/arm64`), under 150 MB steady-state RAM (§11.4).

### 2.2 1.x goals

* Custom Typst templates (upload, clone, edit), template versions and sharing.
* Open signup with admin controls.
* DOCX (Pandoc), Markdown, plain text and JSON Resume exports of tailored documents.
* Full "Connect an agent" page.

### 2.3 Non-goals

* Cloud AI connectors that need the server reachable from the internet.
* In-app AI generation with user API keys.
* SMTP email (password resets are admin-set temporary passwords).
* Multi-file Typst templates and runtime `@preview` package downloads.
* Relational database adapters other than SQLite (the ports allow one later; none ships).
* Built-in TLS (use a reverse proxy).
* Upgrading 0.x databases.

## 3. Architecture

### 3.1 Stack

* **Backend:** Go 1.27, one module in `/backend` (`github.com/rnair86/chitragupta/backend`), one shipped binary. A separate development-only program, `backend/cmd/gen-openapi`, writes the OpenAPI spec and is not shipped.
* **Frontend:** SvelteKit (Svelte 5, TypeScript, Vite, `adapter-static` with `fallback: 'index.html'`, `ssr = false`) in `/frontend`, built with Node.js 26 and pnpm. The build output goes to `backend/internal/transport/http/web/dist/`; `web/embed.go` holds `//go:embed all:dist`. A placeholder `dist/index.html` is committed and the rest of `dist/` is gitignored. No Node.js at runtime. The server returns the SPA page only for paths without a file extension; a missing file under `/_app` or any missing path whose last segment has an extension returns 404 `not_found`.
* **Database:** SQLite (WAL) via pure-Go `modernc.org/sqlite`, file `DATA_DIR/chitragupta.db`, with FTS5 for keyword search.
* **Vectors:** `modernc.org/sqlite/vec` (sqlite-vec v0.1.9 transpiled to Go) in a separate, disposable `DATA_DIR/vectors.db`.
* **Embeddings:** Ollama `POST /api/embed`, default model `nomic-embed-text`.
* **Rendering:** Typst CLI 0.15.1 (SVG preview, PDF). Pandoc in 1.x for DOCX only.
* **API:** REST at `/api/v1` with an OpenAPI spec generated by Huma from Go types; TypeScript client generated with `openapi-typescript` + `openapi-fetch`.
* **MCP:** official Go SDK `github.com/modelcontextprotocol/go-sdk`, Streamable HTTP in stateless mode.

### 3.2 Layers (flat hexagonal)

Dependencies point inward only: `transport` / `adapters` → `app` → `domain`.

* `cmd/chitragupta/main.go`: composition root and CLI subcommands. Running the binary with no subcommand serves.
* `internal/domain`: entities, validation, sentinel errors (`ErrNotFound`, `ErrConflict`, `ErrInvalidInput`, `ErrForbidden`, `ErrUnauthorized`) and a coded `Error{Code, Message, Details}` for the other §9.2 codes, field definitions, `Chunks()`, snapshot upgrade functions, and port interfaces. Standard library only; also the cover-letter Markdown-subset parser and its stored-content codec.
* `internal/app`: use cases shared by REST and MCP, the reconcile loop, search fusion, the JSON-to-Markdown converter (1.x). Imports `domain` and the standard library only.
* `internal/transport/http` and `internal/transport/mcp`: thin inbound adapters.
* `internal/adapters/sqlite` (relational store and keyword index), `internal/adapters/vectorstore` (sqlite-vec), `internal/adapters/ollama` (embedder), `internal/adapters/typst` (renderer), `internal/adapters/argon2` (password hasher), `internal/adapters/pandoc` (1.x).
* `internal/sandbox`: the limits and exec logic behind the `sandbox-exec` helper (§7.3). Standard library only. The binary's subcommand calls it, and renderer tests run it through `internal/sandbox/testhelper`, a minimal helper that `TestMain` builds without `-race`, so they need no built `chitragupta`.
* `templates`: built-in Typst templates embedded with `embed.FS` and keyed by `builtin_key`. Data, not code: `main.go` passes them to `internal/app`, which syncs template versions at startup (§7.2).

### 3.3 Ports

| Port | Implemented by | Purpose |
| --- | --- | --- |
| `Store` / `Reader` / `Tx` | `adapters/sqlite` | Relational data, unit of work |
| `KeywordIndex` | `adapters/sqlite` | FTS queries over `profile_chunks` |
| `VectorStore` | `adapters/vectorstore` | Vectors, generations, embedding state |
| `Embedder` | `adapters/ollama` | Text to vectors |
| `Renderer` | `adapters/typst` | SVG and PDF compiles |
| `PasswordHasher` | `adapters/argon2` | Argon2id hashing and verification |

### 3.4 Transactions

```go
Store.InTx(ctx, func(tx Tx) error) error
```

`Tx` exposes small repositories (profiles, sections, revisions, checkpoints, documents, templates, artifacts, idempotency records, chunk and FTS writes). `internal/app` decides which writes belong together. The SQLite adapter runs `InTx` on the single writer connection with `BEGIN IMMEDIATE` (`_txlock=immediate` on the writer DSN only). Each repository's read methods are defined once in a read-only interface; `Reader` groups them and runs on a separate reader pool, and `Tx` embeds `Reader` plus the write methods, so checks inside a transaction (idempotency key, `expected_version`) read on the writer and see its own writes. App-layer tests use in-memory fakes.

`Store.View(ctx, func(r Reader) error)` runs reads in one deferred transaction on the reader pool, for a response that must come from a single snapshot (`get_document`: head, revision and revision list) without blocking the writer.

`VectorStore` has its own connection pool and never shares a transaction with `Store`.

### 3.5 IDs

All entity IDs are UUIDv7 strings minted in the app with the standard library `uuid.NewV7()` (package `uuid`). The database never generates entity IDs; `profile_chunks.rowid` is an internal FTS key, not an entity ID.

### 3.6 Web UX

The [web UX guidelines](DESIGN.md) specify the palette, type scale, layout and interaction patterns.

* **Visual system.** Use a quiet, ledger-like layout with a navy primary action (`#1E3A5F` in light mode, `#ADC8F5` in dark mode), a cool neutral canvas (`#F8F9FA` / `#121316`), and card surfaces (`#FFFFFF` / `#1A1C1E`). Use semantic CSS tokens for text, surfaces, borders, actions and status. Cards use hairline borders and a subtle shadow. Use a 4/8 px spacing grid, 8 px control corners, 12 px card corners, a 400 px maximum width for authentication cards, a 1040 px maximum width for the standard workspace below a 56 px top bar, and a 1440 px maximum width on desktop (`>= 1024 px`) for the split document editor with live preview (Phase 11; narrow viewports stay single-column with `Edit` / `Preview` tabs).
* **Theme and assets.** The app shell follows the system color scheme by default and offers Light, Dark and System in the theme control. Remember the choice locally in the browser. Use Wix Madefor Display for headings, Instrument Sans for UI text and Red Hat Mono for credentials and technical metadata, with system fallbacks. Serve the licensed WOFF2 files and any icons from the embedded SPA and record font notices per §13. Web UI fonts are separate from the Typst font bundle in §12.1.
* **Responsive and accessible.** Stack forms and record cards on narrow screens, use full-width primary actions where appropriate and give mobile controls at least 44 × 44 CSS px of hit area. Provide visible keyboard focus, accessible names for icon controls and text for each status. Check text, control boundaries and focus indicators against both themes. Use short state transitions and respect reduced-motion preferences. Give errors and empty states calm, sentence-case copy that explains the next action.
* **Role-based navigation.** Use centered authentication forms at `/login` and `/change-password`. The member workspace exposes Profile (`/profile`, Phase 4), API Tokens (`/tokens`, Phase 5) and Documents (`/documents`, Phase 6) as each becomes available. The admin workspace exposes Users (`/admin`); `/api/v1/admin/users` is the REST endpoint. Signed-in menus offer Change Password and Sign Out. While a password change is required, the SPA keeps the user on the change-password screen with sign-out available. Server-side role checks and the password gate are defined in §4 and §10.
* **Plain-HTTP credentials.** Temporary passwords and API token values are shown once in selectable, read-only textareas. Offer a select action and manual copy instructions that work on plain HTTP. On token creation, offer a minimal MCP configuration using the instance’s `/mcp` URL and the Bearer credential. Keep credential values and any snippet containing them in transient page state.
* **Profile history drawer (Phase 8).** `/profile` opens a modal History drawer that reads `GET /profile/revisions` through the member-bound client (25 summaries per page, `before_version` cursor). Every open requests page one again; rows held from an earlier view stay hidden until that request succeeds. On success the fresh page merges over the held timeline when the two ranges overlap or directly touch, so loaded older pages and the selected revision survive. Across a gap of unseen versions, or after a member-mismatch (`409 member`) or session (`401`) refusal on any request, the held rows and the selection are discarded. A profile save that completes while the drawer is open refreshes page one, and Load older is disabled while that refresh is pending. Only the newest request may change state or redirect. Saves by one actor (same `api_token_id` for agents) less than 10 minutes apart on neighbouring revisions show as one expandable burst. Selecting a revision offers "Name checkpoint": an inline form posts to `POST /profile/revisions/{revision_id}/checkpoints` and the drawer updates that revision's badges in place, merging by name with every later list response so a refresh racing the write neither drops nor doubles it. A confirmed write survives closing and reopening History for the same member: the drawer keeps the names it wrote and re-applies them to later list responses and to older rows it retained, and it forgets them only together with the held rows (a `409 member` or `401` refusal). An answer that arrives after the held rows were dropped is ignored, a late member or session refusal after a reopen still drops the held rows and shows its notice, and a late password-gate answer after the drawer closed does not navigate. A revision holds at most 50 checkpoints. Selecting a revision also offers "Restore this version" (restore-only): a confirmation dialog builds its summary on the client with `buildRestoreOnlyPreview` (`restore-preview.ts`, the same canonical equality as `diff.ts` and only the columns `restore_only` writes, tested against scenarios mirroring the backend restore tests), because there is no server dry run. The dialog reads the newest revision when it builds the preview and sends that id as `current_revision_id`, never one read at submit time; a stale `409` rebuilds the preview and asks again, a `409 member` shows the account notice, and `restored: false` or a no-op preview says nothing changed. On success the drawer calls `invalidateAll()`, remounts the open profile editors from the restored data and reloads page one of the list. The same dialog offers **Restore and merge** (`restore_and_merge`): `buildRestoreAndMergePreview` mirrors the server's merge validation, conflict rule and ordering, offers only the section pairs, entry pairs and kept entries the server accepts (never pairing by title), and drops any choice the latest snapshot no longer allows, so a stale `409` rebuild keeps every choice that still applies. Every conflict needs a whole-entry choice before Confirm is enabled, and the request carries exactly the choices on screen. Visual pattern: [DESIGN.md](DESIGN.md), Drawer and Restore dialog.
* **Document display.** The walking skeleton lists saved documents and shows a read-only view of the selected revision’s frozen content and revision metadata (§7.1). Phase 7 adds PDF export. The browser navigates directly to the returned signed URL (§7.4). The in-app Typst preview arrives in Phase 11 (`POST /api/v1/documents/preview`, `rest-routes.md` §11.1) and displays UTF-8 SVG pages via `blob:` URLs inside `<img>` on white paper with a subtle shadow in either app theme; failed, busy or source-conflicted previews keep the last good pages marked out of date. PDF colors come from the saved document theme.

## 4. Core Rules

1. **User isolation.** Every use case scopes reads and writes by `user_id` in `internal/app`. Unknown IDs and other users' IDs return the same error.
2. **System-only admin.** Role is `admin` or `user`. The admin account is created from `ADMIN_USERNAME` / `ADMIN_PASSWORD` only when no admin exists, and is never overwritten on restart. The admin manages the instance and cannot use profile, document or MCP routes, so admin accounts cannot hold API tokens. The admin can reset passwords and download backups, so the README states that the admin can access all data.
3. **Immutable revisions.** Profile and document revisions are never edited, except that whole-user hard delete removes them. Document revisions freeze their resolved content, template version and theme, and the first exported PDF is stored and returned for every later download.
4. **Final when first created.** A table is designed in final shape when first created. Later releases add tables or nullable/defaulted columns through forward-only migrations, and never rename or retype columns. Every schema change names the phase that adds it.
5. **Untrusted input.** All text supplied through MCP, including job descriptions, is untrusted. It is never rendered as HTML and never inserted into Typst as markup.

## 5. Data Model

### 5.0 Schema conventions

* `STRICT` tables.
* IDs are `TEXT` UUIDv7. Timestamps are `INTEGER` Unix milliseconds UTC. Booleans are `INTEGER` 0/1.
* `*_json` columns are `TEXT` with `CHECK (json_valid(...))`.
* Every top-level per-user table has `user_id TEXT NOT NULL REFERENCES users(id)`. Child tables (for example `document_revisions`, `document_artifacts`, `idempotency_keys`, `profile_checkpoints`) reach the user through their parent.
* `PRAGMA foreign_keys=ON` on every connection. No `ON DELETE CASCADE`: deletes are explicit in app code, so a forgotten child table makes a delete fail loudly.
* Composite keys: `profile_revisions` unique `(user_id, version)`; `template_versions` `(template_id, version)`; `idempotency_keys` `(api_token_id, key)`; `duplicate_pairs` `(user_id, a_id, b_id)` with `a_id < b_id`; `profile_checkpoints` `(revision_id, name)`; `document_revisions` unique `(document_id, version)`; `document_artifacts` unique `(document_revision_id, format)`.
* Each phase writes its own DDL following these rules.

### 5.1 Identity

* `users` (`id`, `username`, `password_hash`, `role`, `must_change_password`, `disabled_at`, `can_edit_templates`, `created_at`). Phase 3.
* `sessions` (`id`, `user_id`, `token_hash`, `expires_at`, `created_at`). Phase 3.
* `api_tokens` (`id`, `user_id`, `name`, `token_hash`, `scopes_json`, `expires_at`, `last_used_at`, `revoked_at`, `created_at`). Phase 5.
* `system_settings` (`key`, `value`): `signing_key`, `last_started_version`, `pre_upgrade_pending`, `chunk_scheme_version` (Phases 2-14); `allow_open_signup`, `new_signups_can_edit_templates` (1.x).

### 5.2 Profile

* `profile_basics` (`user_id`, `name`, `title`, `email`, `phone`, `location_json`, `links_json`, `summary_variants_json`, `custom_json`, `version`). Phase 4. `summary_variants_json` holds `[{ id, name, headline?, summary }]`; `title` is the default headline.
* `profile_sections` (`id`, `user_id`, `slug`, `title`, `entry_type`, `sort_order`, `is_hidden`, `is_custom`, `deleted_at`, `version`). Phase 4; `version` (not null, default 1) is added in Phase 8.
* `profile_entries` (`id`, `user_id`, `section_id`, `entry_type`, `data_json`, `display_style`, `is_featured`, `sort_order`, `version`, `deleted_at`, `updated_at`). Phase 4. Deletes are soft (§6.4).
* `profile_revisions` (`id`, `user_id`, `version`, `snapshot_json`, `snapshot_schema_version`, `content_hash`, `created_by` (`user` / `agent` / `system`), `api_token_id`, `change_summary`, `created_at`). Append-only. Phase 4. `snapshot_json` holds the canonical snapshot bytes and `content_hash` is their SHA-256 in lowercase hex (`docs/contracts/profile-snapshot.v1.md`).
* `profile_checkpoints` (`revision_id`, `name`, `created_at`). Phase 8. No `user_id`: ownership comes from the revision. `revision_id` is a foreign key to `profile_revisions(id)` with no cascade, so hard delete removes checkpoints before revisions.

### 5.3 Documents, templates and artifacts

* `template_sources` (`hash`, `source`). Phase 6.
* `templates` (`id`, `builtin_key` (unique, null for custom), `owner_user_id` (null for built-ins), `kind` (`resume` / `cover_letter`), `name`, `visibility` (`private` / `shared`), `hidden_at`). Phase 6.
* `template_versions` (`template_id`, `version`, `source_hash`, `default_theme_json`, `compile_check`, `created_at`). Phase 6. `compile_check` stays null until the 1.x compile checks.
* `documents` (`id`, `user_id`, `kind`, `title`, `company`, `role`, `jd_text`, `template_id`, `template_version`, `theme_overrides_json`, `version`, `updated_at`). Phase 6. A head cache updated only when a revision is appended. `company`, `role` and `jd_text` are `""` when omitted.
* `document_revisions` (`id`, `document_id`, `version`, `content_json`, `content_schema_version`, `template_id`, `template_version`, `theme_snapshot_json`, `source_profile_revision_id`, `created_by` (`user` / `agent`), `api_token_id`, `created_at`, plus Phase 10 nullable `request_key`, `request_hash`, `theme_overrides_json`). Phase 6; browser retry keys and per-revision theme overrides added in Phase 10 (`rest-routes.md` §10.1).
* `document_artifacts` (`document_revision_id`, `format`, `sha256`, `size_bytes`, `bytes`, `typst_version`, `font_fingerprint`, `created_at`). Phase 7.
* `idempotency_keys` (`api_token_id`, `key`, `tool`, `request_hash`, `response`, `created_at`). Phase 6.

### 5.4 Search

* `profile_chunks` (`rowid INTEGER PRIMARY KEY`, `chunk_id TEXT UNIQUE`, `user_id`, `entry_id`, `highlight_id`, `section_id`, `kind`, `text`, `search_text`, `text_hash`). Phase 14. `text` is display and embedding text; `search_text` is the Go-normalised text for FTS.
* FTS5 external-content index `fts5(search_text, content='profile_chunks', content_rowid='rowid')`, kept in sync by AFTER INSERT / DELETE / UPDATE triggers. Phase 14.
* `duplicate_pairs` (`user_id`, `a_id`, `b_id`, `a_hash`, `b_hash`, `distance`, `dismissed_at`). Phase 16.
* In `vectors.db` (owned by `adapters/vectorstore`; derived and disposable): generation records with state and the active marker, per-chunk embedding state (`chunk_id`, `generation_id`, `text_hash`, `failures`), and `vec0` tables from a fixed name set (`vec_a`, `vec_b`) with a `user_id` partition key and `distance_metric=cosine`. Phase 15.

## 6. Master Profile

### 6.1 Sections

Default sections are inserted when a non-admin user is created, and by the Phase 4 migration for existing non-admin users: Work, Education, Projects, Skills, Certificates, Awards, Publications, Volunteer, Languages, Interests.

* `slug` is a stable machine name; `title` is the renamable heading. A slug a member has used is reserved for good: a new section takes a suffixed slug (`-2`, `-3`) and keeps its title (enforced in Phase 9 by choosing against live and deleted rows, `profile-write.v1.md` §3.2).
* Standard sections can be renamed, reordered and hidden, not deleted.
* Custom sections (Phase 9) use the `generic` entry type and can be deleted only when empty. Deletion is soft, so the slug stays reserved and restore can bring the section back. Creating a section is refused past 50 live sections. The cap is on creation only: restore can leave more.
* MCP can create and rename sections. Hiding, deleting and reordering are browser-only (`rest-routes.md` §9).
* Hidden sections are left out of new resumes by default; `get_profile` returns them only when asked.
* Basics (name, contact, summary variants) are not a section.

### 6.2 Entry types

Hand-written types (typed Go views in `internal/domain`), with JSON Resume keys. Their field definitions use the `enum` kind for `employment_type` and `status`, so one generic validator, one form and `get_profile` cover every type; the Go types are decoded after validation, and a test keeps each Go type and its definition in step:

| Type | Fields (* required) |
| --- | --- |
| work | `name`* (company), `position`*, `employment_type` (`full_time` / `part_time` / `contract` / `internship` / `freelance` / `career_break` / `other`), `location`, `url`, `startDate`*, `endDate`, `summary`, `highlights` |
| education | `institution`*, `area`, `studyType`, `startDate`, `endDate`, `score`, `courses` (list), `highlights` |
| project | `name`*, `description`, `url`, `startDate`, `endDate`, `status` (`active` / `coming_soon` / `archived`), `category`, `keywords` (list), `highlights` |
| skill | one entry per group: `name`* (group label), `level`, `keywords` (list) |

Field-definition types (embedded definitions; kinds `text`, `longtext`, `date` (`YYYY[-MM[-DD]]`), `url`, `list`, `enum` (fixed values), `highlights`):

| Type | Fields (* required) |
| --- | --- |
| certificate | `name`*, `issuer`, `date`, `url` |
| award | `title`*, `awarder`, `date`, `summary` |
| publication | `name`*, `publisher`, `releaseDate`, `url`, `summary` |
| volunteer | `organization`*, `position`, `url`, `startDate`, `endDate`, `summary`, `highlights` |
| language | `language`*, `fluency` |
| interest | `name`*, `keywords` |
| generic | `title`*, `subtitle`, `organization`, `startDate`, `endDate`, `url`, `summary`, `highlights` |

* One generic validator and one definition-driven form serve all eleven types (the Go types for the four hand-written ones are typed views decoded after validation) (a type gets its own form only when it needs a custom layout, such as grouped and featured skills in Phase 9). Keys outside the definition and outside `custom{}` are rejected with `unsupported_field`.
* `get_profile` includes the definitions for every type so agents use the right keys.
* Every entry may carry a free-form `custom{}` map for extras.
* Definitions change only by adding optional fields; a rename or retype needs a Go migration step and a `snapshot_schema_version` bump.
* Dates are ISO strings; durations are computed at render time.
* `display_style` and `is_featured` are profile defaults that each document can override. Profile writes set `display_style` only on `work` and `volunteer` entries, and `is_featured` only on `skill` entries (Phase 9).
* An entry's `entry_type` must match its section's type; entries move only between sections of the same type.

### 6.3 Revisions

* Every explicit save (form submit or agent call) appends one `profile_revisions` row in the same transaction. There is no autosave of the Master Profile.
* Snapshots follow `docs/contracts/profile-snapshot.v1.md`: canonical JSON per RFC 8785 holding basics and every live section (hidden ones included), each with its live entries. They exclude `version`, `updated_at` and `deleted_at`, and, inside basics and each entry's data (but not inside `custom`), omit every key whose value is absent, null or empty, so adding an optional field leaves existing hashes unchanged. Section and entry arrays are ordered by `sort_order`, then `id`; highlights and other lists keep the user's order. `content_hash` is the SHA-256 of those bytes. A save whose `content_hash` equals the latest revision's is skipped.
* `batch_upsert_profile_entries` appends at most one revision of its own, and none when the content is unchanged; the starting profile below is separate.
* **Starting profile:** before a member's first changing profile write (no revisions yet), the same transaction stores the untouched profile as revision 1 (`created_by: system`, no token, "Starting profile"), and the write appends revision 2. A write that leaves `content_hash` unchanged appends neither. No backfill for 0.x databases.
* **Restore** (Phase 8, `rest-routes.md` section 8.4) restores the whole profile in one transaction and is forward-only: it appends a new revision ("Restored from vN") unless the resulting `content_hash` equals the latest revision's. The request names the latest revision the user previewed; a stale one is a conflict.
  * entries absent from the snapshot are soft-deleted;
  * entries in the snapshot but deleted since are un-deleted with their original IDs;
  * sections that did not exist in the snapshot are hidden, not deleted, and their entries soft-deleted;
  * sections in the snapshot but deleted since are un-deleted with their original IDs and slugs, even if that takes the member past the section creation cap;
  * a basics, entry or section row gets a higher version only if a stored value changes.
* **Restore modes:** `restore_only` applies the snapshot as above. `restore_and_merge` also takes explicit one-to-one section and entry pairs of the same entry type, a choice (`restored` or `current`) for every conflict, and newer entries to keep, appended after the restored ones. Conflicts and row changes are decided by canonical (RFC 8785, pruned) equality. A manual pair keeps the current entry's ID and leaves the restored entry's ID soft-deleted. Everything is validated before any write.
* Snapshots carry `snapshot_schema_version`; pure upgrade functions in `internal/domain` read older snapshots.

### 6.4 Concurrent edits and deletion

* Entries, basics, sections and documents carry a `version`. Updates must send `expected_version`; a mismatch returns `ErrConflict` (HTTP 409, MCP `conflict`). Versions only increase for an ID and never reset.
* Deleting an entry sets `deleted_at`, bumps its version and removes its chunks. Repositories filter deleted rows everywhere.
* A reorder sends the complete new order and the ID and version of every row that changes position or `sort_order`. A stale or missing one is a conflict and nothing moves (`rest-routes.md` §9.4).
* Every write checks the credential inside its transaction first, then looks for an idempotency replay, then checks targets and versions. The browser basics, entry and section writes listed in `rest-routes.md` §9 follow this from Phase 9 and have no replay step.

## 7. Documents, Templates and Rendering

### 7.1 Documents, drafts and saving

* **Resumes** store structured JSON (`content_json`, contract `resume-content.v1`): selected entry and highlight IDs, `summary_variant_id`, optional `headline_override` and `summary_override`, and per-document overrides (text, section order and titles, `display_style`, `is_featured`). Each revision stores the resolved basics, section titles, entry data and highlight text alongside source IDs, source versions (`basics_version`, `section_version`, `entry_version`), pre-override `source` values for overridden items (Phase 10), and the document's title, company and role as of that save, so later profile edits and appends never change it. MCP `save_resume` and browser create always resolve against the live profile; browser append and browser copy carry frozen text forward from a stored `base_version` revision and pull live profile text only for newly added or explicitly refreshed units (contact block, Introduction, section title, or whole entry; `resume-content.v1.md` §2.3, `rest-routes.md` §10). Phase 6 accepts selection and print order; the override fields switch on in Phase 10 (with `display_style` limited to `work`/`volunteer` and `is_featured` to `skill`); theme overrides arrive in Phase 11.
* **Every save appends** a document revision, even when its content equals the latest one. Retries are made safe by `idempotency_key` on MCP (`save_resume.v1`) and by a per-attempt `request_key` + `request_hash` stored on `document_revisions` for browser writes (`rest-routes.md` §10.2), not by content comparison.
* **Cover letters** store `{ content_schema_version, document, markdown, front_matter, blocks }` in `content_json` (`cover-letter-content.v1.md`), with `source_profile_revision_id` always `null`. Sender contact details (`sender_name`, `sender_email`, `sender_phone`, `sender_address`, `sender_monogram`; never `links`) are pre-populated from the Master Profile into front matter when starting a new letter so each letter is self-contained and editable without altering the Master Profile or carrying profile-refresh logic. The Markdown is limited to a subset (paragraphs, bold, italic, flat bullet and numbered lists, `http`/`https`/`mailto` links); unsupported syntax (headings, tables, raw HTML, code, blockquotes, images, nested lists) is rejected at save and preview with 1-based line numbers. Pure Go code in `internal/domain` parses it into JSON blocks, which the template prints as text (`template-data.v1.md` §2.3). Front matter uses `key: value` lines delimited by `---` lines and parsed with a small Go standard library line scanner (not `net/textproto.ReadMIMEHeader`, which folds multiline values into spaces and drops line numbers, and not JSON). Each line splits on the first `:` so colons in values survive unchanged; `#`, `@`, quotes and Unicode are treated as literal text; bare YAML block-scalar markers (`|`, `>`) are rejected with line-numbered hints; multiline values (`sender_address`, `recipient_address`) use indented continuation lines that preserve line breaks; and malformed blocks, unclosed fences, invalid or duplicate keys and orphan continuations report 1-based line numbers. Browser cover-letter create, copy, append, restore and preview reuse the unified `/documents` routes (`rest-routes.md` §12), dispatching by `documents.kind` (`internal_error` on unknown kind or schema version). The Phase 12 probe (CHIT-72) verified that both JSON (`encoding/json` token streaming with `InputOffset`) and `key: value` lines meet every technical and line-number requirement in the Go standard library; `key: value` was chosen for both human authoring ergonomics in a plain Markdown text box on a phone (no braces, quotes, commas, `\n` escapes or iOS smart-quote breakage) and MCP agent authoring (avoids double-escaping JSON inside MCP JSON string payloads).
* **Drafts:** unsaved edits live only in the browser's `localStorage` (the Phase 10 editor state module, `rest-routes.md` §10.7), keyed per user and draft ID so multiple tabs never overwrite each other; explicit sign out warns and clears drafts while session expiry keeps them. Preview requests carry them; nothing is stored on the server. The `documents` row changes only in the transaction that appends a revision, so `version` always equals the latest revision number.
* **Save targeting:** MCP `save_resume` / `save_cover_letter` with `document_id` + `expected_version` append a revision to that document; with `base_document_id` they create a new document defaulting to the base's template version and theme overrides; with neither they create a new document on the built-in template of its kind; supplying both is `invalid_input`. From Phase 11, supplying `theme_overrides` replaces (`{}` clears) the overrides on create, copy or append and re-merges `theme_snapshot_json`. Browser saves use separate REST routes for create (`POST /documents`), copy (`POST /documents/{id}/copy`), append (`POST /documents/{id}/revisions`) and restore (`POST /documents/{id}/revisions/{version}/restore`), sending `base_version` separately from `expected_version` so a stale draft can be compared against the newer head and either saved as the next version (keeping its own title, company and role, defaulting template and theme from `base_version` when `template_version` and `theme_overrides` are omitted or re-merging `theme_snapshot_json` when supplied, while preserving head `jd_text`) or discarded (`rest-routes.md` §10.5, §11.3).
* **New documents** use the built-in template of their kind. A per-user default template arrives with custom templates (Phase 18).
* **Document restore** appends a new revision copying `content_json`, `content_schema_version`, `template_id`, `template_version`, `theme_overrides_json` (falling back to head overrides for older revisions) and `theme_snapshot_json` from the chosen revision, updating head `title`, `company`, `role`, template and theme overrides from the restored revision while leaving `jd_text` unchanged.

### 7.2 Templates

* Built-in templates ship in the binary under a stable `builtin_key`. At startup, a built-in whose embedded source hash or default `theme.json` differs from its latest version gets a new version under the same key. Themes are compared after re-encoding, so reformatting `theme.json` adds no version. Every built-in is checked before any is written, and an invalid one stops the start.
* Each document points at a specific template version. `document.template.latest_version` (Phase 11) exposes the newest version on the server; when `latest_version > version`, the document shows "Update available" with a before/after preview (`POST /api/v1/documents/preview` with `template_version`) and the user decides whether to save an opt-in upgrade (`template_version` on browser append/copy). The preview response also returns the selected template version's default theme, so inherited theme controls and Reset stay correct for a pending opt-in before it is saved.
* Templates receive data through the template-data contract (`template-data.v1`): `data.json` (the revision's frozen title, company and role, basics, ordered sections with title, type and entries, cover-letter blocks; built from the revision only) and `theme.json` (the template version's default theme merged with the document's theme overrides, frozen on each revision as `theme_snapshot_json`). Every key is always present, with `null` for an empty value, so templates print text as data without testing for keys.
* 1.x: custom templates (gated by `can_edit_templates`, new version on each explicit save), sharing (compile check with sample data on every shared version), unshare hides from pickers while referenced versions remain usable, and admin moderation (§16).

### 7.3 Rendering sandbox

Every Typst compile in the application and in the Phase 7 adapter runs through the hidden `chitragupta sandbox-exec` helper. The only approved direct Typst calls are `scripts/smoke.sh` (the Phase 1 image probe) and `backend/templates/builtin_test.go` (the Phase 6 template test). The helper:

* clears the child environment and sets `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY` to `http://127.0.0.1:9` with `NO_PROXY` empty;
* raises `oom_score_adj` and prepares everything the exec needs, then applies memory limits (`setrlimit`, `RENDER_MEM_MB`), `RLIMIT_CPU` as a backstop (twice `RENDER_TIMEOUT` plus 2 seconds, because CPU time adds up across Typst's threads), `RLIMIT_FSIZE` (a 20 MB output cap) and `RLIMIT_CORE` 0, with `coredump_filter` 0 for collectors that ignore it (a core dump would keep profile text; the helper does not start Typst if the filter cannot be written), and calls `execve` at once through raw system calls, with nothing allocated in between (a Go process already reserves more address space than the limit);
* passes `CHITRAGUPTA_REQUEST_ID` for logging;
* execs Typst with `--root <temp dir>`, `--ignore-system-fonts`, `--font-path` (bundled fonts from `BUNDLED_FONTS_DIR`, plus optional `CUSTOM_FONTS_DIR` from Phase 11; if `CUSTOM_FONTS_DIR` is missing or empty the server starts normally with bundled fonts only; available families are discovered at startup via `typst fonts` through `sandbox-exec` and cached with `font_fingerprint`; from Phase 11 document saves (browser create, copy, append and MCP `save_resume`) check the theme's fonts against that list, so a host without a working Typst and font path refuses new saves, while reads and replayed saves still work), empty read-only `--package-path` and `--package-cache-path`, and `--jobs 2`;
* is a no-op wrapper on non-Linux development hosts (limits are enforced in CI and production). Local development runs a native Typst 0.15.1 on `PATH`, so render tests run locally. The bundled fonts are fetched for local tests and CI runners by the same pinned script the image build uses (`build/fetch.sh`, into the gitignored `build/.cache/`). Tests that need Typst skip when it or the fonts are missing, except in CI (`CHITRAGUPTA_REQUIRE_TYPST=1`), where they fail. The renderer builds the Typst argument list, which the helper passes on unchanged. On Linux it starts the helper with only `PATH`, `GOMAXPROCS=1`, `GOGC=off` and `GOMEMLIMIT=off` in its environment (elsewhere the helper inherits the environment with those three added) and deletes the per-compile work folder (root and package folders) after every compile, including after a timeout or kill. Tests run a small non-race helper built from the same package, never the `-race` test binary. The proxy black-hole test points the proxy at an ephemeral loopback listener that closes every connection; production always uses `127.0.0.1:9`.

Each compile has a timeout (`RENDER_TIMEOUT`) and runs under the worker limit (`RENDER_WORKERS`).

**Failure categories:** context deadline or the `RLIMIT_CPU` signal means `timeout`; allocation failure under the memory limit means `memory_limit`; exit status 1 with diagnostics means `template_error` (except Typst failing to write its output, which is an `internal_error`); a missing Typst binary (the helper exits 127) means `missing_binary`; `SIGXFSZ` or a PDF or multi-page SVG total over 20 MB (summed via `os.Stat` before reading into memory) means `output_too_large`; and (Phase 11) an uncached PDF export whose frozen `theme_snapshot_json` names a font absent from the current font path fails before invoking Typst with `missing_font` (naming the font so a wrong-font PDF is never stored). Under the address-space limit, Typst 0.15.1 prints `memory allocation of <n> bytes failed` and aborts. The renderer reads that message, outside a diagnostic exit, as `memory_limit`; the signal is `SIGABRT`, or `SIGSEGV` where `SIGABRT` is ignored (a container's PID 1). Compiler output is only matched against, never returned or logged, because it can quote profile text. The renderer refuses to compile when the font path holds no font file, since Typst would fall back to another font with only a warning and the first export is kept.

Typst 0.15.1 honors the proxy variables: with a writable package cache, an `@preview` import connects to the configured proxy, fails and writes nothing (probe `TestPackageDownloadsGoToTheProxy`).

**Admission control:** latest-wins preview cancellation applies within one `(user_id, draft_id)` only (cancelling an older queued or compiling request immediately to release its worker slot and returning `409 conflict` on `field: "draft_id"` if still connected; another tab's `draft_id` waits instead of being cancelled; when the older request is compiling and no render worker is free and the preview queue is full, the new request returns `503 busy` without cancelling the older request). Limits (the Phase 11 measurement below showed no need to change them): at most 2 active previews per user held from admission until the handler returns and its response buffer is released (with a 30-second response write deadline; a prior request already writing its response keeps its slot rather than being exempted from double-counting), waiting previews in a separate bounded queue of capacity `max(1, floor(RENDER_QUEUE / 2))` counted apart from exports (`RENDER_QUEUE`), and no separate preview rate limit. Exports always dequeue ahead of waiting previews so queued previews never starve or cause `busy` on an export; full queues or per-user preview caps return `503 busy` with `Retry-After`. Exports use the per-user `RENDER_RATE` limiter (shared by `render_document` and the REST export), returning `429 rate_limited` with `Retry-After` when exceeded. An export checks the rate first, then looks for a stored artifact on a reader; a hit returns at once and never waits for the queue or a worker.

**Measured in Phase 11** (GitHub-hosted `ubuntu-24.04-arm` runner, no `-race`, default limits, fictional 3-page resume, [CI run 53007544594](https://github.com/rnair86/chitragupta/actions/runs/53007544594), PR #148). Each time covers one HTTP request from sending it to reading the whole response:

| Load | Preview p50 / p95 / max | Export p50 / p95 / max |
| --- | --- | --- |
| Idle: 20 sequential previews after 1 warm-up | 113.6 / 116.8 / 117.4 ms | not measured |
| Idle: 5 previews and 5 exports, one at a time | 111.6 / 113.8 / 113.8 ms | 107.4 / 109.9 / 109.9 ms |
| Saturated: 3 other members with 2 previews each, 6 previews in flight for 2 workers | 330.7 / 441.7 / 445.2 ms (the saturating members) | 209.8 / 226.2 / 226.2 ms |
| Churn: another member replacing 2 drafts with no pause over 6 connections (826 requests in 4.8 s, 533 compiles started) | 163.3 / 195.7 / 201.1 ms | 139.2 / 145.2 / 145.2 ms |

* **Latency:** p95 is 116.8 ms against the 500 ms target.
* **Export priority:** with 4 more previews in flight than workers, 4 of 5 exports started before any further preview. One preview started just as the other export was joining the queue. No export was refused.
* **Churn:** 824 of the 826 requests were superseded (`409`), and every request from the other member succeeded. A member's replacements reuse their own 2 slots, so no preview rate limit is added. The 6 connections match what a browser opens to one host; a scripted client with more connections was not measured.
* **Write deadline:** the 3-page response is 1,277 KiB, so by calculation 30 seconds cuts off only readers slower than about 43 KiB/s.
* **Clean-up:** no work folder or child process, zombies included, remained after any of the loads.

In 1.x, Pandoc runs through the same helper with its own runtime cap (`+RTS -M<size> -RTS` plus `RLIMIT_DATA`, not `RLIMIT_AS`), `--sandbox`, and raw formats disabled.

### 7.4 Stored PDFs and download links

* The first PDF export of each revision is rendered and stored in `document_artifacts`, then returned for every later download. Artifact writes are insert-or-ignore followed by a re-read, so concurrent first exports return the same bytes.
* Typst gets a fixed creation timestamp (`--creation-timestamp`, the revision's `created_at` in seconds), so a re-render on the same toolchain is byte-identical.
* `font_fingerprint` is the SHA-256 of the sorted (relative path, SHA-256) list of every font file on `--font-path`. A stored PDF is from an older toolchain when its `typst_version` or `font_fingerprint` differs from the current values; the preview then shows a notice and offers the stored PDF. If an old revision no longer compiles, the user can re-render it with the current template as a new revision.
* REST export and `render_document` render a saved revision (default: latest), store it and report compile errors to the caller. `render_document` never saves a draft. Only REST export from a dirty web editor saves a revision first.
* REST export is `POST /api/v1/documents/{id}/export` and returns `{download_url, expires_at}`, the same signed link as `render_document`; the browser then navigates to it. There is one download endpoint, so browsers (including iOS Safari) and agents get the same headers. Two concurrent first exports may both compile; insert-or-ignore keeps one, and the export button disables itself while a request is pending.
* `render_document` returns a signed link scoped to (user, document, version, format), valid for `LINK_TTL`. With `include_file: true` it also returns the file as an MCP embedded resource.
* The link is served at `GET /dl/<payload>.<signature>`: the payload is unpadded base64url JSON `{u, d, v, f, exp}` (user, document, version, format `"pdf"`, expiry in whole Unix seconds) and the signature is unpadded base64url HMAC-SHA256 over the `<payload>` segment with `signing_key` (full specification in `docs/contracts/render_document.v1.md` and `docs/contracts/rest-routes.md` §7). It needs no session: the signature is the credential. The Host check applies; `must_change_password` does not. Malformed, expired (`now >= exp`), tampered, wrong-user (discontinued ownership), disabled-user and missing-artifact links all get the same 404 `not_found`, so a response reveals nothing about the document or the account. It serves stored bytes only.
* Download responses set `Content-Type: application/pdf`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` (initial; subject to the Phase 7 browser viewer probe and `frame-ancestors 'none'` fallback in §16 and `render_document.v1.md` §5.3), `Cache-Control: private, no-store`, `Referrer-Policy: no-referrer` and `Content-Disposition: inline`. The filename is built on the server from the document title (ASCII letters, digits, `-` and `_`, with spaces turned into `-` and other characters dropped, at most 80 characters, plus `.pdf`; fallback `resume.pdf`, or `cover-letter.pdf` for `kind: "cover_letter"` from Phase 12); no `filename*` form is sent.

## 8. Search

### 8.1 Chunks and keyword search

* `Chunks(entry, section)` in `internal/domain` produces the searchable pieces; its version is the chunk scheme.
* `chunk_id` is the highlight ID for highlight chunks and `<entry_id>:entry` for entry-level chunks. Only `text`, `longtext` and `highlights` fields are chunked; types without highlights produce one entry-level chunk.
* Every entry write (save, batch, restore, delete) rewrites that entry's `profile_chunks` rows in the same transaction; FTS triggers keep the index in step.
* `search_text` holds normalised text: `C++` → `cplusplus`, `C#` → `csharp`, `.NET` → `dotnet`, `Node.js` → `nodejs`, and similar. Queries are normalised the same way, tokenized, stopwords dropped, each term quoted and OR-ed.
* Hidden-section chunks are indexed and filtered at query time unless requested.
* The Phase 14 migration creates empty tables. At startup, if the stored chunk scheme version is missing or differs from the binary's, startup code rebuilds all chunks and runs the FTS `rebuild` before serving search.

### 8.2 Vectors and the reconcile loop

* Vectors live in `vectors.db`, owned by `adapters/vectorstore` with its own connection pool. It is derived data: if it is missing, unreadable or its format changes, `VectorStore.Reset` closes the pool, deletes the file and recreates it while the app keeps running.
* One reconcile loop in `internal/app` maintains vectors. It runs after each commit (for that user), at startup, and on a timer for all users (`RECONCILE_SWEEP`). It diffs `Store` chunks against `VectorStore.Embedded`, embeds missing or stale chunks through `Embedder` (never inside a transaction), writes them with `VectorStore.Upsert`, deletes vectors whose chunk no longer exists, and re-checks the hash before writing. Recent edits go before backfill.
* Ollama errors back off exponentially. A chunk that fails repeatedly is parked until its text changes.
* Search takes the nearest chunk IDs from `VectorStore`, then filters them against live chunks through `Store`, so deleted text never appears.
* **Generations:** state (pending / active / retired) lives only in `vectors.db`. If no active generation exists, a new one is active immediately and reports partial coverage. A model change creates a pending generation, which the loop fills after the active one. A model change while a generation is pending replaces it. A pending generation becomes active when every live, non-parked chunk embedded in the active generation is also embedded in it; the old one is then retired and its `vec0` table dropped.
* The embedder adds `nomic-embed-text` task prefixes (`search_document:` / `search_query:`).

### 8.3 Job-description matching

* The job description is split into requirement sentences, embedded in one batch, and each highlight is scored by its best-matching requirement (combination rule in §16).
* Keyword and vector results are merged with reciprocal rank fusion. If vectors are unavailable, results are keyword-only.
* Responses include `mode` and `coverage` (for example "keyword only, 40 of 52 highlights embedded").

### 8.4 Duplicate warnings

* The loop runs a KNN query for each newly embedded or changed highlight and records pairs within `DUPLICATE_DISTANCE` in `duplicate_pairs`.
* After a save the editor polls a duplicates endpoint for the saved highlights for about 3 seconds and shows a badge. A warm-up embed is sent when the editor or matcher opens.
* "Not a duplicate" dismissals are keyed by highlight IDs and text hashes, survive model changes, and reopen only when either text changes.

### 8.5 Embedding settings in 1.0

`EMBEDDING_BASE_URL`, `EMBEDDING_MODEL` and `EMBEDDING_KEEP_ALIVE` are environment settings (§11.5). At startup the app reads the model digest and dimension from Ollama; a change of (model, digest, dimension, chunk scheme) creates a new generation. A URL-only change does not re-index. If Ollama is unreachable, the app starts keyword-only and `/ready` reports degraded. An admin form may replace this in 1.x.

### 8.6 Adding a vector store

To support another vector database (pgvector, Qdrant, LanceDB):

1. Implement the `VectorStore` port in a new `internal/adapters/<name>`. The port uses only domain terms: chunk ID, user ID, text hash, generation, vector, distance.
   ```go
   type VectorStore interface {
       Upsert(ctx context.Context, gen string, items []VectorItem) error
       Delete(ctx context.Context, gen string, chunkIDs []string) error
       DeleteUser(ctx context.Context, userID string) error
       Nearest(ctx context.Context, gen, userID string, q []float32, k int) ([]VectorHit, error)
       Embedded(ctx context.Context, gen, userID string) (map[string]string, error) // chunk_id -> text_hash
       Generations(ctx context.Context) ([]Generation, error)
       CreateGeneration(ctx context.Context, g Generation) error // includes dimension and metric
       Activate(ctx context.Context, gen string) error
       Reset(ctx context.Context) error
   }
   ```
2. Store and search only. Filtering, fusion, duplicate detection, the loop and backoff stay in `internal/app`.
3. Assume no transactions with `Store`, and that all data may be lost at any time (the loop rebuilds it).
4. Pass the shared contract suite `vectorstoretest.Run(t, newStore)` (upsert, delete, user isolation, nearest order, generation switch, `DeleteUser`, `Reset`).
5. Wire it in `main.go`. A `VECTOR_STORE` setting is added only when a second adapter exists.

## 9. MCP

### 9.1 Scopes

Tokens hold a set of scopes. Write scopes imply `read`.

| Scope | Tools and prompts |
| --- | --- |
| `read` | `get_profile`, `search_profile`, `match_job_description`, `list_documents`, `get_document`, `render_document` |
| `documents:write` | `save_resume`, `save_cover_letter`; prompts `tailor_resume_for_jd`, `write_cover_letter` |
| `profile:write` | `add_or_update_profile_entry`, `batch_upsert_profile_entries`; prompt `improve_profile` |

* Token page presets: Read only; Tailoring (`read` + `documents:write`, default); Profile import (`read` + `profile:write`, expiry `PROFILE_TOKEN_TTL`). Every token holding `profile:write` expires within `PROFILE_TOKEN_TTL`, however it was created. An "advanced" option allows any combination.
* `tools/list` shows only tools the token's scopes allow. Calls to other tools are intercepted on `tools/call` and return `isError` with `forbidden`.
* `get_profile` (`docs/contracts/get_profile.v1.md`) has a full view and a summary view (`view: summary`: basics, sections and entry headers with IDs, dates and versions, without highlight text). From Phase 9 both views return each section's `version`, which snapshots leave out.
* `render_document` may store an artifact under a `read` token; the per-user render rate applies.
* `batch_upsert_profile_entries` accepts optional `basics` and `sections` (create or rename) in the same revision. A new entry names a section created in the same call by its request-local `ref` (`profile-write.v1.md`).
* Agent writes record `api_token_id`; the history shows the token name.
* Profile history, restore and checkpoints are browser-only: no scope, tool or resource exposes them.

### 9.2 Contract rules

1. Unknown or foreign IDs reject the whole call and list the bad IDs. A tool that resolves IDs in more than one step lists every bad ID of the first failing step, in the step order its contract fixes (`save_resume`: target, then profile references).
2. Highlights are matched by ID (with ID = update, without = new); deletion only via `remove_highlight_ids`. MCP writes merge Introductions (summary variants) by ID the same way and cannot delete them. An optional entry data field omitted on update is cleared; omitted display flags are kept.
3. Write tools accept an optional `idempotency_key` (per token, `IDEMPOTENCY_TTL`). A retry returns the original result; a different payload with the same key returns `idempotency_key_reused`. The request hash covers the tool name and the canonical JSON of the parsed input, without the key, so reordered keys still match. The key is checked before the version check.
4. Errors use `structuredContent.error { code, message, details[] }` with `isError: true`. Validation details are `{ index, field, message }` (`index` is the item's position in a list input such as a batch, omitted for single-item input). Codes: `conflict`, `forbidden`, `not_found`, `invalid_input`, `unsupported_schema_version`, `unsupported_field`, `idempotency_key_reused`, `rate_limited` and `busy` (details `[{ retry_after_s }]`), `render_failed` (details `[{ category }]`, plus server-written `message` for `missing_font` before Typst runs; never compiler stderr), `internal_error`. `details` is always a list of objects whose unused fields are omitted, and is itself omitted when empty (never `null` or `[]`); a real `index` of `0` is sent.
5. `save_resume` accepts `schema_version` N and N-1. Fields for phases not yet built are rejected with `unsupported_field`; keys the contract does not define are `invalid_input`. For nested single-item input, `field` is a path with bracketed positions (`content.sections[0].entries[1].highlight_ids[2]`) and `index` is omitted.
6. Output schemas are `type: object` with a `oneOf` of the result and error shapes. Every result also carries its JSON as a text content block. The Phase 5 Go SDK probe (`backend/internal/transport/mcp/probe_test.go`) verified that `github.com/modelcontextprotocol/go-sdk` v1.9.1 and `github.com/google/jsonschema-go` v0.4.3 accept root `type: object` + `oneOf` output schemas in `tools/list` and preserve `structuredContent` alongside `isError: true`. Before `save_resume` was registered (CHIT-25, 2026-12-13), Claude Code 2.1.346, Codex CLI 0.177.4, Antigravity CLI 1.5.30 (the successor to Gemini CLI) and Cursor's agent CLI (which now runs as Grok Build 2.0.15) also accepted both constructs against the `save_resume` output schema, so the documented compatibility fallback in `docs/contracts/mcp-tools.md` (section 5.3) can still be proposed and approved if a target client rejects either construct.
7. Updates require `expected_version`.

Sentinel error mapping:

| Error | HTTP | MCP code |
| --- | --- | --- |
| `ErrNotFound` | 404 | `not_found` |
| `ErrConflict` | 409 | `conflict` |
| `ErrInvalidInput` | 400 | `invalid_input` |
| `ErrForbidden` | 403 | `forbidden` |
| `ErrUnauthorized` | 401 | none (rejected with HTTP 401 before MCP) |

The other codes in rule 4 are carried by the coded `domain.Error`. MCP returns every `tools/call` error as a tool result with `isError: true`, and (from Phase 12) returns `prompts/get` scope denials (`-32003` with `data.error.code: "forbidden"`) and argument validation errors (`-32602` with `data.error.code: "invalid_input"`) as JSON-RPC errors because `GetPromptResult` has no `isError` flag (`errors.v1.md`, `save_cover_letter.v1.md` §4.4); REST uses these statuses:

| Code | HTTP |
| --- | --- |
| `unsupported_schema_version`, `unsupported_field` | 400 |
| `invalid_input` for a body over the 1 MB cap | 413 |
| `idempotency_key_reused` | 409 |
| `rate_limited` | 429 with `Retry-After` |
| `busy` | 503 with `Retry-After` |
| `render_failed` | 500 |
| `internal_error` (unexpected failure; logged with the request ID, its cause never returned) | 500 |

REST uses the same error body as MCP: `{ code, message, details[] }`. `huma.NewError` is overridden once at setup, so Huma's own validation errors and the generated OpenAPI error schema use this body too, and the SPA switches on `code`. Huma's 422 validation status becomes 400 `invalid_input`. Rejections outside Huma (Host check, cross-origin, unmatched `/api/*`, session and `must_change_password` gates) write the same body through one helper; the HTTP-only codes are `unauthorized` (401), `method_not_allowed` (405) and `misdirected_request` (421).

### 9.3 Contract files

Each file lives in `docs/contracts/` and is written and approved by the maintainer before its phase.

| File | Before phase |
| --- | --- |
| `rest-routes.md` (path, method, auth, phase) | 3 |
| `errors.v1.md` (error body, codes, HTTP statuses) | 3 |
| `profile-snapshot.v1.md` (snapshot content, canonical bytes, `content_hash`) | 4 |
| `mcp-tools.md` (transport, scopes, tools matrix, output schema, errors) | 5 |
| `get_profile.v1.md` (inputs, full and summary layouts, versions, field definitions) | 5 |
| `save_resume.v1.md` (`save_resume`, `list_documents`, `get_document`; targeting, idempotency, phase-gated fields) | 6 |
| `resume-content.v1.md` (frozen `content_json`) | 6 |
| `template-data.v1.md` (`data.json`, `theme.json`, template rules, compile fixture) | 6 |
| `render_document.v1.md` (with signed-link format) | 7 |
| `profile-write.v1.md` | 9 |
| `save_cover_letter.v1.md` and `cover-letter-content.v1.md` (with prompts) | 12 |
| `search_profile.v1` | 14 |
| `match_job_description.v1` | 15 |

## 10. Security

* **Passwords:** Argon2id (m=19 MiB, t=2, p=1, parameters stored in the hash) through the `PasswordHasher` port, behind a semaphore of 2.
* **Tokens:** session and API tokens are random, shown once, stored as SHA-256 hashes. API tokens use the recognizable prefix `cgt_` (followed by 32 random bytes in base64url) for secret scanning.
* **Cookies:** `HttpOnly`, `SameSite=Lax`, `Secure` from `COOKIE_SECURE` (plain-HTTP LAN deployments are supported).
* **Cross-site protection:** Go's `net/http.CrossOriginProtection` wraps every state-changing `/api/v1` route and `/mcp`, with `APP_BASE_URL` trusted. Requests with neither `Origin` nor `Sec-Fetch-Site` (non-browser clients) are allowed. Over plain HTTP the check relies on `Origin` vs `Host`.
* **Host check:** `Host` must match `APP_BASE_URL`, except `/health` and `/ready`; a mismatch gets 421 Misdirected Request. Middleware order: Host, cross-origin, auth, member check, password gate, role. Rejections are logged without cookies or tokens.
* **Member check:** every `session` route except `GET /auth/me` and `POST /auth/logout` requires `X-Chitragupta-Member: <user_id>` to match the session's user, so a page holding one member's data cannot read or write as another who has since signed in. A missing or different value is 409 `conflict` on `field: member`. `POST /auth/login`, `/dl/` and `/mcp` are unaffected (`rest-routes.md` section 1).
* **Client IP:** if the direct peer is in `TRUSTED_PROXIES`, the client IP is the rightmost `X-Forwarded-For` address not in that list; otherwise it is the socket address.
* **`/mcp`:** Bearer tokens only; never session cookies. Every method other than `POST` on `/mcp` returns 405 with `Allow: POST` (stateless mode offers no stream or session).
* **Content Security Policy:** `default-src 'self'`; `script-src 'self' 'sha256-…'` (computed at startup from the inline bootstrap script in the embedded `index.html`); `style-src 'self' 'unsafe-inline'` (retained after the Phase 1 Playwright probe confirmed SvelteKit injects an inline style that `style-src 'self'` blocks in Chromium and WebKit); `img-src 'self' blob:`; `base-uri 'none'`; `form-action 'self'`; `frame-ancestors 'none'`.
* **Untrusted text:** Markdown and job descriptions are never rendered as HTML. SVG previews are shown only through `<img>`.
* **Revocation:** changing your own password revokes your other sessions and keeps the current one; setting a temporary password or disabling a user revokes all sessions. Disable also rejects API tokens and signed links. `must_change_password` is enforced on every `/api/v1` route except login (which has no session context), change-password, logout and `GET /auth/me` (which reports the flag so the SPA can redirect); it does not block MCP tokens.
* **Throttling:** per client IP and per username on login (and on signup in 1.x), `LOGIN_RATE`. MCP write tools are limited per user (`WRITE_RATE`). Each throttle (login by IP, login by username, MCP writes by user, export by user) is its own instance capped at 10,000 entries; login checks the IP first. A bucket is idle once fully refilled; at the cap, idle buckets are swept first, and only if none is idle is a new key refused (active buckets are never dropped). A sweep runs at most once a second, so a full instance with no idle bucket refuses new keys without rescanning.
* **Signing key:** stored in the database, so backups contain it and a restore restores it (accepted). Backups also contain password and token hashes and are labelled sensitive. The key is 32 bytes from `crypto/rand`; `chitragupta admin rotate-signing-key` replaces it, and the new key takes effect at the next start, invalidating every outstanding link.

## 11. Operations

### 11.1 Migrations

* Numbered steps embedded in the binary, each in its own transaction, recorded in `PRAGMA user_version`. A step is a `.sql` file or a registered Go function; each number is exactly one step, so a phase that needs both takes two numbers.
* Every database sets `PRAGMA application_id` to the fixed constant `0x43484750` ("CHGP", step `0001`); a file with a different `application_id` is refused. A new file (no tables, `user_version` 0, `application_id` 0) is fresh: it is migrated without a pre-upgrade backup.
* Startup also refuses a symlinked database file, a non-empty `-wal` file beside a missing or empty database (SQLite would discard it), a database file it cannot write, and the app's `application_id` with `user_version` below 1.
* 0.x migrations use `user_version` 1-999. The 1.0 baseline sets 1000. From Phase 17, a database with `user_version` 1-999 is refused with a "start fresh" message, before any backup.
* Before 1.0, merged migrations are not edited; changes add new steps. Phase 17 replaces all 0.x steps once with the 1.0 baseline. From v1.0.0, migration files never change after merge.
* A failed migration exits non-zero, leaving `user_version` at the last successful step. If the database is newer than the binary, the app refuses to start and names the newest `pre-upgrade-<running version>-to-*` backup whose schema it can open (or says none exists).
* Table rebuilds that need `foreign_keys=OFF` are not allowed. `vec0` tables are created by the vector adapter, not the runner.
* Derived data (chunks, FTS, vectors) is rebuilt by startup code keyed on stored scheme versions (§8.1, §8.2).

### 11.2 Backups and restore

* **Files:** main database `DATA_DIR/chitragupta.db`; backups in `DATA_DIR/backups/` as `nightly-<ts>.db`, `manual-<ts>.db` and `pre-upgrade-<from>-to-<to>-<ts>.db`.
* `chitragupta backup` runs alongside the server and prints the saved file path. It writes a consistent copy with `VACUUM INTO`, then requires `PRAGMA integrity_check` to return `ok` before renaming the temporary file. Backup names use UTC timestamps with millisecond precision (`20060102T150405.000Z`). Treat backups as sensitive because they contain the instance's data.
* The Phase 2 probe confirmed that modernc SQLite can run `VACUUM INTO` on the server's reader pool and on a separate connection opened with `mode=ro`. Both copied committed WAL data during an active write transaction. The CLI uses a read-only connection so it can run without the server lock or migrations.
* If a nonempty WAL has no shared-memory index, backup leaves the files untouched. Start the database with a compatible Chitragupta server so SQLite can recover the index.
* Backups serialize through a separate lock in the backup directory. A backup removes abandoned temporary copies under that lock before writing a new one. If the UTC clock falls behind the latest manual or pre-upgrade backup filename, the next filename of that kind advances by one millisecond from the latest stored timestamp. Manual retention finishes before the CLI prints the result and releases the lock.
* **Upgrade backup:** at startup, if a database exists and is not fresh (§11.1), the app first checks its schema. If the schema is newer than the binary (or 0.x), it refuses to start without taking a backup. A database with tables but no `last_started_version` is a first install interrupted mid-migration; migrations resume without a backup. Otherwise, if the running version differs from `last_started_version` or migration steps are pending, it writes a pre-upgrade backup and then stores `pre_upgrade_pending=<from>-><to>` in `system_settings`; a restart with a matching marker (after a failed migration) skips the backup. Every backup removes the marker from its copy, so a restored backup never contains it and upgrading again after a rollback writes a new backup. If the backup fails, it exits without touching the database. `last_started_version` is written, and the marker cleared, only after all migrations succeed. Version strings are semver tags or `dev`, so they are safe in file names; any other build stamp, such as a commit hash, is tracked as `dev`. A migration that fails during an upgrade names the backup to restore. Pre-upgrade retention runs on every start once the server is listening; if it fails, the server logs a warning and serves.
* **Other backups:** admin button (also downloads the file), optional nightly schedule (`BACKUP_NIGHTLY_AT`).
* **Retention:** `BACKUP_KEEP_NIGHTLY`, `BACKUP_KEEP_PRE_UPGRADE`, `BACKUP_KEEP_MANUAL`.
* **Off-host copy** is the operator's job; the download button supports it.
* **Server lock:** the server holds an exclusive `flock` on `DATA_DIR/chitragupta.lock` for its lifetime.
* **Restore:** `chitragupta restore <file>` takes the lock or exits with "server is running", and passes the held lock to the adapter's restore, which cannot run without it. It opens the backup read-only and requires our application ID, a supported schema and `integrity_check` = `ok`, then stages a copy beside the live file and checks that copy again. Only then does it move the current `chitragupta.db`, `-wal` and `-shm` (whichever exist) to `DATA_DIR/replaced-<ts>/` (created only when there is something to move) and rename the staged copy into place; if any step fails, the moved files are put back. A foreign, damaged, too-new or live-database source leaves the live files untouched. It never migrates, and (from Phase 15, in the composition root, because the vector adapter owns the file) deletes `vectors.db`. Run it with the service stopped, for example `docker compose run --rm app restore <file>`. Rollback: restore the pre-upgrade backup, then start the older tag.
* **Subcommands** never migrate. `seed`, `admin set-password`, `admin create-user`, `admin create-token` and `admin rotate-signing-key` refuse unless `user_version` equals the binary's ("start the server once first"). `backup` and `restore` work on any supported schema. `seed` and the `admin` subcommands take no lock and run beside a live server (their writes use the same `BEGIN IMMEDIATE` transactions); `seed --force-dev` and `restore` take the lock.
* **`seed`** creates the fictional user `demo` (it writes only the password to stdout, once; logs go to stderr) and loads the fixture embedded from `backend/seeddata/` through `internal/app` use cases. It refuses when any non-admin user exists unless `--force-dev`, which replaces only `demo` (delete, then recreate) and takes the server lock, so a destructive dev reset needs the server deliberately stopped. `demo` is created with `must_change_password = 0`.
* **CLI passwords** are read from stdin, never arguments, and must be a single line (a browser password field drops line breaks, so a multi-line password could never sign in there). `admin create-user` creates a member with `must_change_password` set. `admin set-password` does not set `must_change_password` on the admin's own account; for a member it sets the flag and revokes every session.
* **`admin rotate-signing-key`** replaces `signing_key`; the new key takes effect at the next start and invalidates outstanding links.
* **`healthcheck`** performs `GET http://127.0.0.1:<port>/health` with the port taken from `LISTEN_ADDR`, exits 0 or 1, and does not open the database.
* Deleted user data remains in older backups until retention removes them.

### 11.3 Observability

* Structured logs with `log/slog` and a request ID through app, adapters, loop and subprocesses (`CHITRAGUPTA_REQUEST_ID`). Never log tokens, cookies, profile text, job descriptions or Markdown bodies; log IDs and sizes.
* `/health`: liveness. `/ready`: 200 with `status: ok`, or 200 with `status: degraded` when Ollama or vectors are unavailable; 503 when the database is not open or not migrated. Fields (schema version, `vec_version()`, Typst version, Ollama reachability, reconcile backlog, build version) appear from the phase that adds them. The Typst version is read once at startup by running `typst --version` through `sandbox-exec`.
* Render failures are reported with their category (§7.3), plus a Pandoc conversion category in 1.x.
* `/admin` status: backups (last time, size, integrity), generation coverage and progress, reconcile backoff and parked chunks, revision count and size, artifact count and size, 409 counts, idempotency replays, memory. In 1.x: stored settings that differ from the environment.
* Every MCP request is logged with `request_id`, `user_id`, token ID, JSON-RPC method, tool, outcome and duration, including `initialize`, `tools/list` and protocol rejections.

### 11.4 Resource targets

* Steady-state container RAM under 150 MB. Typst compile spikes (and Pandoc spikes in 1.x) are excluded. The container memory limit should be at least 150 MB + `RENDER_WORKERS` × `RENDER_MEM_MB`.
* `GOMEMLIMIT` defaults to 100 MiB (set with `debug.SetMemoryLimit` when the variable is unset); SQLite `cache_size` is 2 MB per connection (both calibrated in Phase 7).
* Targets are measured on CI arm64 runners before 1.0 and re-measured on a maintainer deployment at the 1.0 release.
* **Measured in Phase 7** (native GitHub-hosted runners, `docker stats` in the smoke job summary, fictional seed profile, PR #59): idle steady state 26.75 MiB on amd64 and 26.71 MiB on arm64; after one export (compile finished, 21,144-byte PDF) 28.71 MiB and 28.98 MiB. Both are far under the 150 MB target, so no fallback applies. The effective limits during these runs were the defaults: `RENDER_MEM_MB` 512, `GOMEMLIMIT` 100 MiB and SQLite `cache_size` 2 MB per connection (`-2000` KiB). The compile completed under the 512 MB address-space cap on both architectures, so the defaults stay. The smoke samples RAM when idle and after the compile, not at the Typst peak; the 150 MB + `RENDER_WORKERS` × `RENDER_MEM_MB` container limit remains the planned sizing, and the peak is re-measured with the 1.0 rehearsal.

### 11.5 Defaults and limits

Every key marked "env" is read from the environment on every start. "Constant" rows are compiled in. Only settings editable in `/admin` (none in 1.0; `allow_open_signup` and `new_signups_can_edit_templates` in 1.x) are seeded from the environment once, after which the stored value wins. Durations use Go `time.ParseDuration` syntax.

| Setting | Default | Key |
| --- | --- | --- |
| Listen address | `:8080` | `LISTEN_ADDR` (env) |
| Base URL | none (required) | `APP_BASE_URL` (env) |
| Data directory | `/data` | `DATA_DIR` (env) |
| Secure cookies | `false` | `COOKIE_SECURE` (env) |
| Trusted proxies | none | `TRUSTED_PROXIES` (env, CIDR list) |
| Bundled fonts | `/usr/share/chitragupta/fonts` | `BUNDLED_FONTS_DIR` (env; changed only for local development and tests) |
| Custom fonts | `/fonts` (optional; missing or empty uses bundled fonts only) | `CUSTOM_FONTS_DIR` (env, Phase 11) |
| Ollama URL | none (vectors off) | `EMBEDDING_BASE_URL` (env) |
| Ollama model | `nomic-embed-text` | `EMBEDDING_MODEL` (env) |
| Ollama keep-alive | `5m` | `EMBEDDING_KEEP_ALIVE` (env) |
| Ollama request timeout | `30s` | `EMBEDDING_TIMEOUT` (env) |
| SQLite busy timeout | 5000 ms | `DB_BUSY_TIMEOUT_MS` (env) |
| Reader pool size | 4 | `DB_READERS` (env) |
| Render workers | 2 | `RENDER_WORKERS` (env) |
| Render memory cap | 512 MB (calibrated in Phase 7) | `RENDER_MEM_MB` (env) |
| Render timeout | `5s` | `RENDER_TIMEOUT` (env) |
| Render queue | 8 (exports); waiting previews use a separate queue of `max(1, floor(RENDER_QUEUE / 2))`, a cap of 2 active previews per user held through response write, and a 30 s preview write deadline (kept after the Phase 11 measurement, §7.3) | `RENDER_QUEUE` (env) |
| Export rate (`render_document` and REST export) | 30 per minute per user | `RENDER_RATE` (env) |
| MCP write rate (`save_resume` and later write tools) | 60 per minute per user | `WRITE_RATE` (env) |
| Render output cap | 20 MB | constant |
| Open PDF downloads | 8 at once, then 503 `busy` with `Retry-After`; a response write must finish within 2 minutes | constants |
| Session lifetime | `720h`, renewed on use at most once a day at the default (when less than `SESSION_TTL` minus `min(24h, SESSION_TTL/2)` remains) | `SESSION_TTL` (env) |
| Signed link lifetime | `15m` | `LINK_TTL` (env) |
| `profile:write` token expiry | `24h` | `PROFILE_TOKEN_TTL` (env) |
| Idempotency retention | `24h` | `IDEMPOTENCY_TTL` (env) |
| Login throttle | 5 per minute per client IP and username | `LOGIN_RATE` (env) |
| Duplicate threshold | cosine distance 0.15 (calibrated in Phase 16) | `DUPLICATE_DISTANCE` (env) |
| Nightly backup time | empty (off), UTC `HH:MM` | `BACKUP_NIGHTLY_AT` (env) |
| Backups kept | 7 nightly, 5 pre-upgrade, 5 manual | `BACKUP_KEEP_NIGHTLY`, `BACKUP_KEEP_PRE_UPGRADE`, `BACKUP_KEEP_MANUAL` (env) |
| Reconcile sweep | 10 minutes | `RECONCILE_SWEEP` (env) |
| Loop backoff | 1 s doubling to 5 min | constant |
| Chunk parking | after 5 failures | constant |
| `last_used_at` write throttle | once per minute | constant |
| Maintenance tick (delete expired sessions and idempotency rows in 500-row transactions until none are left) | hourly | constant |
| Rate-limiter entries (one instance each for login by IP, login by username, MCP writes by user, export by user) | 10,000 per instance; fully refilled buckets are idle and swept first (at most one sweep a second); if none is idle, new keys are refused | constant |
| Password rules | at least 12 characters | constant |
| Username rules | `[a-z0-9_.-]{3,32}` | constant |
| Request body limit (`/api/v1` and `/mcp`, one shared middleware) | 1 MB (job description 64 KB, batch 200 entries) | constant |
| Revision grouping gap | 10 minutes | frontend constant |
| Preview debounce | 300 ms | frontend constant |
| Open signup (1.x) | off | `allow_open_signup` (admin, seeded once) |
| New signups can edit templates (1.x) | off | `new_signups_can_edit_templates` (admin, seeded once) |

`ADMIN_USERNAME` and `ADMIN_PASSWORD` are read only when no admin exists. A forgotten admin password is reset with `chitragupta admin set-password`.

### 11.6 User lifecycle

* **Password change:** revokes the user's other sessions; the current session stays.
* **Disable:** revokes sessions; API tokens and signed links are rejected.
* **Temporary password:** revokes sessions and sets `must_change_password`.
* **Hard delete:** removes every row the user owns in one transaction, including explicit deletes from the FTS index, then calls `VectorStore.DeleteUser` (outside the transaction; the reconcile loop removes anything left over). A contract test lists every table through `sqlite_schema` except a short allowlist of shared tables. It seeds a second user and records each table's row count, seeds the user to delete and fails if any listed table gained no row, then deletes that user and requires the counts to match the baseline. Child tables without `user_id` are covered, and a new table must be seeded or allowlisted. `DeleteUser` and the test exist from Phase 3; every phase that adds a user-owned table extends the delete, and Phase 13 adds only the route and screen. In 1.x, template versions referenced by other users are kept with `owner_user_id` null and hidden.
* **Export:** a zip with `profile.json` (JSON Resume; custom sections under `x-chitragupta-sections`, entry `custom{}` under `x-chitragupta`), `chitragupta.json` (profile, revisions, checkpoints, documents, document revisions) and `pdf/` (stored artifacts).

## 12. Build and Release

### 12.1 Container image

* Runtime base `gcr.io/distroless/static:nonroot` (pinned by digest), running as UID/GID 65532. This UID is permanent; any later base image must keep it. Bind-mounted data folders must be owned by 65532.
* Contents: the static Go binary, Typst musl build, bundled fonts (static regular, italic, bold and bold italic files of Inter, Source Sans 3, Source Serif 4, IBM Plex Serif and Lato, all OFL; Typst's built-in fonts remain available), `LICENSE`, `THIRD_PARTY_NOTICES`. Pandoc's static build is added in 1.x.
* Every downloaded archive is pinned by SHA-256, and base images are pinned by digest. `build/typst.lock`, `build/fonts.lock` and `build/scanners.lock` hold the URLs and hashes; `build/fetch.sh` is the only downloader for Docker, CI and development.

### 12.2 CI gate

One gate, run on every push and pull request to `main`, on GitHub-hosted runners only:

* Backend: `go test -race ./...` once on `ubuntu-24.04` with Typst and the bundled fonts present (`CHITRAGUPTA_REQUIRE_TYPST=1`), so render and sandbox tests run under `-race`; `go vet ./...`.
* Frontend: `pnpm check`, `pnpm lint`, `pnpm test --coverage`.
* Coverage minimums: `scripts/check-coverage.sh` checks the profile of the backend test run, each package measured by its own tests (statements): total 90; `internal/domain` and `internal/app` 95; `internal/adapters/argon2` 90; `internal/adapters/typst`, `internal/transport/http`, `internal/transport/mcp` and `cmd/chitragupta` 85; `internal/adapters/sqlite` 76; `internal/sandbox` 20 (the sandboxed child is not measured); any other package 75. A package of the checkout that has statements and is absent from the profile fails the check. `cmd/gen-openapi`, `internal/sandbox/testhelper`, `internal/transport/http/web`, `seeddata` and `templates` are not measured. Vitest thresholds in `frontend/vite.config.ts` cover `src/**/*.ts`: lines 92, statements 92, branches 83, functions 95. `.svelte` components are not measured; Playwright covers screens.
* Generated files: regenerate the OpenAPI spec and TypeScript types; fail on any diff in those paths.
* CSP: a Go test asserts that the CSP header lists exactly the hashes of the inline scripts in the embedded `index.html`, and that the page has no other inline script or event-handler attribute. CI runs it after `pnpm build` with `CHITRAGUPTA_REQUIRE_WEB_DIST=1`, which fails if the embedded page is still the committed placeholder.
* Migrations: upgrade every fixture database (`backend/testdata/fixtures/vX.Y.Z.db`, from v1.0.0 on) with the current binary and check row counts, snapshot upgrades and a completed rebuild.
* Images: build natively on `ubuntu-24.04` (x64) and `ubuntu-24.04-arm`, boot each, and run the smoke test (no push). The arm64 job also reruns the Typst-dependent tests with `-race`, so render limits are tested on both architectures, and (from Phase 11) runs the preview timing benchmark in its own step without `-race` (p95 < 500 ms across 20 sequential runs after 1 warm-up on a fictional 3-page resume with default `RENDER_WORKERS`), followed by a contention and `draft_id` churn step that checks export priority and clean-up. Both tests skip unless `CHITRAGUPTA_PREVIEW_BENCH=1`.
* End-to-end: in sharded jobs after the image job (1 Chromium shard and 3 WebKit shards, each loading the built amd64 image artifact), Playwright runs `frontend/e2e` against the built container (its global setup starts the image named by `E2E_IMAGE`, or the local binary outside CI, seeds the fixtures, and exposes reusable demo and admin sessions), reached through a non-localhost hostname so plain-HTTP behavior is real, with retries and traces on failure.
* Web UX checks: as each walking-skeleton screen ships, use Playwright at a mobile viewport to verify at least 44 × 44 CSS px hit areas for its interactive controls (§3.6). On the built SPA served over plain HTTP, fail if the screen requests UI assets from another origin or emits a CSP violation. Verify credential selection and manual copying in real iOS Safari.
* sqlite-vec contract tests and `vectorstoretest` on both architectures.
* Embedder tests use a fake `Embedder`; an optional job runs real Ollama.
* On a Typst upgrade, compile every built-in template and a set of stored sample revisions.
* Exits marked "(manual)" are checked by the maintainer and recorded in the pull request.

Security scans run in a second workflow (`security.yml`) on every push and pull request to `main` and weekly:

* `govulncheck` (reachable Go vulnerabilities), `pnpm audit --audit-level high` and Gitleaks (history reachable from the checkout; every branch and tag on weekly and manual runs) fail the run. An ignored advisory is listed with its reason in `frontend/pnpm-workspace.yaml`; a Gitleaks false positive is allowlisted by fingerprint in `.gitleaksignore`.
* Opengrep reports findings without failing. Its community rules are pinned, have had no commit since January 2025, and do not analyze `.svelte` files.
* Dependabot opens weekly update pull requests. Dependabot alerts cover Go modules and the frontend lockfile; an advisory ignored for `pnpm audit` still appears there until it is dismissed on GitHub.
* CodeQL and GitHub secret scanning are added when the repository is public.

### 12.3 Release workflow

The release workflow runs on a pushed tag matching `v*.*.*`, including `-rc.N`.

1. Each architecture job builds its image, pushes it by digest only, and runs the smoke test against `<repo>@sha256:<digest>`. The amd64 job also runs the Playwright suite.
2. The merge job first checks the GHCR package is public and fails closed with make-public instructions when it is not; the maintainer makes it public and re-runs the job. It then creates the multi-arch manifest and tags it `:sha-<commit>`, `:vX.Y.Z` (or `:vX.Y.Z-rc.N`) and `:edge`. From v1.0.0, final releases also move `:stable`.

The release workflow scopes Docker login to each digest push and pull step and the manifest publishing step. Those steps pass the token from their environment to Docker over standard input and log out when the shell exits. Smoke tests and Playwright use the already-pulled digest after logout. The pull request CI workflow needs only read access to the repository and runs against locally built images.

### 12.4 Smoke test (staged)

* From Phase 1: `/health` returns 200; a mismatched `Host` is rejected on a non-health route; the image's Typst compiles a tiny fixture with the bundled fonts and a fixed timestamp.
* Typst 0.15.1 timestamp probe (Phase 1): `--creation-timestamp <unix seconds>` gives byte-identical PDFs for one value and different bytes for another, and `SOURCE_DATE_EPOCH` gives the same bytes as the flag. Use the flag (§7.4).
* From Phase 5, `seed` runs before any `admin create-user`, because `seed` refuses once another non-admin user exists.
* From Phase 5: unauthenticated POST `/mcp` returns 401; bad `Origin` returns 403; missing `Origin` is not rejected; a user and token created with `chitragupta admin create-user` and `create-token --scopes … --print` can run `initialize` and `tools/list`.
* From Phase 7: a sample PDF compiles inside the container, and the full journey runs on both native images: `seed` creates `demo`, a `read,documents:write` token calls `get_profile`, its live IDs go to `save_resume`, `render_document` returns a signed link, and `GET /dl/<token>` returns 200, a `%PDF` body matching the reported `sha256`, `application/pdf` and `Content-Disposition: inline`, while a tampered link returns 404. The job summary also records idle RAM and RAM after the render (§11.4). Manual viewer check (2026-12-16, plain HTTP via Caddy, fictional `demo` resume): iOS Safari, desktop Firefox and desktop Chrome each displayed the PDF inline under the download CSP `default-src 'none'`, so the `frame-ancestors 'none'` fallback is not needed. `include_file: true` check (same day, Claude Desktop over a local `mcp-remote` bridge): the 29.5 KB tool response (a 514-character text part and a 20.7 KB embedded `application/pdf` resource) was accepted, the client attached the file with a matching SHA-256 and showed it in its viewer.
* From Phase 12: a sample cover letter compiles.

## 13. Dependencies and License

* **License:** GPL-3.0.
* **Third-party notices** (`THIRD_PARTY_NOTICES`, hand-maintained; a CI step builds the binary and fails when `go version -m` lists a linked module the file does not mention): Typst (Apache-2.0, license and NOTICE), sqlite-vec (MIT), modernc SQLite (BSD-3 / public domain), Go modules linked into the binary, the bundled frontend runtime, bundled fonts (OFL), and Pandoc in 1.x (GPL-2.0+, with a source link).
* **Pre-approved dependencies:**
  * Go: `github.com/modelcontextprotocol/go-sdk`, `golang.org/x/crypto`, `modernc.org/sqlite` (with `/vec`), `github.com/danielgtaylor/huma/v2`, `github.com/google/jsonschema-go`.
  * Frontend: `svelte`, `@sveltejs/kit`, `@sveltejs/adapter-static`, `@sveltejs/vite-plugin-svelte`, `vite`, `vitest`, `@vitest/coverage-v8`, `typescript`, `svelte-check`, `eslint` (with Svelte/TypeScript plugins), `prettier`, `prettier-plugin-svelte`, `openapi-typescript`, `openapi-fetch`, `diff`.
  * Dev and CI only: `@playwright/test`.
  * Anything else needs maintainer approval.
* **pnpm:** pinned with `packageManager`; `pnpm/action-setup` in CI; `npm i -g pnpm@<version>` in the Docker build stage.
* **UI styling:** use plain CSS with semantic custom properties and Svelte scoped styles. Tailwind CSS, Sass/SCSS and UI component libraries are outside the frontend stack. Ship CSS from the SPA origin under §10.

## 14. Roadmap

### 14.1 Rules for every 1.0 phase

1. Layered code, narrow features: each phase builds the layers it needs properly, with tests, for a small feature set.
2. One exit check list per phase, with at least one failure-mode check.
3. Expensive parts are built in final shape when first created: the data model and ports, the SQLite schema, MCP auth and scopes, the contract files (§9.3) and the rendering sandbox.
4. The CI gate (§12.2) stays green.
5. Contract files are written and approved before the phase that implements them (§9.3).
6. Each stack claim is verified in the first phase that depends on it (§16).
7. Development uses the fictional seed profile only (`chitragupta seed`), apart from the maintainer's throwaway import at the end of Daily use.
8. Before v1.0.0 there is no `:stable`; releases publish `:sha-<commit>`, `:vX.Y.Z` or `:vX.Y.Z-rc.N`, and `:edge` (§12.3).
9. Before pushing frontend changes, run `pnpm test:e2e` locally.

### 14.2 Phases

#### Walking skeleton (1.0)

The web UX follows §3.6. Phase 3 covers Sign In, Change Password and Admin Users. Phases 4 and 5 add the Master Profile and API Tokens. Phase 6 adds the Documents list and read-only document detail. Phase 7 adds Download PDF to the detail page.

| # | Phase | What gets built | Exit |
| --- | --- | --- | --- |
| 1 | Repo and pipeline | Module layout; SvelteKit shell embedded per §3.1 (real 404 for `/api/*` and `/mcp`); `/health`, `/ready`, `slog`, the `healthcheck` subcommand (the image's `HEALTHCHECK`); Host check and CSP with the static hash test; Playwright e2e scaffold; distroless image (UID 65532) with Typst and fonts, SHA-pinned; native-runner CI and release workflows; `LICENSE`, `THIRD_PARTY_NOTICES`; `.gitignore` for `.env`, `*.db`, `*.db-wal`, `*.db-shm` (except fixtures); ghcr package made public. | Image boots on amd64 and arm64 in CI; the CSP hash test and a Playwright smoke page pass; a mismatched `Host` is rejected; idle RAM recorded. |
| 2 | Storage foundation | WAL, one writer (`BEGIN IMMEDIATE`) and reader pool; schema conventions (§5.0); migration runner (`user_version` from 1, `application_id`, `.sql` and Go steps, refuse newer and foreign schemas); `Store.InTx`; UUIDv7; sentinel errors; server lock; `backup` and `restore` subcommands; upgrade backup at startup; storage contract tests. | Contract tests pass; a failing migration step exits non-zero, leaves `user_version` at the last successful step, and a restart creates no second pre-upgrade backup; restore round-trips a backup and refuses while the server runs. |
| 3 | Admin and login | `rest-routes.md`, `errors.v1`; admin bootstrap; `PasswordHasher` with Argon2id; sessions; login throttling with `TRUSTED_PROXIES`; admin creates users; `must_change_password`, `disabled_at`, `can_edit_templates`; `admin set-password` and `create-user`; Huma, OpenAPI and TypeScript client with CI diff check; `CrossOriginProtection`. | Admin creates a user who logs in; admin gets 403 on a user-only test route; a changed `ADMIN_PASSWORD` does not overwrite a rotated one; the CLI recovers a forgotten admin password; a temporary password forces a change. |
| 4 | Profile core | `profile-snapshot.v1`; `profile_basics`, `profile_sections` (defaults on user creation and for existing non-admin users), `profile_entries` with hand-written and field-definition types and soft delete; plain forms; revision append on every save; version columns with 409; `chitragupta seed` with its guard. | The seed profile loads and survives a restart; another user cannot see it; admin gets 403 on profile routes; an identical save creates no revision; a stale version returns 409. |
| 5 | MCP connection | `mcp-tools.md`, `get_profile.v1`; API tokens with scope sets, presets and expiry; `/mcp` stateless, Bearer-only, scope interception; `get_profile` (full and summary views, versions, field definitions); token page with copy fallback and a minimal agent snippet; MCP request log; `admin create-token`. | An agent reads the profile with a token; wrong `Origin` gets 403; `tools/list` hides a test-only `documents:write` tool from a `read` token and calling it returns `forbidden`. |
| 6 | Tailored resume save | `save_resume.v1`, `resume-content.v1`, `template-data.v1`; `template_sources`, `templates`, `template_versions`; one built-in resume template (source and default theme); `documents`, `document_revisions`, `idempotency_keys`; `save_resume`, `list_documents`, `get_document`; read-only document page. | An agent saves a tailored resume that appears in the UI; editing the profile afterwards does not change it; a `read` token cannot save; a retried call with the same idempotency key returns the original result. |
| 7 | PDF rendering | `render_document.v1`; `sandbox-exec` with calibrated cap and proxy black hole; compile and calibrate the built-in template; `document_artifacts`; fixed creation timestamp; `render_document` with signed link and `include_file`; admission control; failure categories. | A re-render on the same toolchain is byte-identical; expired, tampered, wrong-user and disabled-user links are rejected; a memory-heavy template fails on its own; an `@preview` import fails and gets no package; the PDF link opens inline in iOS Safari, desktop Chrome and Firefox (manual). |

#### Daily use (1.0)

| # | Phase | What gets built | Exit |
| --- | --- | --- | --- |
| 8 | Profile history | History drawer grouped by bursts; `profile_checkpoints`; diff; forward-only restore (§6.3). | Restoring an old revision appends a new one, un-deletes and soft-deletes entries as needed, and bumps their versions. |
| 9 | Profile depth | `profile-write.v1`; section add, rename, reorder, hide; custom `generic` sections; Introductions (summary variants with headlines); grouped and featured skills; compact roles; `add_or_update_profile_entry`, `batch_upsert_profile_entries` (with optional basics and sections, one transaction, one revision, idempotent). | An agent imports a fictional old resume in one call as one revision; a bad entry rejects the whole batch; a tailoring token cannot change the profile. |
| 10 | Tailoring editor | Browser create, copy, append and restore routes (`rest-routes.md` §10); carried text with whole-unit profile refresh and source-conflict checks; revision-stored browser retry keys and per-revision theme overrides; MCP content overrides switched on; framework-free editor state module (toggle, reorder, overrides, undo, dirty state, `localStorage` per-tab autosave) with Vitest; Introduction picker and overrides; stale-save compare; revision diff and restore. | A reorder-only browser save leaves all text byte-identical; reopening the tab restores unsaved edits from local autosave; a stale save keeps the draft for compare; a lost response never creates a second revision. |
| 11 | Live preview and theme | Multi-page SVG preview (`POST /documents/preview`) with 300 ms debounce, per-`draft_id` latest-wins cancellation and separate preview queue; theme controls (paper, margins, font, size, colors, company grouping) and MCP `theme_overrides`; `GET /fonts` and `CUSTOM_FONTS_DIR`; "Update available" before/after preview and opt-in template version save. | SVG and PDF are compiled from identical inputs and have the same page count; under 500 ms p95 across 20 sequential runs after 1 warm-up on a fictional 3-page resume on the idle CI `arm64` runner without `-race` (default `RENDER_WORKERS`). |
| 12 | Cover letters | `save_cover_letter.v1` and prompts; Markdown-subset parser to JSON blocks; front matter; cover letter template; `save_cover_letter`; MCP prompts. | An agent writes a cover letter that exports to PDF; unsupported Markdown is rejected with a clear message; letter text containing `#` or `@` prints literally. |

At the end of Daily use, the maintainer imports a real resume into a throwaway development database to check the data model against real history, records any gaps, and deletes that database.

#### Household admin (1.0)

| # | Phase | What gets built | Exit |
| --- | --- | --- | --- |
| 13 | Household admin | `/admin`: user list, temporary password, disable, hard delete, export zip (§11.6); Backup button with download, nightly schedule and retention; read-only status panels. | Admin disables a user and their token stops working; deletes a user and no row with their ID remains; exports a user's data; restores a backup in a drill. |

#### Search (1.0)

| # | Phase | What gets built | Exit |
| --- | --- | --- | --- |
| 14 | Keyword search | `search_profile.v1`; `Chunks()`, `profile_chunks` with `search_text`, FTS index with triggers and startup rebuild; query normalisation; `search_profile`; hard delete extended. | Pre-existing entries are searchable on an upgraded database; deleting a highlight removes it from results immediately; `C#` and `C++` search correctly. |
| 15 | Semantic search | `match_job_description.v1`; `VectorStore` port, `adapters/vectorstore` and `vectorstoretest`; Ollama embedder with task prefixes; first generation created at startup from `EMBEDDING_*`; reconcile loop with backoff and parking; matcher page with fusion, `mode` and `coverage`; about 10 sample job descriptions with expected highlight IDs (recall@10 reported). | A pasted job description shows ranked highlights grouped by role; stopping Ollama falls back to keyword results and saves still work. |
| 16 | Duplicates and model change | Warm-up embeds; duplicate detection in the loop; `duplicate_pairs` with dismissals and the duplicates endpoint; model change detection, pending generation fill and switch; runtime `Reset`. | A near-copy bullet shows a badge within about 3 seconds; a dismissed pair stays dismissed after a model change; deleting `vectors.db` while the app runs rebuilds it with keyword search working meanwhile. |

#### Release 1.0

| # | Phase | What gets built | Exit |
| --- | --- | --- | --- |
| 17 | Release 1.0 | Migration squash to the 1.0 baseline (`user_version` 1000); README (install, admin data access, deleted data in backups, UID 65532); compose example (with `extra_hosts: ["host.docker.internal:host-gateway"]`), reverse-proxy examples (Caddy, nginx with `Host` and `X-Forwarded-For`), `.env.example`, backup guide; Defaults and limits published; `backend/testdata/fixtures/v1.0.0.db` generated with the v1.0.0 binary and `seed`; rehearsal on a maintainer-operated deployment: deploy `rc.1` with sample data, back up, upgrade to `rc.2`, roll back with `restore`, wipe; re-measure steady-state RAM with Ollama loaded, the render cap, preview latency and cold-start embed time. | A fresh `docker compose up` from the README works on amd64 and arm64; the rehearsal steps complete (manual); v1.0.0 is tagged and `:stable` is created. |

#### 1.x

| # | Phase | What gets built |
| --- | --- | --- |
| 18 | Custom templates | Upload, clone, `.typ` editor with compiler errors; new versions on explicit save; template permission UI and permission matrix; per-user default templates. |
| 19 | Template sharing | `private` / `shared`; compile check per shared version; hide on unshare; deletion rule for referenced versions when a user is deleted; admin moderation. |
| 20 | Open signup | `/signup` with admin toggle; "new signups can edit templates" setting with warning; per-user quotas; signup throttling. |
| 21 | Other exports | Pandoc (static build, sandbox, `+RTS` cap); Go JSON-to-Markdown converter; DOCX from `reference.docx`, Markdown, plain text, JSON Resume; full "Connect an agent" page. |

## 15. Alternatives Considered

* **Write-time revision coalescing:** rejected; destructive logic on every save. Append-only with UI grouping instead.
* **FTS-only 1.0 or brute-force vectors in Go:** rejected once `modernc.org/sqlite/vec` was verified pure Go on both architectures.
* **Separate embedding job queue with highlight-diff cleanup:** replaced by one reconcile loop over a rebuildable index.
* **ATTACHing `vectors.db` to the main connections:** rejected; it cannot be detached from every pooled connection, blocks runtime rebuilds on Windows, and shares the main writer.
* **Instant on-save duplicate check:** rejected; needs a shared vector handoff that reintroduces write races.
* **Server-side document drafts:** rejected; needs a separate draft version and rules for agent saves during an open draft.
* **Pandoc for cover letters:** rejected for 1.0; a Markdown subset rendered as data needs no escaping or extra process.
* **Host-side `sqlite3 .backup`:** rejected; SQLite locks are unreliable across container VM file shares and the image has no `sqlite3`.
* **Adapter-owned transactions:** rejected; business rules would move into the SQLite adapter.
* **`ON DELETE CASCADE`:** rejected; cascades cannot reach FTS or `vectors.db`, and can over-delete shared references.
* **PDFs as files on disk:** rejected; backups, restore and deletion would have to keep files and database in sync.
* **Single-runner QEMU or copy-only builds:** rejected in favour of native runners per architecture.
* **NoSQL-compatible ports and `DB_DRIVER`:** dropped; they complicated the SQLite design with no planned adapter.
* **Apache-2.0 / MIT, AGPL-3.0 or FSL licenses:** GPL-3.0 chosen to keep distributed derivatives copyleft and compatible with Apache-2.0 dependencies (such as Typst) without AGPL/CLA overhead while the maintainer is the sole contributor.

## 16. Open Items

Resolve each item by the listed phase. Run probes before the decisions they inform. Checks that require a working feature are phase exit criteria. Record settled outcomes in the relevant sections and remove their rows from this table.

| Item | Phase |
| --- | --- |
| Verify `include_file` response sizes in additional MCP clients over public HTTPS or with Gemini CLI. Claude Desktop passed in Phase 7 (§12.4). CHIT-39 deferred broader testing until production readiness. | Phase 17 |
| Ollama metadata source for the model digest (`/api/show` or `/api/tags`) | Phase 15 |
| How per-requirement scores and keyword ranks combine in matching | Phase 15 |
| Duplicate distance threshold | Phase 16 |
| Meaning of "admin moderation" for shared templates | Phase 19 |
