### Runs (2026-12-31)
- CI run 53007544594 (revision 58b8e97) and CI run 53008747233 (revision a68756d, final): image (arm64) job, ubuntu-24.04-arm, no race detector, default limits
- Local Linux amd64 container (golang:1.27-bookworm): benchmark and race/coverage gate at a6cd2c0, mutation run at 19b0a8f (same test code as a68756d)

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | 1 warm-up + 20 sequential previews on arm64 | 3 SVG pages each, p95 < 500 ms | 3 pages each (asserted), p95 116.2 ms, max 116.8 ms; earlier run p95 116.8 ms | arm64/ci-run-53008747233-final.log, arm64/ci-run-53007544594.log | pass |
| AC2 | Run without CHITRAGUPTA_PREVIEW_BENCH | Both tests skip | Both SKIP | local/skip-without-flag.log | pass |
| AC2 | Full go test -race with coverage | Passes, floors kept | Exit 0; total 92.54%, domain 98.5%, app 97.0% | local/backend-race-coverage.log | pass |
| AC3 | Exports under preview saturation on arm64 | Exports run ahead of waiting previews | Previews started before each export: [0 0 0 0 0] | arm64/ci-run-53008747233-final.log | pass |
| AC3 | Same test with a first-come scheduler patched in | Test fails | [4 4 4 4 4], FAIL | local/mutation-fifo.log | pass |
| AC3 | Tight-loop draft churn on arm64 | Other member served, nothing left behind | 816 requests in 4.5 s; every request from the other member succeeded; 0 work folders, 0 child processes | arm64/ci-run-53008747233-final.log | pass |
| AC3 | Design section 16 | Phase 11 row removed, findings in 7.3 | Done | docs/system_design.md | pass |
