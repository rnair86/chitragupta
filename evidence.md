# CHIT-94 verification evidence

## Run 2026-12-24
- Revision: `892a0c95f7053a410c32bdc5da1980e8d5a58bfa` (the app was built from the same three-file change just before it was committed)
- Environment: local Windows, built SPA embedded in the Go binary, http://chitragupta.test:8090, fresh data dir, fictional seed profile
- Execution: Playwright MCP (light and dark, 1280x800) and Chrome DevTools MCP (dark, 390x844)
- AC3 note: the server rejects a blank required heading field, so no saved entry can lack a name. AC3 was driven by stubbing the profile response to remove one interest's name; the built UI is otherwise unchanged.
- Entry count was 12 before and after (every dialog closed with Escape). No console errors or warnings during the dialog steps.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Delete on work entry "Data Engineer" | "Data Engineer will be removed from Work. Earlier profile revisions keep their copy." | Same text, light, dark and phone width | ac1-work-light.png, ac1-work-dark.png, ac1-work-mobile-dark.png | pass |
| AC2 | Delete on skill "Languages" (name from `name`) | Dialog shows "Languages" | "Languages will be removed from Skills. ..." in both themes | ac2-skill-light.png, ac2-skill-dark.png | pass |
| AC3 | Delete on an entry with no heading field (stubbed response) | "Untitled entry" | "Untitled entry will be removed from Interests. ..." in both themes | ac3-untitled-stubbed-light.png, ac3-untitled-stubbed-dark.png | pass |
