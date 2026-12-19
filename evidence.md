# CHIT-57 evidence (code SHA aa868399f9bce3a8a86ddaf6dac3b7aec17a1283, base 56dacd93c6498f1a037c1022f5ec32b8a955351b, clean tree, synthetic data only)

Logs: gate-unit.log (check, lint, vitest, build), e2e.log, mutation-*.log. Screenshots are settled (animations disabled) and named `<engine>-<viewport>-<state>.png`.

| Criterion | Scenario | Evidence | Status |
|---|---|---|---|
| Burst grouping | Same actor/token under 10m groups; same token name or exactly 10m splits; page merge overlap, touch, gap | gate-unit.log: 117 unit tests pass (14 files) | pass |
| Pagination | 30 saves: first page 25, Load older appends the exact version sequence (system row included), selection kept, button hidden | e2e.log; desktop screenshots `*-desktop-paginated-selected.png`; mutation-append-drops-last-row.log fails the test | pass |
| Errors with Retry | First-page load fails, desktop and phone shown separately: `*-desktop-load-error.png`, `*-phone-load-error.png` | e2e.log | pass |
| Errors with Retry | Load older fails with loaded rows kept, desktop and phone shown separately: `*-desktop-load-older-error.png`, `*-phone-load-older-error.png` | e2e.log | pass |
| Account refusal | First-page 409 on reopen (nothing held) shows the confirmation notice with Reload | e2e.log (reopen test) | pass |
| Account refusal | Older-page 409 after 25 rows loaded: loaded rows and pagination are discarded and the notice replaces them, desktop and phone: `*-desktop-member-refused.png`, `*-phone-member-refused.png` | e2e.log | pass |
| Session end | Reopen with rows held, then 401: held rows cleared and the session notice shown | e2e.log; mutation-reopen-skips-revalidation.log fails the reopen test | pass |
| Empty state | Newly enrolled member, real zero-revision response, desktop: `*-desktop-empty.png` | e2e.log | pass |
| Refresh | Reopen revalidates and hides held rows; a save finishing while open refreshes; Load older cannot cancel that refresh | e2e.log; mutation-load-older-not-guarded.log, mutation-reopen-skips-revalidation.log | pass |
| Selection highlight | Burst highlighted only while collapsed over the selection; aria-controls resolves | e2e.log; mutation-highlight-inverted.log | pass |
| Phone | Full-height modal, 44px targets, Escape, focus return; phone list: `*-phone-list-selected.png` | e2e.log | pass |
| Gates | pnpm check 0 errors, lint clean, build ok | gate-unit.log | pass |
| Browser suite | `pnpm test:e2e --workers=2`: 155 passed, 1 skipped (the skip predates this change), Chromium and WebKit | e2e.log | pass |
