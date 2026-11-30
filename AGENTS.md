# AGENTS.md — Chitragupta

Chitragupta is a self-hosted, multi-user career profile store and tailored document renderer. The server handles storage, semantic/keyword search, append-only versioning, and PDF/SVG/DOCX rendering; local AI agents handle resume/cover-letter tailoring over Streamable HTTP MCP (`/mcp`).

> **Local overrides:** If an `AGENTS.local.md` file exists in the repo root (gitignored), read it for machine-specific dev URLs, Ollama endpoints, and deployment targets. Never hardcode local hostnames, IPs, or secrets into tracked files.

## 1. Architecture & Tech Stack
* **Backend:** Go single binary using pragmatic Clean Architecture + DDD (`internal/<context>/{domain,app,adapters}`) across five bounded contexts: `identity`, `profile`, `documents`, `search`, and `rendering`.
* **API & MCP Parity:** REST (`/api/v1/...`, schema-driven OpenAPI via Huma or `oapi-codegen`) and Streamable HTTP MCP (`/mcp`, official `github.com/modelcontextprotocol/go-sdk` v1.8+) are thin adapters over the exact same Application use cases.
* **Frontend:** SvelteKit + TypeScript + Vite (`adapter-static`), embedded into the Go binary via `embed.FS`. Build toolchain is Node.js 26 LTS + `pnpm` (pinned via `packageManager` + Corepack). Organize by feature (`profile`, `documents`, `templates`, `settings`, `admin`) with a framework-free, unit-tested resume-editor state module.
* **Persistence:** SQLite in WAL mode (`busy_timeout` set, 1-writer / N-reader pool split) using pure-Go `modernc.org/sqlite` + `sqlite-vec` (vector search) + FTS5 (keyword fallback). Keep all DB and vector queries behind Clean Architecture ports so a Postgres + `pgvector` adapter can be swapped in later.
* **Embeddings:** Ollama via `POST /api/embed` (default `nomic-embed-text`), configured via `EMBEDDING_BASE_URL`, `EMBEDDING_MODEL`, and `EMBEDDING_KEEP_ALIVE`. Indexing runs asynchronously in a background Go worker; UI duplicate checks use a ~1.5s timeout and soft-fail so profile edits never block. Model/dimension changes trigger an automated `vec0` shadow-table re-index and atomic swap.
* **Rendering:** Sandboxed server-side Typst CLI (pinned v0.15.1) compiling `.typ` templates + `data.json` + `theme.json` to SVG (debounced ~250–300ms live preview) and PDF (exports + MCP `render_document`). Pandoc handles DOCX export from generated/stored Markdown.

## 2. Core Domain Invariants
* **Strict User Isolation:** Every profile, document, template, search, and MCP use case must enforce `user_id` scoping in the Application layer.
* **System-Only Admin:** `role: admin | user`. The admin account is env-bootstrapped (`ADMIN_USERNAME` / `ADMIN_PASSWORD`) only when no admin exists (never overwrite a rotated password on restart). Admin is restricted to `/admin` and blocked from career profile, document, and MCP routes.
* **Granular Profile Model:**
  * `profile_basics` is a singleton per user (with namespaced `custom` metadata and named summary/headline variants).
  * `profile_entries` store structured ISO dates (`startDate`/`endDate`; compute durations at render time) and stable highlight objects (`{ id, text, tags? }`).
  * Embed each highlight individually (prefixed with `<Company> — <Role>: <text>`) in `sqlite-vec` using `user_id` as a partition key. On entry update, diff highlight IDs and delete removed vectors/FTS rows in the same transaction.
* **Immutable Document Revisions:** Tailored resumes store structured JSON (selected entry/highlight IDs + overrides); cover letters store Markdown + front-matter. Every saved `document_revision` freezes the resolved content, `typst_source`, and merged `theme_json` so Master Profile or template edits never mutate past resumes.
* **Shared Templates:** Built-in templates live in `embed.FS` (read-only); user/admin templates live in SQLite with `owner_user_id`, `visibility: private | shared`, and `archived_at`. Require a passing sandboxed test compile before sharing, and soft-archive (never hard-delete) if referenced by another user's active draft.

## 3. Security & Plain-HTTP Constraints
* **Plain-HTTP Compatibility:** Self-hosted LAN deployments may run over plain HTTP. Drive cookie `Secure` from `COOKIE_SECURE` (`HttpOnly`, `SameSite=Lax`). Never rely on secure-context-only browser APIs (`navigator.clipboard`, `crypto.subtle`, service workers); provide plain-HTTP fallbacks (e.g., selectable `<textarea>` + `execCommand('copy')` fallback).
* **Auth & MCP Security:** Hash passwords with Argon2id; store only SHA-256 hashes of session and MCP API tokens. Validate the `Origin` header on `/mcp` against `APP_BASE_URL` (return `403 Forbidden` on mismatch).
* **Typst Sandbox:** Run every compile in an ephemeral temp dir with `--root <temp_dir>`, bundled `--font-path`, a 5s hard timeout, and a bounded Go worker semaphore (2–4 concurrent compiles). Disallow remote `@preview/...` package fetches during render.
* **Resource & Multi-Arch Targets:** Keep steady-state container RAM < 150 MB. Write the Dockerfile with BuildKit `TARGETOS`/`TARGETARCH` (`linux/amd64` and `linux/arm64`), pre-bundling Typst, Pandoc, and open-source fonts.

## 4. Development & Verification Workflow
* **Contract-First:** Define Go domain ports, OpenAPI schemas, and MCP tool contracts before implementing UI or adapter layers.
* **Backend Checks:** Run `go test ./...`. Test MCP tools, scopes (`read` vs. `read_write`), and `Origin` validation using `mcp.NewInMemoryTransports`.
* **Frontend Checks:** Run OpenAPI TypeScript client generation + `svelte-check` + Vitest (`pnpm check`) before completing any phase.