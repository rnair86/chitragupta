# CHIT-109 verification

- Revision: 19b19b2 (clean)
- Environment: local Playwright server, http://chitragupta.test:8090, fictional seed profile
- Execution: draft-recovery spec on chromium and webkit (40 passed); a temporary copy of it with screenshots added, chromium (20 passed)

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | Two drafts, reopen | Both listed; Open forks without changing the original | As expected, desktop and mobile | pass |
| AC2 | Storage blocked or full | "Autosave is off"; Save works | As expected | pass |
| AC3 | Stale save | Compare shown; Save Mine sends base 1, expected 2, no jd_text | As expected | pass |
| AC4 | Discard from compare | Draft removed after confirming; newer revision stays latest | As expected | pass |
| SE1 | Draft rewritten after it was listed | Discard keeps it | As expected | pass |
| CR1 | Draft moved to a newer revision during Open | Not opened on the old base | As expected, edit and copy | pass |
| CR2 | Late compare read during Save Mine | Dialog stays closed | As expected (test only) | pass |
| CR3 | Draft without opened_jd_text | Newer job description kept; draft's offered | As expected | pass |
| SE2 | 401 or member 409 while opening a copy draft | Page reloads; draft stays | As expected (test only) | pass |

## Run at 6e7481f (clean)

draft-recovery spec on chromium and webkit (46 passed); a temporary copy with screenshots, chromium (23 passed). AC1-AC4, SE1, CR1, CR2, CR3 and SE2 were rerun by these and pass.

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| CR4 | Save Mine without choosing the offered job description | The original draft and its text stay | As expected after reload (2026-12-26T-head-6e7481f/cr4-kept-after-save-mine.png) | pass |
| CR5 | Unconfirmed copy moved by another tab between lookup and fork | Not resumed, nothing forked | As expected (unit test in storage.test.ts) | pass (unit only) |
| SE4 | Source 404 with profile 401; profile 503 with source 401 | Page reloads | As expected (test only) | pass |
