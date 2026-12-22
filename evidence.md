### Run 2026-12-22T21:22:40Z
- Revision: `e1e9c26e153f6385448409ba20a3e14d3002824a` (clean)
- Environment: local Windows, Go 1.27.4 windows/amd64; tests run from `backend/`
- Execution: targeted verbose app tests, targeted verbose HTTP tests, full gate (`go test -race -count=1 ./...` and `go vet ./...`).
- Artifacts: `2026-12-22T212240Z/app-session-recheck.log`, `2026-12-22T212240Z/http-session-recheck.log`, `2026-12-22T212240Z/go-test-race-all.log`, `2026-12-22T212240Z/go-vet-all.log`

### Run 2026-12-22T21:36:13Z
- Revision: `e74766bd9e7afa2ba823c269f5c3b469a3cb5e15` (clean; tests ran on the identical working tree, which committed unchanged as this SHA)
- Environment: local Windows, Go 1.27.4 windows/amd64; tests run from `backend/`
- Execution: after resolving CR1 and CR2, targeted verbose app tests, targeted verbose HTTP tests, MCP fixture tests, full gate (`go test -race -count=1 ./...` and `go vet ./...`).
- Artifacts: `2026-12-22T213613Z/app-session-recheck.log`, `2026-12-22T213613Z/http-session-recheck.log`, `2026-12-22T213613Z/mcp-auth-fixture.log`, `2026-12-22T213613Z/go-test-race-all.log`, `2026-12-22T213613Z/go-vet-all.log`

### Run 2026-12-22T21:58:22Z
- Revision: `dac4f2ad866cc4f19d9a8ab5f29f831ace0685f7` (clean; merge commit bringing merged CHIT-80 main into the branch)
- Environment: local Windows, Go 1.27.4 windows/amd64; tests run from `backend/`
- Execution: after merging `origin/main` (`1465d75`, CHIT-80), reran the targeted verbose app, HTTP and MCP tests plus the full gate (`go test -race -count=1 ./...` and `go vet ./...`). An initial full run hit the existing Windows `TestTimeoutKillsTheWholeTree` timing flake in `adapters/typst`; its isolated rerun passed and the full rerun passed.
- Artifacts: `2026-12-22T215822Z/app-session-recheck.log`, `2026-12-22T215822Z/http-session-recheck.log`, `2026-12-22T215822Z/mcp-auth-fixture.log`, `2026-12-22T215822Z/go-test-race-all.log`, `2026-12-22T215822Z/go-vet-all.log`

### Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| Session revoked after middleware | Delete session before write transaction for basics, create entry, update entry, delete entry | 401 `unauthorized` `Sign in to continue`; profile and revisions unchanged | All four app and HTTP cases passed; rows and revisions unchanged | app-session-recheck.log, http-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Session expired after middleware | Expire session before write transaction and freeze app clock at the exact stored expiry for all four writes | 401 `unauthorized`; nothing written, including at the inclusive expiry instant | All four app and HTTP expiry cases passed; exact-expiry subtests passed with no writes; rows and revisions unchanged | app-session-recheck.log, http-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Account removed or disabled | Remove account (app tests; HTTP hook for all four routes) or disable account (app and HTTP hook) for all four writes | 401 `unauthorized`; nothing written | All cases passed; `profileBasics`/sections/entries/revisions unchanged | app-session-recheck.log, http-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Must change password after middleware | Set `must_change_password = true` before write transaction for all four writes | 403 `forbidden`, message `Change your password to continue`, detail field `must_change_password`, message `A new password is required`; nothing written | All four app and HTTP cases passed with matching body and no writes | app-session-recheck.log, http-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Non-user role after middleware | Change role to `admin` before write transaction for all four writes | 403 `forbidden`, message `You do not have access to this`; nothing written | All four app and HTTP cases passed with matching body and no writes | app-session-recheck.log, http-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Error precedence | Combined mutations: deleted/expired session or removed/disabled account beats gate and role; gate beats role | 401 before gate before 403 role | Combined precedence subtests passed | app-session-recheck.log (Run 2026-12-22T21:58:22Z) | pass |
| Valid session unchanged | Existing basics and entry save/edit/delete tests, including after merging CHIT-80 main | Same responses, versions and revisions as before | Targeted valid-flow tests and full suite passed on the merged tree | app-session-recheck.log, http-session-recheck.log, go-test-race-all.log (Run 2026-12-22T21:58:22Z) | pass |
| MCP token while browser gate active | Valid member token initializes while `must_change_password=true`; browser fixtures activated only for browser-write setup | MCP token works without browser gate; fixture remains gated in auth test | TestMCPAuthAndMethodRejections passed with stored member still gated; browser fixture tests passed | mcp-auth-fixture.log, go-test-race-all.log (Run 2026-12-22T21:58:22Z) | pass |
| Seed path needs no session | `chitragupta seed` and app seed-path tests | Seed profile loads with all fixture sections/entries; browser write checks remain enforced | Seed command tests and seed-path app tests passed | app-session-recheck.log, go-test-race-all.log (Run 2026-12-22T21:58:22Z) | pass |
| CI gate | `go test -race -count=1 ./...`; `go vet ./...` | Both succeed | `go test` exit 0; `go vet` exit 0 with no output | go-test-race-all.log, go-vet-all.log (Run 2026-12-22T21:58:22Z) | pass |
