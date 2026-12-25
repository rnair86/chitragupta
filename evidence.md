# CHIT-104 verification

- Revision: `21ec996ae393159bc6b5769c9e6af90dc45d3f63` (clean). Run 1 was on `c0b6ad8` and is kept under `run1/`
- Environment: local fresh instance over plain HTTP at chitragupta.test, fictional seed data, Windows 11, Chromium (scripted), plus the Playwright suite on Chromium and WebKit
- Run 2: 2026-12-25T16:11Z, every scenario repeated. A Playwright script drove the app; its output is `run2/scenarios.log`.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Reorder a section and an entry, turn an entry off, Save | POST with every refresh flag false, 200, new version | 200, version 2, saved order Education then Work | run2/scenarios.log, run2/saved-desktop.png | pass |
| AC2 | Move Up and Down by keyboard, desktop and mobile | Focus stays on the button, at least 44x44 | Focus stayed, 44x44 | run2/focus-after-move-desktop.png, run2/focus-after-move-mobile.png | pass |
| AC3 | Reply lost, type more, Save | Same request replayed, newer text unsaved | Byte-identical body, version 2 holds "First title", box keeps "Second title" | run2/lost-reply.png, run2/replayed.png | pass |
| AC4 | Other account signs in, Save, then reload | 409, nothing written, pending request kept, nothing of the member shown | 409, version 1, pending request stored, reload lands on the admin page without the editor | run2/account-switch.png, run2/account-switch-reload.png | pass |
| Review SP1 | Save from a ?version=1 address, keep typing, Close | Edits stay reachable | Address moved to the latest, Continue Editing visible | run2/scenarios.log | pass |
| Review CR2 | A carried highlight leaves the profile, a new one is turned on | Old one shown off and disabled, save drops it | Unchecked, disabled, saved without it | run2/removed-highlight.png | pass |
| Review CR3 | Move a highlight past one the save drops | Saved order changes | Saved "Added later" then "Northwind Labs first" | run2/scenarios.log, run2/removed-highlight.png | pass |
| Review CR4 | Open revision 1 while a save is still reading back | Chosen address kept | Query stays ?version=1 | run2/scenarios.log, run2/late-read-back.png | pass |
| Review CR1 | Unchecked entry gone from profile and new revision | Editor keeps working | Covered by unit tests in editor-view.test.ts, which failed before the fix | unit run | pass |

Gates: pnpm check 0 errors; pnpm lint clean; 374 unit tests passed, 96.1% lines; editor browser spec 20 passed. The full browser suite on this revision runs in CI.

Verification: Verified for CHIT-104 scope. Passed 9, failed 0, not run 0.
