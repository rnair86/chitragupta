# CHIT-58 Verification Evidence

### Run 2026-12-19T21:18:13Z
- Revision: `cf7a56a757af85b2d465b5c9d3dbff7e09f2f74a` (clean)
- Environment: local live `chitragupta.exe` server (`http://127.0.0.1:18092`, isolated SQLite `DATA_DIR`, `COOKIE_SECURE=false`) + `go test -v` app & HTTP/SQLite suites
- Execution: Built `./cmd/chitragupta` at `cf7a56a757af85b2d465b5c9d3dbff7e09f2f74a`, ran `verify.ps1` exercising `POST /api/v1/profile/revisions/{id}/restore`, `GET /api/v1/profile`, and `GET /api/v1/profile/revisions`, and captured uncached `go test -v ./internal/app -run TestRestoreMerge` and `go test -count=1 -v ./internal/transport/http -run TestRestore`.
- Artifacts:
  - `2026-12-19T211813Z/ac1-restore-and-merge-200.log`
  - `2026-12-19T211813Z/ac1-profile-after.log`
  - `2026-12-19T211813Z/ac1-revisions-after.log`
  - `2026-12-19T211813Z/ac2-omitted-conflict-400.log`
  - `2026-12-19T211813Z/sp1-omitted-entry-id-400.log`
  - `2026-12-19T211813Z/ac3-dup-entry-pair-400.log`
  - `2026-12-19T211813Z/ac3-foreign-entry-pair-400.log`
  - `2026-12-19T211813Z/ac3-overlap-keep-400.log`
  - `2026-12-19T211813Z/ac3-missing-merge-400.log`
  - `2026-12-19T211813Z/ac4-stale-409.log`
  - `2026-12-19T211813Z/refusals-unchanged-state.log`
  - `2026-12-19T211813Z/app-merge-tests.log`
  - `2026-12-19T211813Z/http-restore-tests.log`
  - `2026-12-19T211813Z/server-stdout.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Live `restore_and_merge` with `entry_pairs`, `conflict_resolutions` (`current` + `restored`), and `keep_current_entry_ids` | 200 `restored: true`, revision `"Restored from v3"` appended; `current_entry_id` survives at restored `sort_order: 1` with restored content, `restored_entry_id` absent from live profile, kept entry appended at `sort_order: 2` | HTTP 200 `{"restored":true,"revision":{...,"version":9,"change_summary":"Restored from v3"}}`; `GET /api/v1/profile` returned 3 work entries (`0, 1, 2`) with expected IDs/content; `GET /api/v1/profile/revisions` listed v9 | `2026-12-19T211813Z/ac1-restore-and-merge-200.log`, `2026-12-19T211813Z/ac1-profile-after.log`, `2026-12-19T211813Z/ac1-revisions-after.log` (Run 2026-12-19T21:18:13Z) | pass |
| AC1 | `section_pairs` with moved same-ID conflict, manual pair, and paired newer section hiding (app + HTTP/SQLite tests) | Paired newer section hidden (`is_hidden=true`), non-kept entries soft-deleted, `restored_entry_id` soft-deleted, paired entries placed in restored section | `TestRestoreMergeAppliesPairsConflictsAndKeptOrdering` (0.01s) and `TestRestoreMergeRouteAppliesPairsConflictsAndKeptEntries` (0.32s) passed | `2026-12-19T211813Z/app-merge-tests.log`, `2026-12-19T211813Z/http-restore-tests.log` (Run 2026-12-19T21:18:13Z) | pass |
| AC2 | Omitted conflict resolution (in-place live HTTP + moved same-ID entry differing in `data`/`display_style`/`is_featured` in app tests) | 400 `invalid_input` on `merge.conflict_resolutions` and nothing written | Live HTTP 400 on `merge.conflict_resolutions` with unchanged state; `TestRestoreMergeSameIDConflictsAndCanonicalEquality` (all 5 subtests) passed | `2026-12-19T211813Z/ac2-omitted-conflict-400.log`, `2026-12-19T211813Z/refusals-unchanged-state.log`, `2026-12-19T211813Z/app-merge-tests.log` (Run 2026-12-19T21:18:13Z) | pass |
| AC2 / SP1 | Omitted `entry_id` property (`{"keep":"current"}`) vs empty `entry_id` in `conflict_resolutions` | 400 `invalid_input` on `field: "merge.conflict_resolutions"` with `index: 0` and nothing written | Live HTTP 400 `{"details":[{"index":0,"field":"merge.conflict_resolutions","message":"entry_id is required"}]}`; `TestRestoreMergeRouteErrorsAndOpenAPISchema` passed (0.54s) | `2026-12-19T211813Z/sp1-omitted-entry-id-400.log`, `2026-12-19T211813Z/http-restore-tests.log`, `2026-12-19T211813Z/refusals-unchanged-state.log` (Run 2026-12-19T21:18:13Z) | pass |
| AC3 | Duplicate `entry_pairs` / `section_pairs`, foreign `entry_pairs` / `section_pairs`, overlapping `keep_current_entry_ids`, incompatible `entry_type`, missing `merge` | 400 `invalid_input` with offending `field`/`index` and zero DB/revision writes | Live HTTP 400s (`index: 1` dup entry pair, `index: 0` foreign entry pair, `index: 0` overlap keep, missing `merge`) + `unchanged_profile=True unchanged_revs=True`; `TestRestoreMergeValidationRejectsInvalidInputsWithoutWriting`, `TestRestoreMergeDuplicateCurrentEntryIDInEntryPairs`, and `TestRestoreMergeRouteErrorsAndOpenAPISchema` passed | `2026-12-19T211813Z/ac3-dup-entry-pair-400.log`, `2026-12-19T211813Z/ac3-foreign-entry-pair-400.log`, `2026-12-19T211813Z/ac3-overlap-keep-400.log`, `2026-12-19T211813Z/ac3-missing-merge-400.log`, `2026-12-19T211813Z/refusals-unchanged-state.log`, `2026-12-19T211813Z/app-merge-tests.log`, `2026-12-19T211813Z/http-restore-tests.log` (Run 2026-12-19T21:18:13Z) | pass |
| AC4 | Stale `current_revision_id` with `restore_and_merge` | 409 `conflict` on `current_revision_id` before merge validation mutates anything | Live HTTP 409 `{"code":"conflict","details":[{"field":"current_revision_id","message":"not the latest revision"}]}` + unchanged state + app/HTTP tests pass | `2026-12-19T211813Z/ac4-stale-409.log`, `2026-12-19T211813Z/refusals-unchanged-state.log`, `2026-12-19T211813Z/app-merge-tests.log` (Run 2026-12-19T21:18:13Z) | pass |

Verification: Verified
Passed: 6 | Failed: 0 | Not run: 0
