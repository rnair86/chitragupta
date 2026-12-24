### Run 2026-12-24, section actions in the header
- Revision: run3 at 1f6cf38; run4 (320px only) at 943a354, which changes layout only where the entry action row runs out of width
- Environment: local, fresh data directory per run, http://chitragupta.test:8090, seeded fictional profile, Playwright Chromium
- Execution: Playwright MCP script over the UI and member API; every state captured in light and dark

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Entries stored at 0, 2, 3; move the second up | All three rows in moved | 3 rows sent; stored 0, 1, 2 | run3/02-entry-moved | pass |
| AC2 | Move an entry and a section, then reload | New order holds | Charlie, Alpha, Delta; Talks above Interests | run3/02-entry-moved, run3/03-section-moved | pass |
| AC3 | Change the section through the API, then move it | Notice, nothing moves | Notice shown, nothing moved | run3/04-stale-notice | pass |
| AC4 | First and last rows | Matching button disabled | Entry and section ends disabled | run3/01-before | pass |
| AC5 | Enter on Move up at 390px | Focus follows the row; 44px targets | Focus on the moved row; 44px high | run3/02-entry-moved | pass |
| Review | Section actions beside the heading | In the header, apart from entry actions | Heading row on phone and desktop | run3/06, 07, 09 | pass |
| Review | Keyboard order | Rename, Hide, Delete, move, Add Entry, then entries | Same order | tab order log, sections.spec.ts | pass |
| Review | 320px with a long title | No overflow, icons visible | No overflow; icons 16px | run4/08-long-title-320px | pass |

Verification: Verified (8/8).
