# CHIT-99 evidence

Revision 27a5208 (clean). Local test server from the Playwright global setup, seeded fictional data, plain HTTP at http://chitragupta.test:8090 (not a secure context). Chromium and WebKit.

| Criterion | Scenario | Observed | Evidence | Status |
|---|---|---|---|---|
| AC1 two tabs never share a key | Unit tests; real draft modules in two browser tabs | Fork on Open gave two keys and two writer ids | unit-drafts.log, browser-run.log | pass |
| AC2 quota or security error | Unit tests only: no screen writes drafts yet | Nothing evicted, autosaveUnavailable true, memory intact | unit-drafts.log | pass |
| AC3 sign out vs tab writes and quota on the epoch write | Unit tests; real app sign out; second tab | Member keys removed, also with setItem throwing QuotaExceededError; second tab cleared its draft | unit-drafts.log, browser-run.log | pass |
| AC4 second member sees nothing | Unit tests; two-tab run | Second member scan returned 0 drafts | unit-drafts.log, browser-run.log | pass |
| Sign-out warning | Real app | No dialog without drafts; Cancel focused; 44px buttons; Cancel and Escape keep drafts; failed logout keeps drafts; session expiry keeps drafts | browser-run.log, screenshots | pass |

Verdict: Verified for the acceptance criteria. Not covered: no editor screen exists, so draft writing, the autosave-off notice, pending replay and the warning for an unstored draft have unit tests only; no real iOS Safari.
