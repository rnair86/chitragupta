# CHIT-77 verification

## Run 2026-12-23T22:39:36Z
- Revision: `7e7694a2e0f8739a66e379b50bae21f96c264674` (clean)
- Environment: local server built from that revision at `http://chitragupta.test:8097` (plain HTTP, non-localhost name), fresh data directory, fictional `chitragupta seed` profile; Windows 11, Node 26.8.2, Chromium.
- Execution: `node verify.mjs <frontend> <base-url> <run-dir>` (26 checks) and `node keyboard-dark.mjs` with the same arguments (2 checks).
- Gate: `2026-12-23T223936Z/gate.log`.
- Earlier local runs on superseded revisions passed and are not published.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Edit the second of two introductions and save | Both IDs kept, only that one changes | Same IDs, first identical, only the second summary differs | `2026-12-23T223936Z/verify.log`, `2026-12-23T223936Z/ac1-editing-second.png` | pass |
| AC2 | Add, save, reload | New one is there | Present after reload | `2026-12-23T223936Z/verify.log` | pass |
| AC2 | Remove, then Cancel | Still present | Present after reload | `2026-12-23T223936Z/ac2-removed-undo-offered.png` | pass |
| AC2 | Remove, then Save | Gone | Names after reload: Backend, Lead | `2026-12-23T223936Z/verify.log` | pass |
| AC3 | Blank name, tagline without summary | Errors on that card, typed text kept | Both errors on the new card, tagline kept, nothing sent | `2026-12-23T223936Z/ac3-client-errors.png` | pass |
| AC3 | Server refuses a 101-character name (`maxlength` removed in the page so the request reaches the server) while an earlier card is removed | Error on the matching card, text kept | 400 with `index: 1`, shown on the card sent second; text kept | `2026-12-23T223936Z/ac3-server-error.png` | pass |
| AC4 | Twenty introductions | No add action | 20 cards, no Add Introduction, 20 saved | `2026-12-23T223936Z/ac4-limit.png` | pass |
| AC5 | 390x844 viewport | Controls at least 44x44 | Remove 44x44, Undo 62x44, Add 158x44, fields at least 274x44 | `2026-12-23T223936Z/ac5-mobile-card.png` | pass |
| AC5 | 100-character unbroken name on a removed card | No horizontal scroll | Wraps | `2026-12-23T223936Z/ac5-mobile-removed-long-name.png` | pass |
| Added scope | Basics card with three introductions | All listed in order, paragraph breaks kept | 3 items in order, break kept | `2026-12-23T223936Z/card-desktop.png` | pass |
| Added scope | Basics card at 390px, light and dark | Fits and legible | Fits, legible | `2026-12-23T223936Z/card-mobile.png`, `2026-12-23T223936Z/card-mobile-dark.png` | pass |
| Inferred | Remove one of two invalid cards, then the other | Other card keeps its error; alert goes when nothing is marked | As expected | `2026-12-23T223936Z/verify.log` | pass |
| Inferred | Name typed with surrounding spaces | Remove button name trimmed | "Remove introduction 4, Padded" | `2026-12-23T223936Z/verify.log` | pass |
| Inferred | Keyboard only: Enter on Remove, then Enter again, dark theme | Focus moves to Undo, then the restored name field | As expected | `2026-12-23T223936Z/keyboard-dark.log`, `2026-12-23T223936Z/removed-mobile-dark.png` | pass |

Verdict: Verified (14 passed, 0 failed, 0 not run).

## Notes
- Console errors in the run are the expected 401 before sign-in and the deliberate 400.
- Tall element screenshots show the sticky top bar stitched across the middle. It is a capture artifact.
- Not checked: real iOS Safari.
