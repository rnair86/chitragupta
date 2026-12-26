# CHIT-106 verification

Revision a72660f (clean), local build served over http://chitragupta.test:8097, Playwright chromium and webkit, fictional data only.

| Criterion | Expected | Observed | Status |
|---|---|---|---|
| AC1 take a changed entry, overrides reapplied | entry refreshes, own wording kept | as expected (e2e and unit test) | pass |
| AC2 warn before dropping a deleted highlight | dialog, Cancel keeps wording | as expected | pass |
| AC3 deleted source | "Removed from profile", saveable, no reset | as expected | pass |
| AC4 refused save (409) | draft kept, items listed, saves again | as expected | pass |
| Review SP1 highlight deleted under a save | Save held until the member drops it | held, then saved as revision 2 | pass |

Full Playwright suite: 361 passed, 1 skipped. Unit: 418 passed.
