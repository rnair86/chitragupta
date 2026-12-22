# CHIT-84 evidence

## Verification context
### Run 2026-12-22 run1
- Revision: 30c25fb766985cd04a248dcd17a1e18b10db8d00 (clean)
- Environment: local Windows 11, throwaway DATA_DIR, fictional demo seed, 127.0.0.1
- Execution: `python live.py <binary> run1`
- Note: 12/13. The 413 check's Python client saw a connection reset while still uploading (observation-method fault).
### Run 2026-12-22 run2
- Same revision and environment; 413 check now uses curl with Expect: 100-continue. 13/13.
- Artifacts: run2/transcript.txt, run2/server.log, run2/tests.txt, live.py

### Run 2026-12-22 run3 (current)
- Revision: 00babe4b2075e218b2793a3506d045f651c2f014 (clean). Same environment. 13/13 live checks, 30 focused test passes.
- Artifacts: run3/transcript.txt, run3/server.log, run3/tests.txt. All table rows below are re-confirmed by this run.

## Evidence
| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | creates + update in one batch | all apply, one revision, request order | 2 created + 1 updated, revisions 12->13, sort order kept | run3/transcript.txt | pass |
| AC2 | bad date at index 2 | nothing written, key reusable | rows unchanged, same key then succeeded | run3/transcript.txt | pass |
| AC3 | unknown IDs; stale versions | all listed with index | indexes [0,2] and [0,1] | run3/transcript.txt | pass |
| AC4 | 201, empty, Tailoring token | invalid_input, invalid_input, forbidden | as expected | run3/transcript.txt | pass |
| AC5 | storage failure on the 2nd create | earlier entry rolled back | TestBatchUpsertRollsBackWhenApplyingFailsPartway passes (fake store; no live fault injection) | run3/tests.txt | pass |
| AC6 | body over 1 MB | 413 | 413 invalid_input | run3/transcript.txt | pass |

Verdict: Verified (6 passed, 0 failed, 0 not run).
