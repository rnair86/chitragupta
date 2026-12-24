# CHIT-96 verification (run3/ screenshots are current; earlier runs are superseded and not published)
## Verification Context
### Run 2026-12-24T19:35:00Z
- Revision: `df8cabd71e4e2cff839d165e56b57909dff57efe` (clean)
- Environment: local test server with fictional seeded demo profile; e2e on http://chitragupta.test:8090
- Execution: pnpm check, lint, test --coverage (run3/*.log, all exit 0); pnpm test:e2e --workers=2 (run3/e2e.log: 253 pass, 1 skipped, 6 failed). Of the 6, two are download.spec (Windows-only, unrelated). Four were sign-in redirects over 5s in account-check/profile; rerun of those files: 59 pass, 1 skipped (run3/e2e-rerun.log).
- Screenshots: all after-* captured at this revision from one script; before-* captured at 4904224.

## Evidence Table
| Criterion | Scenario | Observed | Evidence (run3/) | Status |
|---|---|---|---|---|
| AC1 approval | design approved before change | Jira comment 10237 | CHIT-96 | pass |
| AC2 desktop | 1280 heading | title+count, Add Entry, menu button; open button tinted | after-menu-1280-*, after-{first,hidden,long}-1280-* | pass |
| AC3 phone | 390 heading | menu beside title, full-width Add Entry | after-menu-390-*, after-{first,hidden,long}-390-* | pass |
| AC4 320 long title | no overflow, readable | wraps by word, no horizontal scroll | after-long-320-*, after-menu-320-*, after-rename-320-light; e2e layout test | pass |
| AC5 keyboard | all actions reachable, order matches | yes | sections.spec (e2e.log) | pass |
| AC6 targets | >=44x44 on phone | yes | sections.spec | pass |
| AC7 entry rows | unchanged | 1280 identical; 390/320 1px crop rounding (row height 75.25px) | before-entry-*, after-entry-* | pass |
| AC8 proof | before/after 1280/390/320 light+dark | captured, not yet on the PR | run3/ | not run (published when the PR is opened) |
| Behaviour | moves keep menu open; dismissal during save stays closed (Escape, click away, button) | yes | sections.spec | pass |
| Behaviour | click on another control closes the menu | focus stays on that control (approved wording updated in Jira comment 10237) | run6/e2e.log, sections.spec | pass |
| Behaviour | click on empty space or Escape closes the menu | focus returns to the menu button | sections.spec | pass |
| Behaviour | stale notice closes menu | yes | after-stale-notice-320-light | pass |
| Behaviour | fallback without anchor positioning | full-width bottom sheet, rules forced by injected CSS | after-fallback-sheet-390-light | pass (simulated) |
| Behaviour | real iOS Safari | no device access | - | not run |

### Run 2026-12-24T19:55:00Z
- Revision: `48c4b5efcafa5eb06226348fa6cc8b91d0674fe5` (clean). Since df8cabd: one test added, the dismissal flag now follows the last open or close, and a comment. No visual change, so run3 screenshots still apply.
- Execution: check, lint, unit exit 0 (run4/*.log). Full e2e (run4/e2e.log): 255 pass, 1 skipped, 4 failed: download.spec x2 (Windows-only), history.spec:838 and sections.spec:466 (one-offs under load). sections.spec:466 then passed 60/60 with --repeat-each=30 (run4/repeat-466.log); its cause was not established. history + sections rerun in run4/e2e-rerun.log.

### Run 2026-12-24T20:40:00Z
- Revision: `95d0094c7b2e3c969c0a4029df86c41effed5e5c` (clean). Since 48c4b5e: menu dismissal moved to lib/profile/menu-dismissal.ts (same behaviour), tests added, one DESIGN.md sentence. No markup or CSS change, so run3 screenshots still apply.
- Execution: check, lint, unit (218) pass. Full e2e (run5/e2e.log): 254 pass, 1 skipped, 5 failed: download.spec x2 (Windows-only), sections.spec:561 x2 (the new test looked for a text field that was not on the page; test fixed before commit), history.spec:1781 (one-off). Then sections + history: 110/110.
- Mutations: the three suggested by review each turn sections.spec red.

### Run 2026-12-24T21:00:00Z
- Revision: `95d0094c7b2e3c969c0a4029df86c41effed5e5c` (clean)
- Execution: check, lint, test --coverage exit 0 (run6/*.log). Full e2e (run6/e2e.log): 257 pass, 1 skipped, 2 failed: download.spec in chromium and webkit (Windows-only PDF export, passes in CI).
