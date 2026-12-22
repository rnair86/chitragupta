# CHIT-81 evidence

### Run 2026-12-22T22:57:35Z
- Revision: 1e9bd02b963da2c7161c7cd52d30867b07b55d5b plus uncommitted CHIT-81 changes; diff SHA-256 43581976e70d1122 ; committed unchanged as 283c8b24940c085f13ad0f7ec5040cb3a7ee7eb2
- Environment: local Windows, throwaway server on 127.0.0.1:8097, fresh data dir (clean start, migrations included), fictional accounts
- Execution: python proof.py run1/chitragupta.exe run2/data; go test -race -v for the session re-check
- Artifacts: run2/scenarios.log, run2/session-recheck.log, run2/server.log. run1 is a harness error (login rate limit), not a product failure.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Create with a title | 201, custom, visible, last, unused slug | As expected; duplicate title gets -2; deleted slug not reused is covered by unit test | run2/scenarios.log | pass |
| AC2 | 50 live sections | create 400 on title; rename and hide work | As expected | run2/scenarios.log | pass |
| AC3 | Rename and hide, equal request | only those fields and version change; equal keeps version | As expected, no extra revision | run2/scenarios.log | pass |
| AC4 | Stale, foreign, anonymous, admin, gated, no member header, cross-origin | 409, 404, 401, 403, 403, 409, 403 | As expected for create and update | run2/scenarios.log | pass |
| AC5 | Session revoked, expired, disabled, gated or re-roled before the transaction | nothing written | Automated race injection; not reproducible by hand | run2/session-recheck.log | pass |

### E2E runs at 283c8b24940c085f13ad0f7ec5040cb3a7ee7eb2
- Full suite, unchanged test behaviour (server log copied to a file): 219 passed, 1 skipped. e2e/full-run-passed.log
- Full suite with Chromium `--no-proxy-server` (temporary, not committed): 219 passed, 1 skipped. e2e/full-run-no-proxy.log
- Other full runs failed 1 to 3 tests, a different set each time, mostly sign-in or navigation not finishing within 5 s. e2e/full-run-failed.log

Cause of the intermittent failures (local machine, not this change): Windows proxy auto-detection is on, and Chromium waited about 7.2 s for one proxy lookup before sending the request. The request had no send time or server address in the trace, the server never logged it in the run that had server logging, and the Chromium network log shows the gap between SUBMITTED_TO_RESOLVER_THREAD and PROXY_RESOLUTION_SERVICE_RESOLVED_PROXY_LIST. e2e/netlog-summary.txt
Not covered by that analysis: download.spec.ts in the first run failed because bundled fonts were not yet fetched in this worktree, and the profile.spec.ts:758 failure in that run passed alone and was not diagnosed.
