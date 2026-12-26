# CHIT-111 verification

Revision a43296d (base 5b3aee9). Local test server over plain HTTP at chitragupta.test:8090, fictional seed data.
Live browser runs used the build of 3bf3d25's source; later commits change only e2e tests.

| Criterion | Scenario | Observed | Evidence |
|---|---|---|---|
| Restore left, then 401 or member 409 | New e2e tests, before the fix | Documents list stayed on screen | before-restore-refused-401.png, before-restore-refused-409.png |
| Same, after the fix | e2e (401 and 409, both browsers); live run with a real server 409 | One reload, nothing of the member left, no new revision | live-restore-left-before-reply.png, live-restore-refused-after.png |
| Two parallel comparison reads refused | New e2e test; live Playwright MCP run | One reload | live-compare-refused.png, e2e-summary.log |
| Migrated calls leave on refusal | Existing document-history e2e, member-client.test.ts, live export 409 (Chrome DevTools MCP) | Pass | e2e-summary.log |
| Refused save keeps draft and pending request | Unchanged e2e assertions | Pass | e2e-summary.log |
| Other replies behave as before | member-client.test.ts, unchanged tests | Pass | e2e-summary.log |
| Profile screen keeps its notice on member 409 | Live Chrome DevTools MCP | Same document, notice shown | live-profile-notice.png |
