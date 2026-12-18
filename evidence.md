# CHIT-55 evidence

Active proof for the pull request. Artifact paths are relative to this file. Earlier local runs at 3306cbd are not published.

## Setup history
- The first browser run in this worktree failed 2 download tests (PDF export returned 500) because the new worktree had no `build/.cache/fonts` and no `BUNDLED_FONTS_DIR` override, as documented by CHIT-64. The README setup `sh build/fetch.sh fonts build/.cache/fonts` fixed it; no code change was needed. All runs below used that setup.

### Run 2026-12-18T23:30:00Z
- Revision: `cb69d4d4918267d6d36294bd69e7430b48ee9ca4` (clean; the reviewed Stage 2 head)
- Environment: local Windows, Go 1.27 with real SQLite, Playwright chromium and webkit, build/.cache/fonts fetched, no BUNDLED_FONTS_DIR override
- Execution: go test -race -count=1 -v (domain, sqlite, app, http); go test -race ./...; go vet ./...; pnpm gen:api (no diff); pnpm check, lint, test; pnpm test:e2e --workers=2; floor guard clean; 4 mutations killed
- Artifacts (under `2026-12-18T2330Z-r1/`): backend-verbose.log, backend-full.log, go-vet.log, frontend-checks.log, e2e-full.log, revision.txt

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | 30 revisions: page 1, then before_version=6 with a save between calls | Versions 30..6 then 5..1, no gaps or duplicates, cursor 6 then explicit null | Every version compared; matches | 2026-12-18T2330Z-r1/backend-verbose.log: TestListProfileRevisionsPagesWithoutGapsWhileSaving, TestListProfileRevisionsPagesByVersionCursor, TestListAndGetProfileRevisions | pass |
| AC1 edge (CS2) | 30 stored revisions, before_version=1 and 2 | 1: empty array and null cursor; 2: only version 1, null cursor | Matches | 2026-12-18T2330Z-r1/backend-verbose.log: TestListProfileRevisionsEmptyAndExactBoundary | pass |
| AC1 edge | Empty member; exactly 25 revisions | Empty page; 25..1 with null cursor | Matches | same test | pass |
| CS1 | Query plan, first and cursor pages | Index search on user_id and version<?, no scan or temp sort | SEARCH pr USING INDEX profile_revisions_user_version (user_id=? AND version<?) | 2026-12-18T2330Z-r1/backend-verbose.log: TestListProfileRevisionsSeeksTheVersionRange | pass |
| AC2 | before_version = 0, abc, -3, 1.5, blank, 20 digits | 400 invalid_input on before_version | Matches for all six | 2026-12-18T2330Z-r1/backend-verbose.log: TestListProfileRevisionsRejectsBadCursor | pass |
| AC3 | Agent revision with revoked token; foreign or missing token | Own revoked token name kept, ms kept; foreign or missing token leaves name null with id kept | Matches in SQLite, the app fake and over HTTP | TestListAndGetProfileRevisions, TestListProfileRevisionsNamesOnlyTheOwnersToken, TestListProfileRevisionsPagesWithoutGapsWhileSaving | pass |
| AC4 | Detail: signed out, admin, another member, unknown, malformed | 401, 403, 404 x3 without details | Matches | TestGetProfileRevisionRefusals | pass |
| AC4 | Missing, empty, wrong X-Chitragupta-Member on both routes | 409 on member (3 requests per route, 6 total) | Matches | TestHistoryRoutesRefuseMissingAndWrongMember | pass |
| SP4 / CS3 | Password-gated member, matching member header, both routes, seeded revision | 403 forbidden with must_change_password and no snapshot text | Matches for list and detail | TestHistoryRoutesRefusePasswordGatedMembers | pass |
| AC5 | Version mismatch; missing or null basics or sections | 500 internal_error, generic public message, cause category only in logs | Matches (11 decoder cases, 2 HTTP cases) | TestDecodeProfileSnapshotRejectsBadRows, TestGetProfileRevisionSchemaMismatchIsInternalError, TestGetProfileRevisionRejectsSchemaMismatch | pass |
| SP1 | Detail response against its OpenAPI schema | Every wire field declared; schema has the 8 summary fields and snapshot | Matches; schema.d.ts regenerated | TestRevisionResponsesMatchTheirDeclaredSchemas | pass |
| SP2 | Snapshot with and without a location | Unset location omitted and optional in the schema; set location kept | Matches | TestGetProfileRevisionOmitsAnUnsetLocation, TestRevisionResponsesMatchTheirDeclaredSchemas | pass |
| Gate | go test -race ./..., go vet ./... | Green | Green | 2026-12-18T2330Z-r1/backend-full.log, 2026-12-18T2330Z-r1/go-vet.log | pass |
| Gate | pnpm check, lint, test | Green | Green | 2026-12-18T2330Z-r1/frontend-checks.log | pass |
| Gate | pnpm test:e2e --workers=2, full suite | Green | 133 passed, 1 pre-existing WebKit skip | 2026-12-18T2330Z-r1/e2e-full.log | pass |

## Verdict
Verification: Verified (Run 3, current revision)
Passed: 15 | Failed: 0 | Not run: 0

Notes:
- No UI changed, so there are no screenshots. Behavior is proven through the real HTTP handler stack with a real SQLite store.
- The extra base worktree D:/Projects/orca-workspace/Chitragupta/CHIT-55-base-check is left in place by instruction.
