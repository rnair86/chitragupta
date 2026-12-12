# CHIT-45 proof: stabilize the smoke deep-link reload test

All runs use the e2e harness (`pnpm test:e2e`, server on http://chitragupta.test:8090).

| File | What it shows |
|---|---|
| `before-repeat.log` | Before the fix, the test alone x10 passes: the flake needs concurrent load. |
| `before-full-load.log` | Before the fix, 3 Chromium suite runs x2: the test fails 4 of 6 times with aborted `.woff2` requests. |
| `after-full-load.log` | After the fix, the same 3 loaded runs: 40/40 each. |
| `after-5-full-runs.log` | After the fix, 5 consecutive full runs (Chromium + WebKit): 40/40 each. |
| `negative-probe-route-abort.log` | Fixed test with a temporary `route.abort()` on a font: the test fails and lists the request. |
| `negative-probe-route-404.log` | Fixed test with a temporary 404 for a font: the test fails and lists `404 .../instrument-sans-latin.woff2`. |
| `negative-probe-missing-font.log` | Fixed test with `@font-face` pointing at a missing file: passes, because the server's SPA fallback answers missing `/fonts/*` with index.html (200). |
| `negative-probe-missing-font-ORIGINAL-test.log` | Same probe on the original test: it "fails" only on the reload race (Wix font aborted), not on the missing file. |
