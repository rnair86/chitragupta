# CHIT-47 proof: return 404 for missing static files

| File | What it shows |
|---|---|
| `before-go-test.log` | New `TestSPAFallback` cases fail before the fix: missing `.woff2` / `.png` return 200 with index.html. |
| `after-go-test.log` | The same test passes after the fix. |
| `http-probe-real-build.log` | Real SPA build on the e2e server (lines starting `PROBE`): missing files 404 (GET, HEAD), POST 405, real font/favicon 200, `/`, `/profile`, `/documents/abc` 200 HTML, missing `/_app` file 404. Temporary probe spec, not committed. |
| `negative-probe-missing-font.log` | `@font-face` temporarily pointed at a missing file: the smoke test now fails and lists `404 .../instrument-sans-MISSING-probe.woff2` (in CHIT-45 this probe passed). Reverted. |
| `after-full-e2e.log` | Full `pnpm test:e2e` (Chromium + WebKit): 40 passed. |
