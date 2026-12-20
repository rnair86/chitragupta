# CHIT-62 evidence

### Run 2026-12-20T17:45:00Z
- Revision: base `fdaf1a5` dirty (8 modified + RestoreMergePanel.svelte untracked; `git diff` sha256 d7814bc0...675a0d)
- Environment: local Windows 11, Node 26 + pnpm, Go 1.27, Typst 0.15.1; e2e server `http://chitragupta.test:8090` built from this tree by global-setup (fresh temp data dir), Chromium + WebKit
- Execution: `pnpm check`, `pnpm lint`, `pnpm test`, `HISTORY_PROOF_DIR=... npx playwright test --workers=2`, `go vet ./...`, `go test ./...`
- Artifacts: 2026-12-20T1745Z/*.png, e2e-full-run.log, e2e-download-rerun.log, unit-restore-preview.log

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Recreated Atlas (different IDs, same title), merge mode opens | Not paired by default; older Atlas listed brought back, newer Atlas listed removed | Both selects default "Remove it"; summary lists both separately | e2e "pairs a recreated entry..." (chromium+webkit), phone-merge-conflict.png | pass |
| AC1 | Manual pair + Use older version + confirm | POST carries entry_pairs + resolution `restored`; live profile has one Atlas with older text under current ID | Body matched exactly; GET /profile: [atlasNew.id, Atlas, Older role], Borealis, Comet | same e2e test, phone-merge-resolved.png | pass |
| AC2 | Keep newer entry (same section) | Appended after restored entries in current order | Final order preview Atlas (paired), Borealis, Comet (kept); live order matches | same e2e test | pass |
| AC2 | Pair newer section, keep its entry (served snapshots) | Paired section hidden; kept entry moves into restored section after restored entries; exact section_pairs payload | Summary "Recent Work: section hidden, paired with Work, 1 entry removed"; order Acme, Gamma (kept); body exact | e2e "pairs a newer section..." desktop-merge-section-pair.png; server apply covered by Go TestRestoreMergeAppliesPairsConflictsAndKeptOrdering | pass (UI + payload; server apply via Go test) |
| AC3 | Unresolved conflict | Confirm disabled with count | "1 conflict left to resolve", Confirm disabled; enabled after choice | phone e2e + member-refusal e2e (seeded edited highlight) | pass |
| AC4 | Stale 409 in merge mode | Notice, preview rebuilt, choices kept, form draft kept, resend with new current_revision_id and same merge | All observed; second body merge equal to first | e2e "a stale preview keeps the choices..." desktop-merge-desktop.png | pass |
| AC4 | Member 409 in merge mode | Account notice, no stale notice | Observed | e2e "a member refusal is not mistaken..." | pass |
| Layout | Desktop wide / phone full-screen, 44px targets | >700px on desktop; 390x844 sheet on phone; controls >=44px | Observed | e2e assertions, screenshots | pass |
| Unit | Merge preview logic mirroring CHIT-58 scenarios | 12 merge cases green | 23/23 in restore-preview.test.ts; 179/179 unit total | unit-restore-preview.log | pass |
| Regression | Full e2e suite | All pass | 215 passed, 1 skipped (pre-existing), 2 failed in download.spec (missing build/.cache/fonts in new worktree); after `build/fetch.sh fonts` 16/16 download tests pass | e2e-full-run.log, e2e-download-rerun.log | pass |

Verification: Verified
Passed: 10 | Failed: 0 | Not run: 0
Limitation: section pairing e2e uses served snapshots because no REST route creates or deletes sections.

### Run 2026-12-20T18:05:00Z
- Revision: 3437e85 (self-review fixes: status line text, shared section helper)
- Execution: pnpm check/lint/test (179 pass), `npx playwright test e2e/history.spec.ts --workers=2` (84 pass, chromium+webkit)
- Artifacts: 2026-12-20T1805Z/*.png, e2e-history.log
- All rows above re-verified on this revision (history spec covers every merge scenario); download spec unaffected.

### Run 2026-12-20T18:30:00Z
- Revision: external review fixes (committed as the HEAD after 3437e85; see git log)
- Execution: pnpm check/lint/test (181 pass), full `npx playwright test --workers=2` (219 passed, 1 skipped pre-existing), chromium+webkit
- Artifacts: 2026-12-20T1830Z/*.png, e2e-full-run.log
- New coverage: merge no-op copy (e2e), identical pair stays blocked until resolved (unit), changed-entry label follows kept side (unit), unpair then re-pair does not restore the earlier keep (e2e), section select 44px (e2e)
- Verification: Verified. Passed 12 | Failed 0 | Not run 0
