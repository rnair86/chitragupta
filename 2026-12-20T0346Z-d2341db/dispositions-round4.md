# CHIT-60 round 4 dispositions (Grok 4.7 re-review of 76f96fb), head d2341dbab1a67ada5ea6397852fa0d01bda9f110

| ID | Finding | Disposition |
|---|---|---|
| ST12 | Write retention across close/reopen undocumented | Fixed: system_design.md 3.6 |
| ST9 | Checkpoint actions lack a divider | Fixed (reconciled to a nit, done cheaply): hairline above .checkpoint-actions |
| ST14 | Stale comment in submitCheckpoint | Fixed |
| ST15 | Stale onClose comment | Fixed |
| ST16 | Reopen test inlines the burst check | Fixed: uses ensureBurstOpen |
| CR6 | No test for late gate after close or in-drawer gate redirect | Fixed: two e2e tests, mutant-checked |
| Gap | Late member/session refusals after reopen untested | Fixed: two e2e tests, mutant-checked |
| Gap | App cap test lacked duplicate-at-capacity assertion | Fixed |
| Gap | Race log not verbose; AC3/AC4 not refreshed | Fixed: go-test-race-verbose.log; evidence.md Refresh 4 |
| ST7 | Drawer is 1174 lines | Deferred (optional) |
| ST13 | history.spec.ts is 1186 lines | Deferred (optional) |
| ST1, ST11 | Earlier nonblocking items | Unchanged |
