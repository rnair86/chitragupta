# CHIT-59 verification evidence (final SHA 5939ced4507fd5871a72720023e39cf38eb2091e, base 8441d26)

Verdict: Verified for CHIT-59 behavior. Two baseline PDF failures and an untraced intermittent WebKit sign-in timeout are disclosed separately below. Full history of earlier runs: [evidence-history.md](evidence-history.md).

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Edited highlight, compare v2 with latest | Changed words struck in Older, underlined in Newer, older text exact and selectable | As expected, chromium and webkit, desktop and phone | 2026-12-20T010000Z/*-compare-diff.png, *-compare-bar.png | pass |
| AC2 | Field text contains markup | Printed literally, no injected elements | As expected | focused-compare-x6.log, full-retain-1.log | pass |
| AC3 | Canonical diff rules (pruning, custom JSON types, moves, sort_order, ABCDEFG to EFGABCD block) | Reported per design | 33 diff tests pass; block fallback test fails without the fix | 2026-12-20T030000Z/gate-check-lint-vitest.log | pass |
| AC4 | Member mismatch (409) on snapshot fetch | Notice, no data, no Compare button | As expected | 2026-12-20T010000Z/*-member-refused.png | pass |
| Gate | pnpm check, lint, vitest | 0 errors, clean, all pass | 0 errors, clean, 150 passed | 2026-12-20T030000Z/gate-check-lint-vitest.log | pass |
| Gate | Full e2e at final SHA, complete capture | Only baseline failures | 167 passed, 2 failed (download.spec.ts:34 chromium and webkit) | 2026-12-20T040000Z/full-retain-1.log | pass with disclosed baseline failures |
| Stability | Compare and snapshot tests x6 | No failures | 84 passed | 2026-12-20T040000Z/focused-compare-x6.log | pass |

Screenshots in 2026-12-20T010000Z were captured at cea05a9; 5939ced only changes diff.ts move wording for block members, which no screenshot shows.

## Disclosures
- Baseline PDF failures: download.spec.ts:34 returns HTTP 500 on export in chromium and webkit, identically on clean main 8441d26. Cause not investigated, outside CHIT-59.
- Interrupted first run: 2026-12-20T030000Z/branch-retain-1.log was cut off by a local 280s timeout at test 168 of 169, so two compare tests show as failed at 0ms and 587ms. They were in flight when killed; diagnostics were not recoverable. Superseded by the complete run above.
- Untraced intermittent WebKit timeout: webkit documents.spec.ts:41 (mobile) once stayed on /login in the sign-in helper (2026-12-20T030000Z/e2e-full-run1.log). It did not recur in later full runs and passed 24/24 in isolation on branch and main. Proven mechanism for this class: shared per-IP login throttle (see 2026-12-20T000500Z-webkit-diagnosis/, login_stats.py); this instance was not traced, so its cause is inferred.
