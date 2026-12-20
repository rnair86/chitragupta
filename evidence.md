# CHIT-60 evidence

### Run 2026-12-19T20:30:00Z
- Revision: `be873750eff2e3b6d8005365c84c29443d7c8246` (clean), base `main` 059c8f2
- Environment: local Windows; e2e server http://chitragupta.test:8090 built from the worktree, chromium + webkit, --workers=2; Go tests use real SQLite and the real HTTP handler (httptest)
- Execution: `playwright test e2e/history.spec.ts --workers=2` (42 passed); `go test -race -v -run "Checkpoint|DeleteUser"` on app, sqlite, http, cmd
- Artifacts: 2026-12-19T2030Z/e2e-history.log, go-checkpoint-tests.log, shots/*.png (40)

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Name a loaded-page revision "  Before import  " | 201 trimmed name; badge on same row; 31+ loaded rows, selection and Load-older state unchanged; revision count and GET /profile unchanged | As expected on chromium and webkit | e2e-history.log (names a checkpoint in place...); shots/*-desktop-checkpoint-badge.png | pass |
| AC1 | Created response shape and ms timestamp | 201 `{name, created_at}` ms UTC | Matches | go-checkpoint-tests.log TestCreateCheckpointNamesARevisionWithoutChangingTheProfile | pass |
| AC2 | Duplicate name on one revision | 409 conflict, details[0].field name, inline error | Both | TestCreateCheckpointRefusals; shots/*-desktop-checkpoint-duplicate.png | pass |
| AC2 | Whitespace, newline, control char, 101 runes, missing/non-string name | 400 invalid_input on name; 100 multibyte runes accepted | As expected; whitespace shown inline in drawer | TestCreateCheckpointRejectsInvalidNames; e2e | pass |
| AC2 | Another member's, unknown, malformed revision_id | 404 with no details | As expected | TestCreateCheckpointRefusals | pass |
| AC3 | Hard delete member_a with checkpoints for two members | A's checkpoints removed before revisions; B's intact; FK order enforced | As expected | TestDeleteUser, TestProfileCheckpoints | pass |
| AC4 | 409 member refusal while naming | Account-confirmation notice shown, nothing written | Notice shown; server has no checkpoint | e2e phone/desktop test; shots/*-checkpoint-member-refused.png | pass |
| Extra | Anonymous 401, admin 403, member header 409, cross-origin 403 | refusals, nothing written | As expected | TestCreateCheckpointRefusals | pass |
| Extra | 44px targets on phone, focus handling | input, save, cancel, open >= 44px | As expected | e2e phone test; shots/*-phone-checkpoint-form.png | pass |
| Extra | Full e2e suite on earlier tree | all pass | 172 pass, 1 skip, 3 fail: download.spec "Download PDF" x2 (500 on PDF export; bundled fonts cache build/.cache/fonts absent locally, not proven on base) and account-check webkit (passed on rerun, flaky) | e2e-full.log | not verified (gap) |

### Run 2026-12-19T20:50:00Z (delta)
- Revision: `c40df91667a49d70e553e90a6a7f4d00398e6aa9` (clean). Delta from be87375 is test-only (profile_restore_test.go); product code unchanged, so run 20:30 rows remain current.
- Execution: `go vet ./...` and `go test -race ./...` all packages pass. Self-review mutation check: 4 mutants killed (restore hydration dropped, rune limit off-by-one, ownership check removed, sqlite hydration unscoped).

## Refresh for Codex re-review

### Run 2026-12-19T21:30:00Z
- Revision: `d24eb62fc84818dd9756a69949bdb1e5bc727747` (clean), base `main` 059c8f2274db3514aa0d8eff76d971ccd4adbf97. Supersedes the c40df91 rows: product code changed (races, validation, cap, UI), so every row below was rerun on this SHA.
- Environment: local Windows; e2e server http://chitragupta.test:8090 built from this worktree; BUNDLED_FONTS_DIR from `sh build/fetch.sh fonts` (as CI does); chromium + webkit, --workers=2
- Artifacts (dir `2026-12-19T2130Z-d24eb62/`): go-vet.log, go-test-race.log, frontend-check-lint-unit.log, e2e-full.log, shots/ (44). PDF diagnosis in `pdf-diagnosis/`: base-no-fonts.log, branch-with-fonts.log, base-sha.txt.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Name "  Before import  " on v27 after loading 31+ revisions across two pages | 201 trimmed; badge on same row; loaded rows, order, selection unchanged; revision count and GET /profile unchanged | As expected, chromium and webkit | e2e-full.log (names a checkpoint in place...); shots/chromium-desktop-ac1-paginated-checkpoint-badge.png (v27 with "Before import") | pass |
| AC1 | Row selected while the POST is pending | Badge lands on the named row, form stays closed for the new selection | As expected | e2e-full.log (a checkpoint saved after another row was selected...) | pass |
| AC1 | Refresh races the write (either completion order) | Badge shown once, never dropped or doubled | Unit-tested both orders | frontend-check-lint-unit.log (checkpoints.test.ts, 6 tests) | pass |
| AC2 | Duplicate; whitespace, newline, control, U+2028/2029, bidi, 101 runes; foreign, unknown, malformed revision; cap of 50 | 409 / 400 / 404 as contracted; 51st name is 409 on name | As expected | go-test-race.log (TestCreateCheckpoint*, TestCreateProfileCheckpoint*) | pass |
| AC3 | Hard delete with two members' checkpoints | Only the target member's removed, before revisions | As expected | go-test-race.log (TestDeleteUser, TestProfileCheckpoints) | pass |
| AC4 | 409 member refusal | Notice shown, nothing written | As expected | e2e-full.log; shots/*-refusal-checkpoint-member-refused.png | pass |
| Extra | Password-gated member names a checkpoint | 403 must_change_password, nothing written | As expected | go-test-race.log (TestCreateCheckpointRefusesPasswordGatedMembers) | pass |
| Extra | 44px targets; Cancel before Save Checkpoint, stacked on phone | As designed | As expected | shots/chromium-phone-refusal-checkpoint-form.png | pass |
| Gate | go vet; go test -race ./... (fonts set); pnpm check, lint, test; full pnpm test:e2e | all green | vet 0; all Go packages ok; 0 errors, prettier clean, 156 unit tests; e2e 177 passed, 1 skipped, 0 failed | the four logs above | pass |
| Gate | Earlier PDF failures (Download PDF x2) | Cause identified | Reproduced on clean base 059c8f2 without fonts (500, both browsers); passes with fonts (22 passed) | pdf-diagnosis/*.log | pass (environment) |
| Gate | Earlier WebKit account-check failure | Rerun green | Passed in the full run (webkit account-check ok); no recurrence | e2e-full.log | pass |

Verdict: Verified. Counts: pass 11, fail 0, not run 0.

## Refresh 3 (re-review of d24eb62)

### Run 2026-12-19T23:00:00Z
- Revision: `76f96fb81ab3207995e4bfe49c4e7d1bab9df219` (clean), base `main` 059c8f2274db3514aa0d8eff76d971ccd4adbf97. Supersedes the d24eb62 rows.
- Environment: as the previous run; BUNDLED_FONTS_DIR from `sh build/fetch.sh fonts`; chromium + webkit, --workers=2.
- Artifacts (`2026-12-19T2300Z-76f96fb/`): sha.txt, go-vet.log (with "vet exit 0"), go-test-race.log ("test exit 0"), frontend-check-lint-unit.log ("frontend exit 0"), e2e-full.log ("e2e exit 0"), shots/. An earlier full run on fb1c485 (`2026-12-19T2230Z-fb1c485/`) had 4 failures, 429 from the shared login throttle among them, caused by this round's three extra fresh-member tests; fixed in 76f96fb by sharing one member per worker (history spec rerun 50/50, then full run below).

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Write answered after close and reopen, row from an older page retained | Badge on that row, once | As expected, chromium and webkit; mutant that forgets writes on reopen fails it | e2e-full.log (a write answered after closing and reopening...) | pass |
| AC1 | Refresh that left before the write lands after it | Badge stays, once | As expected both browsers; mutant skipping re-apply fails it | e2e-full.log (...left before the write landed after it...) | pass |
| AC1 | Refresh already carrying the write, answer lands later | Badge once, no duplicate key | As expected both browsers; mutant without merge fails it | e2e-full.log (...is not doubled when the answer lands) | pass |
| AC1 | Paginated naming, profile and revision count unchanged | As before | As before, exactly one 400 (the intended invalid name) asserted | e2e-full.log; shots/chromium-desktop-ac1-paginated-checkpoint-badge.png | pass |
| AC2 | Cap pinned at 50 in HTTP and app tests; 51st distinct name and a duplicate at capacity both refused with the cap message | 409 on name, cap message first | As expected; cap-to-51 mutant fails both tests | go-test-race.log (TestCreateCheckpointStopsAtFiftyPerRevision) | pass |
| Gate | go vet; go test -race ./...; pnpm check, lint, test; full e2e | green | all exit 0; 156 unit tests; e2e 183 passed, 1 skipped, 0 failed | the four logs | pass |

Verdict: Verified. Counts: pass 6 (plus unchanged rows from the d24eb62 run for AC3, AC4, gated member, 44px targets), fail 0, not run 0.

## Refresh 4 (re-review of 76f96fb by Cursor Grok 4.7)

### Run 2026-12-20T0346Z-d2341db
- Revision: `d2341dbab1a67ada5ea6397852fa0d01bda9f110` (clean), base `main` 059c8f2274db3514aa0d8eff76d971ccd4adbf97. Supersedes the 76f96fb rows.
- Environment: BUNDLED_FONTS_DIR from `sh build/fetch.sh fonts`; chromium + webkit, --workers=2.
- Artifacts (`2026-12-20T0346Z-d2341db/`): sha.txt, go-vet.log, go-test-race-verbose.log (go test -race -count=1 -v, named tests), frontend-check-lint-test.log, playwright-full.log, shots/.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC3 | Hard delete removes a member's checkpoints before revisions; other members untouched | No orphan rows, no FK error | TestDeleteUser and TestProfileCheckpoints pass under -race | go-test-race-verbose.log | pass |
| AC4 | Another member's revision is refused; 409 member surfaced in the drawer | 404 for foreign revision; notice shown, nothing written | TestCreateProfileCheckpointScopesToTheOwner, TestCreateCheckpointRefusals pass; e2e refusal tests pass in both browsers | go-test-race-verbose.log; shots/*-refusal-checkpoint-member-refused.png | pass |
| AC1 | Close/reopen, refresh-vs-write and merge race tests | Badge once on the right row | Pass in both browsers (named tests in playwright-full.log) | playwright-full.log | pass |
| AC2 | Cap 50 at app and HTTP level, duplicate at capacity returns the cap message | 409 cap first | TestCreateProfileCheckpointStopsAtThePerRevisionLimit (now with duplicate-at-capacity assertion), TestCreateCheckpointStopsAtFiftyPerRevision pass | go-test-race-verbose.log | pass |
| New | Late 409 member refusal delivered after close and reopen | Notice shown, rows dropped | Pass chromium + webkit | playwright-full.log (a late member refusal...) | pass |
| New | Late 401 session refusal delivered after close and reopen | Session notice, rows dropped | Pass chromium + webkit | playwright-full.log (a late session refusal...) | pass |
| New | Late password gate after History closed | No navigation | Pass chromium + webkit (400 ms settle before asserting) | playwright-full.log (a late password gate...) | pass |
| New | Password gate while History is open | Redirect to /change-password | Pass chromium + webkit | playwright-full.log (a password gate while History is open...) | pass |
| Gate | go vet; go test -race -v ./...; pnpm check, lint, test; full e2e | green | vet 0; race 0 (1281 RUN/PASS lines); 0 errors, 156 unit tests; e2e 191 passed, 1 skipped, 0 failed | the logs above | pass |

Mutation checks (file restored after each, verified with cmp):

| Mutant | Location | Killed by |
|---|---|---|
| `startLifecycle !== lifecycle` inverted | HistoryDrawer late-gate guard | late password gate after close; in-drawer gate redirect (both browsers) |
| `r.id === revision.id` inverted | merge into own row | a write answered after closing and reopening reaches an older retained row (both browsers) |
| `startEpoch !== epoch` inverted | stale-answer guard | older-retained-row test, late member refusal, late session refusal (both browsers) |
| Earlier rounds: cap 50 to 51; skip re-apply in loadFirst; reopen forgets writes; in-place append without merge | various | killed in round 3 |

Limitations: internal single-pass review only (workers cannot spawn reviewers); Grok did not run its own mutation checks; ST7 (drawer 1174 lines) and ST13 (history.spec.ts) deferred as optional; ST1 unchanged (adapter keeps the coded duplicate error per the ticket); the console guard allows 400 only within the one validation scenario and 403 only within the late-gate scenario; the PDF/fonts diagnosis compares base-without-fonts against head-with-fonts; leftover directories `_base60` and `chat-scratch/.../base-check` need manual deletion.

Verdict: Verified. Counts: pass 9, fail 0, not run 0.
