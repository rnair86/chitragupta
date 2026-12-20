# CHIT-59 evidence

### Run 2026-12-19T22:00:00Z
- Revision: `d387eb4c19a226c67b9e76692f68aac2d144e248` (clean)
- Environment: local; built SPA served by the Go test server at http://chitragupta.test:8090 (Playwright globalSetup), chromium + webkit, desktop 1280x720 and phone 390x844
- Execution: `pnpm exec vitest run src/lib/history/diff.test.ts`; `pnpm exec playwright test e2e/history.spec.ts -g "compar|snapshot" --workers=2` with HISTORY_PROOF_DIR set. Full gate earlier: check 0 errors, lint clean, vitest 136 pass, e2e 161 pass.
- Artifacts: 2026-12-19T220000Z/{vitest-diff.log,e2e-compare.log,*-compare-bar.png,*-compare-diff.png}

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Edited highlight, compare v2 with latest | "50" struck in Older line, "20" underlined in Newer line, Older line text equals stored text, selecting it yields exactly that text | As expected in both browsers and viewports | e2e-compare.log tests 1,2,6,7; chromium-desktop-compare-diff.png | pass |
| AC1 | Old text exact for appended words/space edits | Older tokens join to stored string | passes | vitest-diff.log ("keeps the older text exactly") | pass |
| AC2 | Field text holds `<img onerror>` / `<script>` | Printed literally, no img/script/iframe elements, no window.__xss | As expected | e2e-compare.log tests 1,2,6,7 | pass |
| AC3 | Omitted/null/empty fields, custom 1.0 vs 1, key order | identical, zero groups | identical | vitest-diff.log | pass |
| AC3 | Moved entry (within section, across sections), reordered section | one moved group, neighbours not flagged; sort_order renumbering alone is not a diff | as expected | vitest-diff.log | pass |
| AC3 | Hidden toggle, display_style, is_featured, identical snapshots | each reported once; identical -> "No differences" | as expected | vitest-diff.log | pass |
| AC4 | 409 `member` on snapshot GET | Account-not-confirmed notice, no compare view, no rows, no Compare button | As expected in both browsers | e2e-compare.log tests 4,9 | pass |
| Extra | Picker: any two revisions, lower version labelled Older; newest revision asks for second side | labels Older vN-1 / Newer vN (latest) | as expected | e2e-compare.log tests 3,8 | pass |
| Extra | Failed snapshot fetch then Retry | error notice, Retry shows diff | as expected | e2e-compare.log tests 5,10 | pass |
| Extra | 44px targets (Compare button, picker) on phone | >=44px | as expected | e2e-compare.log tests 1,7 | pass |

Known unrelated: e2e download.spec.ts fails (HTTP 500 on export) identically on a clean origin/main checkout; webkit auth/history flakes passed on rerun.
Verification: Verified. Passed: 10 | Failed: 0 | Not run: 0

### Run 2026-12-19T23:00:00Z (after Codex stage-2 findings SP1/SP2/SP3/CR1/SE1)
- Revision: `9aad6d3cabc7a48b5935e0aa866676ad96615a28` (clean), base `8441d26e5232861d4038fe7b592d30f1e1e3d516`; commits a1bb896, 4fe3241, 9aad6d3 on top of d387eb4
- Environment: local, same as run 1; logs redacted of the local user name (no credentials appear)
- Artifacts: 2026-12-19T230000Z/{final-gate-check-lint-vitest.log, final-e2e-full.log, final-e2e-rerun-profile-1.log, final-e2e-rerun-profile-2.log, e2e-compare.log, vitest-diff.log, e2e-full-run1.log, e2e-rerun-failed-branch.log, e2e-baseline-main-download.log, screenshots}

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Edited highlight word diff, old text selectable | unchanged from run 1 | pass in chromium+webkit, desktop+phone | e2e-compare.log | pass |
| AC2 | Markup in field | literal text only | pass | e2e-compare.log | pass |
| AC3 | Omitted fields, custom 1.0/1, moves, hidden, display_style, identical | zero false diffs | 27 unit cases pass | vitest-diff.log | pass |
| AC3 / SP1 | keywords ["Design, Research"] vs ["Design","Research"] | reported, item per line | pass | vitest-diff.log | pass |
| AC3 / SP2 | custom 1 vs "1"; custom arrays with id-like records | JSON-typed display; positional | pass | vitest-diff.log | pass |
| AC3 / SP3 | A,B,C -> C,B,A and ABCDE -> ADCBE | only truly moved items, no "2 to 2" | pass (entries, sections, highlights) | vitest-diff.log | pass |
| AC4 | 409 member on both/one snapshot request | notice at once, no compare state, sibling late answer ignored | pass; stalled-sibling test failed before the fix, passes after | e2e-compare.log (14 passed) | pass |
| AC4 / CR1,SE1 | success first then refusal; reopen refetches both | no residue, 2 fresh requests | pass | e2e-compare.log | pass |

Full gate on 9aad6d3: check 0 errors, lint clean, vitest 144 pass; e2e 165 pass, 4 failed in the full run: download.spec x2 (HTTP 500 on export, fails identically on clean origin/main 8441d26, e2e-baseline-main-download.log) and profile.spec 198 and 265 on chromium (passed on 2 reruns, final-e2e-rerun-profile-1/2.log). Earlier run on 4fe3241 had different flakes (profile 914 x2, webkit account-check 148, webkit auth 7) that passed on rerun (e2e-rerun-failed-branch.log).
Verification: Verified for CHIT-59 scope. Passed: 8 | Failed: 0 | Not run: 0. Open gaps: PDF export failure exists on main (not caused by this change, root cause not investigated); intermittent e2e flakes unrelated to history.

### Run 2026-12-19T23:50:00Z (after Codex re-review: SP3 ABCDE->DECAB, SP4 renumbering)
- Revision: `eab2cfce6463eebdd91d33bd5a43af25e2114b8f` (clean), base `8441d26e5232861d4038fe7b592d30f1e1e3d516`. Commits over 9aad6d3: ac7baa0 (fix), eab2cfc (test).
- Environment: local, as before. Logs redacted of the local user name; no credentials appear.
- Artifacts (all under 2026-12-19T235000Z unless noted): gate-check-lint-vitest.log, vitest-diff.log (31 diff tests), e2e-full.log, e2e-rerun-account-check-{1,2}.log, e2e-baseline-main-full.log, e2e-webkit-only-branch-{1,2}.log, e2e-webkit-only-baseline-{1,2}.log, screenshots. Intermediate build ac7baa0: 2026-12-19T233000Z.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| SP3 | ABCDE -> DECAB (sections), and every one of the 120 reorderings of 5 sections, entries and highlights | no item reported as moved when its index is unchanged; only moves appear | pass | vitest-diff.log ("never reports a zero-distance move", "does not report C as moved from 3 to 3") | pass |
| SP4 | Section sort_order 0,1 -> 5,9, same members and order | each section shows a "Sort order" change (0 -> 5), kind changed, no move note | pass | vitest-diff.log | pass |
| SP4 | Entry sort_order renumbering; reorder, insert and removal | entries show "Sort order"; moves/inserts/removals do not add Sort order rows | pass | vitest-diff.log | pass |
| AC1-AC4 | History compare UI, literal text, member refusals (unchanged since run 2) | pass | 14 compare/refusal e2e cases pass in chromium+webkit | e2e-full.log | pass |

Full gate on eab2cfc: check 0 errors, lint clean, vitest 148 pass. e2e (chromium+webkit): 166 passed, 3 failed:
- download.spec.ts:34 x2 (HTTP 500 on PDF export): fails identically on clean origin/main 8441d26 in a full run and in both webkit-only runs (e2e-baseline-main-full.log, e2e-webkit-only-baseline-*.log). Root cause not investigated; outside this change.
- webkit account-check.spec.ts:148: failed in the combined chromium+webkit full run (shared enrollActiveMember helper, sign-in stayed on /login instead of /change-password within 5s), passes alone twice (e2e-rerun-account-check-*.log) and in webkit-only full runs on the branch (2/2). It also failed in 2 earlier combined full runs on this branch (4fe3241, ac7baa0) and passed in one (9aad6d3); clean main passed it in its one combined full run. Cause not isolated; looks load-sensitive in the combined run. Treat as an open flake gap.
Verification: Verified for CHIT-59 scope. Open gaps: the two above.

## Run 2026-12-20 head cea05a9 (base 8441d26), third fix round
- SP3 (A,B,C -> X,Y,C,A,B): C reported as `Moved from the end, after "Section B" to the start, before "Section A"`; test in diff.test.ts, 32 diff tests, 149 vitest total.
- SP4 (A0,B1 -> A5,B9,N10): A and B each get a Sort order field despite the insertion; combined-changes test covers edits, moves, renumbering, adds, removals.
- Gates: pnpm check 0 errors, lint clean, vitest 149 passed (2026-12-20T010000Z/gate-check-lint-vitest.log).
- E2E (workers=2): e2e-full-run1 166 passed / 3 failed (2 baseline download, 1 webkit documents.spec.ts:41 sign-in flake); branch-trace-on-run 167/2 (download only); branch-full-fast-2 167/download only; branch-full-fast-3 165 passed, webkit flakes auth:7 and history:142 plus download.
- Main under same load: main-full-fast-1 150 passed with webkit flakes account-check:148, auth:7, history:228; main-full-fast-2 153 passed, download only.
- WebKit diagnosis: per-IP login throttle (LOGIN_RATE=60/min, burst 60). Trace stats: main 199 logins (min bucket 28.1); branch before fix 227 (22.9); branch at cea05a9 207 (28.1). LOGIN_RATE=40: branch before fix 15 failures, main 8, with 429s on /api/v1/auth/login in both.
- Baseline PDF failure: download.spec.ts:34 returns HTTP 500, identical on clean main 8441d26.
- Review (single pass, delta eab2cfc..cea05a9): floor-guard clean, git diff --check clean. Mutations killed: kindOf, section Sort order row, entry Sort order row. Survived: describeMove same-neighbour guard (redundant for all 120 permutations of 5).

## Run 2026-12-20 head 5939ced (base 8441d26), fourth fix round (SP3 block fallback)
- Fix: describeMove falls back to "position N of M" among shared items when an item's neighbours travelled with it; zero-distance stays silent. DESIGN.md updated.
- Regression: ABCDEFG -> EFGABCD (sections, entries, highlights): E, F, G all reported; F = "Moved from position 6 of 7 to position 2 of 7". Fails without the fix (verified), 33 diff tests, 150 vitest total. Earlier SP3/SP4 regressions unchanged and passing.
- Gates (2026-12-20T030000Z/gate-check-lint-vitest.log): check 0 errors, lint clean, vitest 150.
- E2E workers=2: run1 166 passed/3 failed (download x2 baseline + webkit documents.spec.ts:41 mobile sign-in stays on /login); run2 167/2 (download only); trace-on 167/2 (download only); retain-on-failure run2 167/2.
- documents:41 is untraced: failure never reproduced under tracing, 24/24 passes in isolation on both branch and main (isolated-documents-B/M.log). Same signature as the proven login-throttle flake (expect not.toHaveURL /login in a sign-in helper), but 429 not captured for this instance.
- Baseline PDF failure download.spec.ts:34 fails identically on clean main 8441d26.
- Review: floor-guard clean and git diff --check clean on cea05a9..5939ced.

## Reconciliation 2026-12-20 head 5939ced (task_eb008287a49f)
- Incomplete log: 2026-12-20T030000Z/branch-retain-1.log was cut off by my own `timeout 280` at 168 of 169 tests (no summary). Its two compare failures, history.spec.ts:562 phone (0ms) and :684 retry snapshot (587ms), were the tests in flight when the process was killed, not assertion failures. Original stack was not recoverable because the kill happened before any report was written.
- Complete capture on the same SHA (2026-12-20T040000Z/full-retain-1.log, no external timeout, --trace retain-on-failure): 167 passed, 2 failed, both download.spec.ts:34 (chromium, webkit). Both compare tests pass.
- Stability: focused compare/snapshot tests x6 (84 runs, chromium+webkit) all passed (focused-compare-x6.log). Earlier full runs on this SHA: 167/2, 167/2, 167/2 (download only) and one 166/3 with webkit documents:41.
- Baseline PDF failure: download.spec.ts:34 returns {"code":"internal_error"} HTTP 500 on export, on branch and clean main 8441d26. Cause not investigated; no CHIT-59 code touches export.
- Intermittent login: webkit sign-in helpers stayed on /login in some fast runs on both trees; proven mechanism is the shared login throttle (429s captured in a prior round). The single documents:41 instance on this SHA was not traced; passes 24/24 in isolation on both trees. Residual uncertainty remains.
