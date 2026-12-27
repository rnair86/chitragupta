# Verification Evidence: CHIT-113

### Run 2026-12-27T00:45:00Z
- Revision: `ed8af49` (clean merge of `origin/main` `ec47d25` / PR 129 into `23ac1be`)
- Environment: local Windows (`http://chitragupta.test:8090`, plain HTTP, fictional `demo` seed profile, bundled Typst fonts)
- Execution:
  - `pnpm -C frontend check` (passed, 0 errors)
  - `pnpm -C frontend lint` (passed)
  - `pnpm -C frontend test --coverage` (31 test files, 506 tests passed; `save-messages.ts` 100% stmts/branch/funcs/lines; `export-runner.svelte.ts` 100% stmts/branch/funcs/lines)
  - `pnpm -C frontend test:e2e --workers=2 e2e/editor.spec.ts e2e/new-resume.spec.ts e2e/profile-changes.spec.ts e2e/draft-recovery.spec.ts e2e/download.spec.ts` (154 passed in 4.0m across Chromium and WebKit, desktop and mobile)
  - Live browser check via Chrome DevTools MCP (both pre-merge Playwright MCP and post-merge Chrome DevTools MCP succeeded; 0 console errors or warnings after sign-in)
- Artifacts: `2026-12-27T004500Z/unsaved-changes.png`, `2026-12-27T004500Z/saved-r2.png`, `2026-12-27T004500Z/e2e-editor-download.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| `saveStatusText` | 9-row precedence table | Exact text for each input row | 9/9 passed in `save-messages.test.ts` | Unit test output (Run 2026-12-27T00:45:00Z) | pass |
| `savedStatus` | `jdText`, `edits`, `null` | Exact post-save status text | 3/3 passed in `save-messages.test.ts` | Unit test output (Run 2026-12-27T00:45:00Z) | pass |
| All 10 notice builders | Kind, title, body, items, action label/callback | Exact parity with prior inline objects | All passed in `save-messages.test.ts` (100% coverage) | Unit test output (Run 2026-12-27T00:45:00Z) | pass |
| Unchanged behaviour across editor & download flows | `editor`, `new-resume`, `profile-changes`, `draft-recovery`, `download` specs | All existing tests pass unchanged | 154/154 passed across Chromium and WebKit | `2026-12-27T004500Z/e2e-editor-download.log` (Run 2026-12-27T00:45:00Z) | pass |
| Live editor dirty status | Open `/documents/new`, enter title | Shows `You have unsaved changes.` | Shown in live status region; 0 console errors/warnings | `2026-12-27T004500Z/unsaved-changes.png` (Run 2026-12-27T00:45:00Z) | pass |
| Live editor saved status | Edit saved resume, click Save | Shows `Saved as revision 2.` | Shown in live status region; 0 console errors/warnings | `2026-12-27T004500Z/saved-r2.png` (Run 2026-12-27T00:45:00Z) | pass |

Verification: Verified
Passed: 6 | Failed: 0 | Not run: 0
