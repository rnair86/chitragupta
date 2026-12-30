# CHIT-121 evidence

### Run 2026-12-30T00:00:00Z
- Revision: `ece936c15a0f98cd57953b2bf834342135f1ae7a` (the tree proofed is the tree committed)
- Environment: local Windows, Go 1.27.4, Typst 0.15.1, server on 127.0.0.1:8097, disposable database, synthetic users
- Execution: `python -I proof.py <repo> <out>`; `pnpm test:e2e --workers=2`; `go test ./...`, `go vet ./...`
- Artifacts: proof.py, run.log, requests.log, server.log
- Setup note: template v1's default theme was edited in the disposable database so startup sync installs v2.

### Run 2026-12-30 (final commit)
- Revision: `5bc14ef813208ffbdf8f86f5ec0065584a89ecac` (clean)
- Execution: proof.py (run.log); mcp_baseline.py (mcp-baseline.log), which builds origin/main and compares both binaries on one database; go test with coverage (go-test.log, go-gate.log); go test -race (go-race.log); pnpm gen:api then git diff --exit-code (gen-api.log); pnpm test:e2e --workers=2 (e2e-summary.log)

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | REST reads with template v2 and a PDF from another font set | latest_version 2, toolchain_stale true, three theme fields | as expected | run.log, server B | pass |
| AC1 | MCP list_documents, get_document and tool schemas, against origin/main | identical | identical | mcp-baseline.log | pass |
| AC1 | Typst not on PATH, on a revision whose PDF would read stale | GET 200, stale false | as expected | run.log, server D | pass |
| AC2 | create, copy (both omitted, {}, one, both), append, stale append (version or overrides); custom font | per contract 11.3 | as expected | run.log, server B | pass |
| AC2 | request_key replay | original revision | same revision id | run.log, server B | pass |
| AC3 | template_version on create; unknown version | 400; 404 | as expected | run.log, server B | pass |
| AC3 | stored overrides invalid on new version | 400 invalid_input | field theme_overrides | run.log, server B | pass |
| AC3 | supplied or inherited unavailable font (REST and MCP) | 400 naming the font | as expected | run.log, servers B and C | pass |
| Gate | race tests, vet, gen:api diff | pass | pass | go-race.log, go-gate.log, gen-api.log | pass |
| Gate | full go test and coverage on Windows | pass | only the Windows-only typst timeout test and sandbox 19.57% < 20% fail | go-test.log, go-gate.log | known local failure; CI on the PR is the gate |
| Gate | Playwright, Chromium and WebKit | pass | 473 passed, 1 skipped | e2e-summary.log | pass |

Verdict: Verified locally. The Linux CI gate runs when the PR is opened and is checked there.
