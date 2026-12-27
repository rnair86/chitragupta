# CHIT-115 evidence

Feature commit 880caf69e30ca154e251e6f4df474d400c3ae4ed; test review fix f0004202e771fe26cc6237a794d58ab55cce2f67. All data used is fictional.

The mutation logs each demonstrate a failing assertion when the named condition is broken; review-fixed-unit.log shows the restored implementation passes. check, lint, coverage and build logs cover the final test-only change. Browser screenshots and browser-proof.log were collected on the same production code at 880caf6.

The full end-to-end run produced 472 passed, 1 skipped and 1 failed: WebKit history.spec.ts:334 reported a browser console connection error. The unchanged case passed on a single-worker retry. The earlier full run had three Chromium PDF 500 failures before the project fonts were fetched; those three passed in e2e-final.log. The coordinator accepted the single-test retry for handoff; PR CI repeats the full gate.

Chrome DevTools MCP was profile-locked on both attempts; Playwright MCP loaded the sign-in page, and Playwright browser tests and screenshots supplied the scenario evidence. No CHIT-116 Preparing PDF stall was observed.
