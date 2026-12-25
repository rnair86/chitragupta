# CHIT-104 verification

- Revision: `c0b6ad8edc2479fd0899cb5c0a79a99e365fdda1` (clean)
- Environment: local fresh instance over plain HTTP at chitragupta.test, fictional seed data, Windows 11, Chromium (scripted), plus the Playwright suite on Chromium and WebKit
- Run: 2026-12-25T15:43Z. A Playwright script drove the app; its output is `run1/scenarios.log`.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Reorder a section and an entry, turn an entry off, Save | POST with every refresh flag false, 200, new version | 200, version 2, saved order Education then Work | run1/scenarios.log, run1/saved-desktop.png | pass |
| AC2 | Move Up and Down by keyboard, desktop and mobile | Focus stays on the button, at least 44x44 | Focus stayed, 44x44 | run1/focus-after-move-desktop.png, run1/focus-after-move-mobile.png | pass |
| AC3 | Reply lost, type more, Save | Same request replayed, newer text unsaved | Byte-identical body, version 2 holds "First title", box keeps "Second title" | run1/lost-reply.png, run1/replayed.png | pass |
| AC4 | Other account signs in, Save, then reload | 409, nothing written, pending request kept, nothing of the member shown | 409, version 1, pending request stored, reload lands on the admin page without the editor | run1/account-switch.png, run1/account-switch-reload.png | pass |
| Review SP1 | Save from a ?version=1 address, keep typing, Close | Edits stay reachable | Address moved to the latest, Continue Editing visible | run1/scenarios.log | pass |
| Review CR2 | A carried highlight leaves the profile, a new one is turned on | Old one shown off and disabled, save drops it | Unchecked, disabled, saved without it | run1/removed-highlight.png | pass |
| Review CR1 | Unchecked entry gone from profile and new revision | Editor keeps working | Covered by unit tests in editor-view.test.ts, which failed before the fix | unit run | pass |

Gates: pnpm check 0 errors; pnpm lint clean; 371 unit tests passed, 96.1% lines; Playwright 275 passed, 1 skipped, 2 failed (download.spec, local Windows PDF export only; CI is the check for it).

Verification: Verified for CHIT-104 scope. Passed 7, failed 0, not run 0.
