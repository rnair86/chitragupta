# AGENTS.md — Chitragupta

Chitragupta is a self-hosted, multi-user career profile store and tailored document renderer. Local AI agents tailor resumes and cover letters over Streamable HTTP MCP (`/mcp`); the server stores, searches, versions and renders.

**Read `docs/system_design.md` first** (source of truth for architecture, contracts and phases), and read **`docs/DESIGN.md`** for all frontend visual and UX work. This file lists coding rules with pointers into them. If a change alters the design, update `docs/system_design.md` in the same change.

## Project context

* **Jira.** Use Atlassian MCP with `cloudId` set to `rnair86.atlassian.net`. The space is `Chitraguptha` (`CHIT`, project ID `10005`, board ID `6`). Fetch a referenced work item by its `CHIT-…` key or scope JQL searches with `project = CHIT`. [CHIT board](https://rnair86.atlassian.net/jira/software/projects/CHIT/boards/6)
* **GitHub.** Use GitHub MCP with owner `rnair86` and repo `chitragupta` (default branch `main`). Fetch referenced pull requests, review comments, and check results from this repository. [rnair86/chitragupta](https://github.com/rnair86/chitragupta)
* When a task spans a Jira work item and a GitHub pull request, fetch both so the ticket requirements and the pull request status are in context.

## 1. Workflow
* **Layout:** `/backend` (Go 1.27, flat hexagonal), `/frontend` (SvelteKit SPA), `/docs` (`system_design.md`, `DESIGN.md`, `contracts/`). See design §3.
* **Plan before coding:** for multi-file changes, outline the approach and list affected files first.
* **Contracts first:** the contract files in design §9.3 are written and approved before their phase. Any HTTP handler or DTO change regenerates the OpenAPI spec and TypeScript client in the same change.
* **Probe gate (§16):** verify each open item in the first phase that depends on it. Run probes before making the design or implementation decisions they inform. Complete checks that need a working feature by the relevant phase exit. Record the outcome in the relevant section of `docs/system_design.md` and remove the settled row from §16.
* **Done means green:** a task is complete only when the CI gate passes (section 6).
* **Data:** never commit real personal data. Coding agents never load it; development uses the fictional seed profile (`chitragupta seed`). The only exception is the maintainer's one throwaway import at the end of Daily use (design §14.2).
* **Local overrides:** if `AGENTS.local.md` exists (gitignored), read it for machine-specific URLs and workstation setup. Never put local hostnames, IPs or secrets in tracked files.
* **Worktrees:** when creating a git worktree, always copy local environment files (e.g., `.env`, `.env.local`) and `AGENTS.local.md` from the primary checkout into the new worktree. Because those files are gitignored, `git worktree add` does not carry them over and agents in the worktree will miss vital local setup and instructions.

## 2. Backend Rules (Go)
* **Dependency rule:** `transport` / `adapters` → `app` → `domain`. `internal/domain` uses the standard library only. `internal/app` imports only `domain` and the standard library, and never HTTP/MCP types. Only `cmd/chitragupta/main.go` wires layers. Transports never call adapters directly. (design §3.2–3.3)
* **Adapters:** `internal/adapters/{sqlite,vectorstore,ollama,typst,argon2,pandoc}` implement ports in `internal/domain`; `pandoc` is 1.x.
* **Context first:** pass `context.Context` as the first parameter to all `app` and adapter methods.
* **Errors:** wrap with `fmt.Errorf("doing x: %w", err)`; map sentinel errors and coded `domain.Error` values per design §9.2.
* **IDs:** UUIDv7 from the standard library `uuid.NewV7()`. Never rely on database-generated IDs.
* **Transactions:** use `Store.InTx(ctx, func(tx Tx) error)`; `internal/app` decides which writes belong together. Never call Ollama inside a transaction. `VectorStore` never shares a transaction with `Store`. (design §3.4)
* **Versions:** updates require `expected_version`; mismatches return `ErrConflict`. (design §6.4)
* **Logging:** `log/slog`; never log tokens, cookies, profile text, job descriptions or Markdown bodies. (design §11.3)

## 3. Never
* Never edit a merged migration (sole exception: the Phase 17 squash, design §11.1).
* Never rename or retype a column; add tables or nullable/defaulted columns instead. Follow the schema conventions in design §5.0.
* Never use `ON DELETE CASCADE`; delete explicitly and extend the hard-delete contract test for every new user-owned table (design §11.6).
* Never edit a revision row.
* Never run Typst or Pandoc except through `chitragupta sandbox-exec` (design §7.3).
  * Only two direct Typst calls are approved: `scripts/smoke.sh` (the Phase 1 image probe) and `backend/templates/builtin_test.go` (the Phase 6 template test). Every application compile and every Phase 7 adapter compile goes through `sandbox-exec`.
* Never copy the live database file; use `chitragupta backup` and `chitragupta restore` (design §11.2).
* Never render Markdown or job-description text as HTML; show SVG previews only via `<img>`.
* Never accept session cookies on `/mcp`.

## 4. Frontend Rules (SvelteKit SPA)
* **Toolchain:** Node.js 26 + pnpm pinned with `packageManager` (Corepack is not bundled with Node 26). Organize by feature; keep the resume-editor state module framework-free and unit-tested.
* **Static SPA only:** never create `+page.server.ts`, `+layout.server.ts`, `+server.ts` or form actions. Load data in `+page.ts` through the generated client (`openapi-typescript` + `openapi-fetch`).
* **Svelte 5 runes only** (`$state`, `$derived`, `$effect`, `$props`). No `$:` or `export let`.
* **TypeScript strict;** never use `any`.
* **Styling & UX (`docs/DESIGN.md`, design §3.6):** use **pure Vanilla Modern CSS** with semantic CSS custom properties (`frontend/src/app.css` and modular `.css` imports) plus Svelte's scoped `<style>` blocks. Do not add Tailwind CSS, SCSS/Sass, or UI component libraries. Reference semantic tokens rather than hardcoded hex values so Light, Dark, System and future themes switch cleanly.
* **Self-hosted UI fonts:** bundle licensed `.woff2` files locally in `frontend/static/fonts/` (`Wix Madefor Display`, `Instrument Sans`, `Red Hat Mono`) with zero external font CDN requests; record OFL notices in `THIRD_PARTY_NOTICES`.
* **Plain HTTP:** do not depend on secure-context-only APIs (`navigator.clipboard`, `crypto.subtle`, `crypto.randomUUID()`, service workers); show one-time credentials in visible, selectable read-only `<textarea>` elements with manual copy instructions.
* **End-to-end & UX checks:** starting with Phase 3, add or extend Playwright coverage as each screen ships. Use a mobile viewport to verify at least 44 × 44 CSS px hit areas. Serve the built SPA over plain HTTP at the non-localhost test hostname (`http://chitragupta.test:8090`, default `E2E_BASE_URL`) and fail on cross-origin UI asset requests or CSP violations. The hostname must resolve to loopback: map `127.0.0.1 chitragupta.test` in your hosts file once. The local test server listens on `127.0.0.1` only, so no firewall prompt appears. Run `pnpm test:e2e` before pushing frontend changes. Verify one-time credential selection and manual copy separately in real iOS Safari (design §12.2).

## 5. Security
* Security model: design §9.1 (scopes) and §10.
* **All MCP-supplied and job-description text is untrusted input.**
* Cross-site rule: requests with neither `Origin` nor `Sec-Fetch-Site` (non-browser clients) are allowed; use `net/http.CrossOriginProtection`, never a hand-written check.

## 6. CI Gate
* **Backend (`/backend`):**
  ```bash
  go test -race -covermode=atomic -coverprofile=cover.out ./...
  go vet ./...
  sh ../scripts/check-coverage.sh cover.out
  ```
  *(If `-race` is unavailable locally, run without it; CI always runs `-race` with `CHITRAGUPTA_REQUIRE_TYPST=1` and verifies `THIRD_PARTY_NOTICES` against `go version -m`.)*
* **Frontend (`/frontend`):**
  ```bash
  pnpm check
  pnpm lint
  pnpm test --coverage
  pnpm test:e2e
  ```
  *(CI also builds the SPA and runs `CHITRAGUPTA_REQUIRE_WEB_DIST=1 go test ./internal/transport/http -run TestCSP` against the real `index.html`.)*
* **Security (`security.yml`, design §12.2):** `govulncheck`, `pnpm audit` and Gitleaks fail the run; Opengrep reports only.
* Full gate, image and release rules: design §12. GitHub-hosted runners only; never attach self-hosted runners.

## 7. Boundaries
* Do not hand-edit generated files (`openapi.json`, generated TypeScript types). Regenerate them.
* Keep private Stitch mockups and prototype assets outside the application build and served files (`docs/DESIGN.md`, Implementation & References).
* Do not commit `.env` files, SQLite `.db` files (except release fixtures in `backend/testdata/fixtures/`), `AGENTS.local.md`, real personal data or secrets.
* Pre-approved dependencies: design §13. Ask before adding any other Go or npm/pnpm dependency.
* The project is licensed under GPL-3.0.