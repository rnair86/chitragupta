# CHIT-80 verification

## Context
- Revision: 900cd70 (binary built from the tree committed as 900cd70), 2026-12-22
- Environment: local Windows, Go 1.27, fresh data directory, fictional seed profile, loopback only, WRITE_RATE=40
- Execution: `python live_replay.py <server-binary> <empty-data-dir>`, real HTTP to `/mcp` and `/api/v1`
- Artifacts: run-5/output.log, run-5/server.log, run-5/gate.log, run-5/se1-before.txt, run-5/se1-after.txt, review.md

## Scenarios
| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 replay | Repeat a keyed create | same bytes, no new rows | identical, row counts unchanged | pass |
| AC1 replay | Replay create and update after later edits | first answers, entry untouched | identical, version stayed 3 | pass |
| AC1 replay | Replay after a server restart | same bytes | identical | pass |
| AC1 replay | 8 concurrent calls with one key | one write, one answer | 1 entry, 1 distinct answer | pass |
| AC2 reuse | Same key, other payload | idempotency_key_reused | as expected | pass |
| AC2 reuse | Key shared with save_resume, both directions | idempotency_key_reused | as expected | pass |
| AC3 failure | Failed call, then reuse the key | no record, then success | as expected | pass |
| AC4 rate | Exhausted rate on replay | rate_limited | rate_limited | pass |
| AC4 revoked | Revoked token over HTTP | refused | HTTP 401 at authentication | pass |
| AC4 revoked | Revoked between authentication and write | forbidden | forbidden (package tests only, not reachable over HTTP) | pass |
| Key rule | Malformed key | invalid_input | invalid_input on idempotency_key | pass |
| Contract 4.1 | Keyed 1e400 in data.custom | refused by data validation | invalid_input on data.custom.n | pass |
| Contract 4.1 | Same number with an unknown section | not_found first | not_found | pass |
| Contract 4.3 | Same number under a used key | idempotency_key_reused | as expected | pass |
| No profile text | Stored records and server log | none | none found | pass |
| Regression | save_resume keyed save and replay | unchanged | identical replay | pass |

Verdict: Verified. 16 scenarios passed, 0 failed, 0 not run. The live script makes 20 checks, all passing. Not covered live: key expiry (unit test with a fake clock).

## Gate
`go test -race -count=1 ./...` all packages ok; `go vet ./...` clean. gofmt lists only internal/app/profile_restore_test.go, which this branch does not touch.

## Keyed parse cost (ParseEntryWrite, 0.75 MiB custom object, 20 iterations)
| Input | 9b1d617 | 900cd70 |
|---|---|---|
| unkeyed (reference) | 76 ms, 18 MB | 81 ms, 18 MB |
| keyed, ASCII names | 437 ms, 61 MB, 1.78M allocs | 155 ms, 24 MB, 0.24M allocs |
| keyed, non-ASCII names | 741 ms, 64 MB, 1.58M allocs | 136 ms, 24 MB, 0.21M allocs |

The benchmark was temporary; TestCompareUTF16 keeps the ordering and zero-allocation guarantees.
