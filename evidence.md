# CHIT-126 evidence (commit d4e4b38e0d780f47c854bed6543383dcfcac472c)

| Check | Result |
|---|---|
| pnpm check, pnpm lint at d4e4b38 | pass, 0 errors |
| pnpm test --coverage at d4e4b38 | 579 passed; statements 95.46, branches 90.52, functions 96.77, lines 96.37 |
| playwright preview.spec.ts at d4e4b38 (chromium and webkit) | 18/18 passed |
| full Playwright suite (commit 4932c2d, --workers=2) | 485 passed, 6 failed, 1 skipped |
| rerun of those 6 (--last-failed) | 5 passed; 1 failed (webkit editor.spec sign-out test, 30 s test timeout) |
| that test with --timeout=120000, 2 repeats | 2 passed (26 s, 38 s) |
| live check, Chrome DevTools MCP, 1280px | one POST /documents/preview 200; img src blob:; no inline svg; console clean |
| live check, Playwright MCP, 390px | tabs 168x44; preview image shown; no horizontal overflow; 0 console errors |

The full suite was not rerun after 4932c2d. Later commits change preview-controller.svelte.ts (two review fixes) and preview.spec.ts (one timeout); unit tests and preview.spec.ts cover both.

| Criterion | Proof |
|---|---|
| AC1 debounced preview via img, white paper both themes, revoke, pause | split-light.png, split-dark.png, preview.spec.ts |
| AC2 no request without a title | preview.spec.ts "New Resume asks for a title", preview-controller.test.ts |
| AC3 mobile tabs keep edits and show update | mobile-edit.png, mobile-preview.png |
| AC4 errors keep pages, Retry; draft_id ignored; member reloads | error-busy.png, error-render_failed.png, source-conflict.png, preview.spec.ts |
| toolchain_stale notice | toolchain-stale.png |
