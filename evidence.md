# CHIT-83 evidence

## Verification Context

### Run 2026-12-23T21:58:44Z
- Revision: `d5f3a46aa4ea3a12cf2817e8d907a7c737766530` (clean)
- Environment: local Windows 11, Go 1.27, Typst 0.15.1. Fresh server on a random 127.0.0.1 port with a temporary DATA_DIR, plain HTTP, seeded fictional demo member.
- Execution: `PYTHONUTF8=1 python -I prove_reorder.py <repo-root> <run-dir>` (builds the binary from the revision, drives /api/v1, asserts each result). Then the backend gate and `pnpm gen:api`, which left the tree clean.
- Artifacts: `2026-12-23T215844Z/transcript.log` (requests, responses, PASS/FAIL), `2026-12-23T215844Z/server.log`, `2026-12-23T215844Z/go-test-race.log`, `2026-12-23T215844Z/go-vet.log`, `2026-12-23T215844Z/coverage-floors.log`, `2026-12-23T215844Z/typst-rerun-branch.log`, `2026-12-23T215844Z/base-origin-main.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Swap the first two sections | 200; both move, versions +1, one user revision | As expected, no other row changed, history 12 -> 13 | 2026-12-23T215844Z/transcript.log, "AC1" | pass |
| AC2 | Entries stored 0,1,3; swap first two without listing the third | 409 on order, nothing moves | As expected | 2026-12-23T215844Z/transcript.log, "AC2" | pass |
| AC2 | Same swap with the third listed | 200; third becomes 2, one revision | As expected, stored 0,1,2 | 2026-12-23T215844Z/transcript.log, "AC2" | pass |
| AC3 | Stale version (RR 9.5) | 409 matching the example body; nothing moves | As expected | 2026-12-23T215844Z/transcript.log, "AC3" | pass |
| AC3 | Missing row | 409 on order; nothing moves | As expected | 2026-12-23T215844Z/transcript.log, "AC3" | pass |
| AC3 | Row added after the page loaded | 409 on order; nothing moves | As expected | 2026-12-23T215844Z/transcript.log, "AC3" | pass |
| AC4 | Duplicate ID | 400 | 400 on order | 2026-12-23T215844Z/transcript.log, "AC4" | pass |
| AC4 | Unknown section ID, unknown path section, another member's IDs and section | 404; nothing moves | As expected | 2026-12-23T215844Z/transcript.log, "AC4" | pass |
| AC4 | Cookie reused after logout, both routes | 401; nothing moves | As expected (rejected by middleware) | 2026-12-23T215844Z/transcript.log, "AC4: revoked session" | pass |
| AC4 | Session revoked between middleware and the write transaction | 401; nothing written | Covered by TestReorderRoutesRecheckSessionInsideTheWrite (race cannot be timed live) | 2026-12-23T215844Z/go-test-race.log (transport/http ok) | pass |
| AC5 | Unchanged order, both routes | 200; nothing written | Profile including updated_at and history identical | 2026-12-23T215844Z/transcript.log, "AC5" | pass |

## Results
- Live run: 34 checks passed, 0 failed.
- go vet: clean. Coverage: app 97.35, domain 99.13, transport/http 88.13, adapters/sqlite 85.33, total 92.07.
- go test -race: every package passed except adapters/typst TestTimeoutKillsTheWholeTree, which is intermittent on Windows (fails 2 of 5 runs on origin/main too, see base-origin-main.log). This change does not touch that package.
- check-coverage.sh fails locally only on internal/sandbox (19.57, floor 20): untouched, and origin/main measures the same 19.6 on Windows. CI runs on Linux.

Verification: Verified (11 scenarios passed, 0 failed, 0 not run)

### Run 2026-12-23T22:11:58Z (gate only)
- Revision: `88d7db121b910e897f84daaebeeda91d7d994cee` (clean). Differs from d5f3a46 only in two test files, so the live scenarios above still apply.
- Environment: as above.
- Execution: `go vet ./...`, `go test -race ./...`, `check-coverage.sh`. Same two local results as above (typst timeout test, sandbox coverage floor).
- Artifacts: `2026-12-23T221158Z/go-test-race.log`, `go-vet.log`, `coverage-floors.log`
- Playwright (`pnpm test:e2e --workers=2`, same revision): 219 passed, 1 skipped, in `2026-12-23T221158Z/playwright.log`.
