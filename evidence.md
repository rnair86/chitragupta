### Run 2026-12-18T00:45:47Z
- Revision: `3fdc096eef3125691592a96047df9cb421f73309` (clean; run on the identical pre-commit tree plus a temporary proof spec, removed before commit)
- Environment: local Windows, real server built by e2e global setup, http://chitragupta.test:8090, BUNDLED_FONTS_DIR set to fetched fonts
- Execution: pnpm check; pnpm lint; pnpm test; pnpm test:e2e --workers=2; playwright proof spec (chromium)
- Artifacts: request-headers.log, mismatches.json, *.png

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| Signed-in reads send own ID | profile, documents list and detail, tokens, admin | header = signed-in ID | matched | request-headers.log, mismatches.json | pass |
| Signed-in writes send own ID | create user, change password, basics, entry add/edit/delete, token create/revoke, export | header = signed-in ID | matched | request-headers.log | pass |
| Exempt calls | auth/me, login, logout | no header | none | request-headers.log | pass |
| No stale module-level ID | three accounts in one tab | each sends its own ID | matched | request-headers.log | pass |
| Signed out page load | loads with user null | redirect /login, no request | as expected | unit tests (page-load.test.ts) | pass |
| Client option | with and without memberId | header present / absent | as expected | client.test.ts | pass |
| E2E direct API calls | seed-resume, documents, download, profile specs | send header | suite green | pnpm test:e2e | pass |

Verification: Verified. Unit 88/88; e2e 89 passed, 1 skipped; check 0 errors; lint clean.

### Run (refresh after review fix CR1)
- Revision: `813862de301fe0b61eaad5db9e761f26324c1341` (clean; test-only change since 3fdc096)
- Execution: pnpm check, lint, test (88 passed), test:e2e --workers=2 (89 passed, 1 skipped)
- The live proof run and its artifacts from 3fdc096 still apply (no production code changed).
