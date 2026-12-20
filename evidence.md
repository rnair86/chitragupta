# CHIT-61 proof, head b097c8c
Run 2026-12-20: revision b097c8c6d6dfcae1d781fad44f2e89ea512fad96 (clean). Environment: local Go server + built SPA on http://chitragupta.test:8090 via Playwright (chromium + webkit, phone viewport 390x844); synthetic members only.
| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Open restore dialog on v4 | Summary lists Basics change, 1 changed, 1 removed, 1 brought back; Cancel focused; 44px targets | Matched | restore-e2e.log, *-restore-preview.png | pass |
| AC2 | Save lands while dialog open, confirm | 409 current_revision_id: notice, preview rebuilt, open Basics draft kept, confirm again works with the new revision id | Matched | restore-e2e.log, *-restore-stale.png | pass |
| AC3 | Restore latest revision; server answers restored:false | "makes no changes" with only Close; "Nothing changed" after restored:false | Matched | restore-e2e.log | pass |
| AC4 | 409 member on confirm | Account notice with Reload, no stale notice | Matched | restore-e2e.log | pass |
| AC5 | Confirm a restore | Dialog closes, /profile shows restored values, open Basics draft reset, removed entry's editor closed, history top row "Restored from v4" | Matched | restore-e2e.log, *-restored.png | pass |
| Error paths | Network loss, 400, lost-but-applied answer, failed reload | Inline error + Retry, 400 says nothing changed, close rereads and restarts editors | Matched | restore-e2e.log | pass |
Verification: Verified. Restore e2e 18 passed (9 scenarios x 2 browsers). pnpm check 0 errors, pnpm lint clean, 169 unit tests pass (gate.log).
