# CHIT-107 verification

- Revision: `452d1a797bd94b7c1cb34ee8c673bf0084c6935d` (clean).
- Environment: Docker image built from that revision, plain HTTP on `chitragupta.test`, fictional seed data.
- Execution: a Playwright script in Chromium (1280x800 light, 390x844 dark) and WebKit (390x844), with the real renderer; 503 and 500 export replies were injected for AC3. Full Playwright suite against the same image.

| Criterion | Expected | Observed | Evidence | Status |
|---|---|---|---|---|
| AC1 dirty editor, Download PDF | save, then export the returned version | one save, `export {"version":2}`, `/dl/` 200 application/pdf | run2/proof.log | pass |
| AC2 stale head (409) | no export, draft and notice stay | 409 on save, no export, draft title kept | run2/chromium-desktop-stale.png, run2/proof.log | pass |
| AC2 other account (409 member) | no export; page removed and reloaded | 409 on save, no export, editor gone | run2/proof.log | pass |
| AC3 save then 503 and 500, Retry Export | saved and error shown apart; only export repeats | one save, three `export {"version":3}` | run2/webkit-mobile-busy.png, run2/chromium-mobile-dark-busy.png, run2/proof.log | pass |
| Review fixes CR1 to CR4 | new tests fail before the fix and pass after | 10 browser tests failed before; all pass after | run2/review-fixes-before.log, run2/e2e-docker.log | pass |
| Full browser suite | no failures | 375 passed, 1 skipped | run2/e2e-docker.log | pass |

The before log covers the browser tests; the three matching unit tests also failed before the fix.
Not checked: real iOS Safari. Chrome DevTools MCP and Playwright MCP were unavailable, so the Playwright library drove the browsers.

## Run 3: after merging CHIT-106

- Revision: `4f1ee6598b9f6c8a992804f665bb736f1757aceb` (clean), Docker image built from it, same environment and script.
- AC1 to AC3 pass again in all three browser setups: run3/proof.log, run3/webkit-mobile-busy.png.
- No export after a refused or held save: browser test "Download PDF exports nothing after a refused or held save", run3/e2e-docker.log.
- Full browser suite: 389 passed, 1 skipped.
