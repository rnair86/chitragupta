# CHIT-102 verification

### Run 2026-12-25T05:26Z (run1, then run2)
- Revision: `fdbb48fae147ba91891708960bf8d8bd2322e3de` (clean)
- Environment: local Windows, binary built from the revision, http://127.0.0.1:8097, throwaway data directory, fictional seed profile
- Execution: `sh scripts/run.sh` (starts server, seeds, runs scripts/proof.py)
- Artifacts: run1/proof.log, run3/proof.log, scripts/proof.py, scripts/run.sh
- run1: 17/18. The password-gated check used the env-bootstrapped admin, which is not gated, so the 403 was for its role. Check corrected (temporary-password member) and rerun as run2: 18/18.

### Run3 (after review refactor)
- Revision: `bfe3368e69e1b195df355b3029e8b2e699497901` (clean); same environment and execution; run3/proof.log 18/18.

Verification: Verified (run3). Passed 4 | Failed 0 | Not run 0

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Fixture reorder-only append | 200 appended, v2, source null, content identical to fixture | As expected, 1805 bytes identical | run3/proof.log | pass |
| AC2 | Retry after agent appended v3; changed body | 200 with document v3, revision v2, no write; 409 idempotency_key_reused | As expected | run3/proof.log | pass |
| AC3 | Stale append with jd_text | 400 on jd_text, nothing written | As expected | run3/proof.log | pass |
| AC4 | anonymous, gated, admin, cross-origin, member missing/wrong, foreign/unknown id, non-resume | 401/403/403/403/409/404/400, nothing written | As expected; another member's id is covered by the HTTP test only | run3/proof.log | pass |
