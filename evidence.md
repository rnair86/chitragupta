# CHIT-95 verification

- Before: main 1b833b8. After: 3df7ba3 (only frontend/e2e/global-setup.ts differs).
- Environment: Docker image built from 1b833b8 (the fix does not change the image), Windows host, CI=1.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Stuck sign-in before the fix | Status and duration recorded in the ticket | 11 x 429, 64-138 ms; ticket comment 10228 | e2e-summaries.log, login-measurements.log | pass |
| AC2 | Three CI image job runs | No test flaky on /login | 3 runs in a row, 233 passed each, 0 flaky | ci-image-runs.log | pass |
| AC2 (local) | Same 4-worker load after the fix | No 429, no /login flake | 296 logins, 0 x 429, 233 passed, 0 flaky | e2e-summaries.log, login-measurements.log | pass |
| AC3 | Server default rate | 5 attempts, then 429 | 401 x5, then 429 (LOGIN_RATE unset) | default-login-rate.log, chit95-429-default-rate.png | pass |
| AC3 | Throttle and 429 message tests unchanged | Pass, no edits | go test ./internal/app ok; 193 frontend unit tests pass; backend diff empty | command output | pass |
