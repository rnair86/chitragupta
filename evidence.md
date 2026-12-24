### Run 2026-12-24T15:2xZ
- Revision: 5ecf7d1 (clean)
- Environment: local, fresh data directory, http://chitragupta.test:8090, seeded fictional profile, Playwright Chromium
- Execution: Playwright MCP script over the UI and member API

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Entries stored at 0, 2, 3; move the second up | All three rows in moved | 3 rows sent; stored 0, 1, 2 | run2/02-entry-moved.png | pass |
| AC2 | Move an entry and a section, then reload | New order holds | Charlie, Alpha, Delta; Talks above Interests | run2/02-entry-moved.png, run2/03-section-moved.png | pass |
| AC3 | Rename the section through the API, then move it | Notice, nothing moves | Notice shown, order unchanged, focus restored after Reload Latest | run2/04-stale-notice.png | pass |
| AC4 | First and last rows | Matching button disabled | Entry and section ends disabled | run2/01-before.png | pass |
| AC5 | Enter on Move up at 390px | Focus follows the row; 44px targets | Focus on the moved row; 44x44 | run2/02-entry-moved.png | pass |
| Inferred | Skills with a featured group | Moves stay inside the shown group | Featured cannot move; others swap | run2/05-skills.png | pass |

Also checked in the same run: rename saves after a move with the form open; a deleted moved entry leaves focus on Add Entry.
Verification: Verified (6/6).
