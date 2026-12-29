# CHIT-119 Verification Evidence

### Run 2026-12-29T05:30:00Z

- Revision: `72c9c3dc7cb84e45ca289eec3ea9425675726f46` (clean; docs contract clarification commit after `afee19d`, Go code identical to `afee19d`)
- Environment: local Windows, Go 1.27 toolchain, GCC for `-race`; backend unit tests only (no HTTP preview route in scope)
- Execution: deterministic Go tests under `-race` for domain, app admission/export, transport error mapping, and the full backend suite; `go vet ./...`; baseline Windows check on `origin/main`.
- Artifacts (published on the `proof/CHIT-119` branch):
  - `race-domain-app.log`
  - `race-transport-mapping.log`
  - `full-backend-race-tests.log`
  - `coverage-race-summary.log`
  - `cover-race.out`
  - `baseline-windows-limitations.log`
  - `go-vet.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 export priority | Saturated worker with queued preview + queued export; full preview queue + export via App | Export gets worker first; export not busy; existing export behavior preserved | Passed: `TestExportGetsWorkerBeforeQueuedPreviewsAndIsNotBlockedByPreviewQueue`, `TestExportGetsTheWorkerAheadOfQueuedPreviewsThroughTheApp`, `TestExportStoresTheFirstRenderAndReusesIt`, `TestFullQueueRefusesMissesButNotStoredHits` | race-domain-app.log (Run 2026-12-29T05:30:00Z) | pass |
| AC2 same-draft cancellation | Queued and compiling preview replaced by newer same `(user, draft_id)`; other draft and other user same draft id | Slot ownership transfers once, old context cause `errPreviewSuperseded` / `409 conflict` on `draft_id`, no double-decrement, cross-tab isolated | Passed: `TestSupersedingCompilingPreviewTransfersSlotAndCancelsOld`, `TestSupersedingCompilingPreviewTakesAFreeWorkerDirectly`, `TestSupersedingCompilingPreviewAtUserCapTransfersItsSlot`, `TestSupersedingQueuedPreviewKeepsQueueSlotAndOrder`, `TestPreviewCancellationIsScopedPerDraftAndUser`, `TestPreviewSupersededWrapsConflictOnDraftID`, `TestPreviewErrorsMapToContractStatuses` | race-domain-app.log, race-transport-mapping.log | pass |
| AC3 per-user cap and full compiling queue | Two active previews incl. one writing; third request for user (same draft too); compiling preview targeted while preview queue full | `503 busy` with `retry_after_s: 5` / `Retry-After`; old compiling preview not cancelled on rejection | Passed: `TestPerUserPreviewCapIncludesWritingRequest`, `TestCompilingPreviewIsNotSupersededWhenPreviewQueueIsFull`, `TestPreviewBusyCarriesTheDelay`, `TestPreviewErrorsMapToContractStatuses` | race-domain-app.log, race-transport-mapping.log | pass |
| AC4 floor and handoff race | `RENDER_QUEUE=1` preview capacity floor 1; waiter cancelled at worker handoff instant under `-race` | Preview queue capacity 1; zero worker/per-user slots leaked for exports and previews | Passed: `TestPreviewQueueCapacityFloorAndBusyAnswer`, `TestExportHandoffRacingCancellationNeverLeaksWorker`, `TestPreviewHandoffRacingCancellationNeverLeaksSlots`, `TestCancelledQueuedPreviewReleasesItsSlotAndQueueSpace`, `TestPreviewDoneWithoutReleaseWorkerFreesItsHoldings` | race-domain-app.log | pass |

## Commands and Results

- `go test -race ./internal/domain ./internal/app -count=1 -v -timeout 180s` -> PASS; complete package test run for both `internal/domain` and `internal/app` (all tests, not a subset) (`race-domain-app.log`).
- `go test -race ./internal/transport/http -run TestPreviewErrorsMapToContractStatuses -count=1 -v -timeout 60s` -> PASS (`race-transport-mapping.log`).
- `go vet ./...` -> PASS (exit 0, empty output; `go-vet.log`).
- `go test -race -covermode=atomic -coverprofile cover-race.out -skip '^TestTimeoutKillsTheWholeTree$' ./... -count=1 -timeout 15m` -> PASS, all backend packages under `-race` (`full-backend-race-tests.log`). The skipped test is a pre-existing Windows-only failure reproduced on unmodified `origin/main`; the applicable Linux CI job runs it.
- `sh ../scripts/check-coverage.sh cover-race.out` -> app 97.33% (floor 95), domain 98.80% (95), transport/http 88.57% (85), mcp 87.27% (85), sqlite 85.39% (76), argon2 92.73% (90), typst 88.19% (85), cmd 88.03% (85), total 92.74% (90) (`coverage-race-summary.log`).
- Baseline limitation (not treated as passing): on this Windows host `internal/sandbox` reports 19.57% (9/46) against its 20% floor because Linux-only sandbox tests are compiled out; `origin/main` (`0f80879`) reports the same 9/46 = 19.57% and also fails `TestTimeoutKillsTheWholeTree` (`renderer_windows_test.go:22: the helper's child outlived the timeout`) identically (`baseline-windows-limitations.log`). Both packages are unchanged by CHIT-119; Linux CI is the applicable check for those two Windows-inapplicable gates.
- No live HTTP preview route exists yet (explicitly out of scope for CHIT-119; CHIT-123 adds it).
