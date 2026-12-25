# CHIT-103 verification

Verdict: Verified. Passed: 5 | Failed: 0 | Not run: 0

## Verification context

### Run 2026-12-25T15:01Z
- Revision: `99881e0` (clean)
- Environment: local Windows 11; the built server binary on 127.0.0.1:18473 with a temporary data directory and the fictional `seed` profile
- Execution: `python -I live.py <binary> <repo>` (HTTP and MCP calls), `go vet ./...`, `go test -race ./...`, `check-coverage.sh`
- Artifacts: `run-99881e0/`

`run-99881e0/e2e.log` comes from `c6766db`; the only later commit adds a Go test, so no served code changed.

## Evidence

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | Restore v1 at head v3 | 200, `restored`, revision 4, content and template as v1, head title/company/role from v1, `jd_text` unchanged | As expected | pass |
| AC2 | Stale `expected_version`; missing or malformed version | 409 on `expected_version`; 404; nothing written | As expected | pass |
| AC3 | Same `request_key` and body again | 200 replays revision 4, no new revision | As expected | pass |
| Contract 10.2 | Same key, different body | 409 `idempotency_key_reused` | As expected | pass |
| Contract 10.8 | Session revoked after middleware, during a replay | 401, no new revision | `TestBrowserDocumentRoutesRecheckTheSessionOnARestoreReplay` passes; it returned 200 when the replay was moved ahead of the re-check | pass |

Theme snapshot and theme-override fallback are asserted by `TestRestoreBrowserResume` and `TestRestoreBrowserResumeThemeOverridesFallBackToHead`, since the REST view does not expose stored overrides.

## Local-only failures
- `check-coverage.sh`: `internal/sandbox` 19.57% against a 20% floor on Windows; package untouched.
- `pnpm test:e2e --workers=2`: 257 passed, 1 skipped, 2 failed (`download.spec` PDF export, Chromium and WebKit). This machine has no renderer assets; export code is untouched.
