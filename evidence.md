# CHIT-117 Evidence

### Run 2026-12-29T02:07:21Z

- Revision: `7d720c64c4f73ead5fac6e5a18ead2698767e895` (clean working tree; `git status --short` empty; supersedes Runs `20261229T015622Z` and `20261229T014827Z` after the external review SE1 coalescing fix)
- Environment: local Windows (win32), Go 1.27.4, race detector enabled for Go checks, Typst 0.15.1 on PATH, bundled fonts from `build/.cache/fonts` (fetched via pinned `build/fonts.lock` hashes), binary built from commit `7d720c6`; frontend Node 26.8.2 / pnpm 12.27.0
- Execution:
  - Built `backend/cmd/chitragupta` to `C:\Users\rohit\AppData\Local\Temp\chit117-bin\chitragupta.exe`.
  - Live servers on 127.0.0.1 ports 18096 (missing custom dir), 18097 (empty custom dir), 18098 (symlinked custom dir with fictional Zephyr Sans 3 + duplicate Lato) in fresh temp data dirs; admin created member `proofmember`, completed password change, then exercised `GET /api/v1/fonts` and auth rejections.
  - Scripts: `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/scripts/prepare-custom-fonts.ps1`, `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/scripts/verify-fonts.ps1`.
  - Automated checks recorded under `20261229T020721Z/checks/` (see table).
- Artifacts:
  - `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/20261229T020721Z/bundled-missing/summary.log`, `bundled-missing-run.txt`, `server.stdout.log`
  - `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/20261229T020721Z/bundled-empty/summary.log`, `bundled-empty-run.txt`, `server.stdout.log`
  - `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/20261229T020721Z/custom-symlink/summary.log`, `custom-symlink-run.txt`, `server.stdout.log`
  - `C:/Users/rohit/AppData/Local/Temp/proof/CHIT-117/20261229T020721Z/checks/*.log`

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Bundled fonts only, missing `CUSTOM_FONTS_DIR`, signed-in member with matching `X-Chitragupta-Member` | Server starts; `font_fingerprint` byte-identical to pre-Phase 11; `200 OK` with five bundled families sorted alphabetically, `source: "bundled"`, `Cache-Control: no-store` | Server healthy; startup log `font_fingerprint=5dc60e866b9d77d8b64254c8fc5808939debf1cae2ab8d8b39e299cd4e2f091b` equals independently computed legacy hash; `200`, `Cache-Control: no-store`, body `{"fonts":[{"family":"IBM Plex Serif","source":"bundled"},{"family":"Inter","source":"bundled"},{"family":"Lato","source":"bundled"},{"family":"Source Sans 3","source":"bundled"},{"family":"Source Serif 4","source":"bundled"}]}` | `20261229T020721Z/bundled-missing/summary.log`, `server.stdout.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC1 (empty custom dir) | Bundled fonts only, empty `CUSTOM_FONTS_DIR`, signed-in member with matching header | Same as AC1 | Fingerprint `5dc60e86…f091b` identical to missing-dir run and legacy hash; five bundled families sorted; `Cache-Control: no-store` | `20261229T020721Z/bundled-empty/summary.log`, `server.stdout.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC2 | `CUSTOM_FONTS_DIR` via directory symlink containing fictional new family `Zephyr Sans 3` and duplicate `Lato` | New family appears once as `source: "custom"`; colliding `Lato` appears once as `source: "bundled"`; fingerprint changes to reflect custom files | `200` with 6 sorted families: IBM Plex Serif, Inter, Lato (bundled), Source Sans 3, Source Serif 4 (all bundled), Zephyr Sans 3 (custom); startup log `count=6`, fingerprint `38de715f13dc23363efd5c9ccfbf608de9e72f3225d292aa3b71d615b7968822` differs from bundled-only hash; `link_type=SymbolicLink` | `20261229T020721Z/custom-symlink/summary.log`, `server.stdout.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC3 (anonymous) | `GET /api/v1/fonts` without session | `401` | `401`, body `{"code":"unauthorized","message":"Sign in to continue"}`, `Cache-Control: no-store` | `20261229T020721Z/bundled-missing/summary.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC3 (password-gated) | Member with `must_change_password=true`, matching member header | `403` | `403`, `code: forbidden`, field `must_change_password` | `20261229T020721Z/bundled-missing/summary.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC3 (admin) | Signed-in admin, matching member header | `403` | `403`, `code: forbidden` | `20261229T020721Z/bundled-missing/summary.log` (Run 2026-12-29T02:07:21Z) | pass |
| AC3 (mismatched member) | Member session with missing or another member's `X-Chitragupta-Member` | `409` on `field: "member"` | Both missing and mismatched header return `409`, `code: conflict`, details field `member` | `20261229T020721Z/bundled-missing/summary.log` (Run 2026-12-29T02:07:21Z) | pass |
| SE1 fix regression | Concurrent `Fonts` calls coalesce one in-flight discovery (success and failure), waiters share result/error, cancelled waiter returns `context.Canceled`, retry after failure starts new discovery | One helper invocation for concurrent callers; tests pass under `-race` | `TestFontsCoalescesConcurrentDiscoveries` (success/failure) and `TestFontsWaiterStopsWhenItsContextIsCancelled` pass under `-race`; 15 targeted tests passed | `20261229T020721Z/checks/typst-targeted-race.log` (Run 2026-12-29T02:07:21Z) | pass |
| Tests: domain/app/transport + coverage | Backend full `go test -race -count=1 -covermode=atomic -coverprofile cover.out ./...` and `scripts/check-coverage.sh cover.out` with `CHITRAGUPTA_REQUIRE_TYPST=1` | Gate green; floors total 90, domain/app >=95 | All packages pass except pre-existing Windows-only `TestTimeoutKillsTheWholeTree` in untouched `renderer.go` timeout path (fails identically at base `origin/main` commit `caf1dae`). Coverage: total 92.79% (>=90), domain 98.80% (>=95), app 97.65% (>=95), typst 89.41%, http 88.57%, cmd 88.03%. `internal/sandbox` 19.57% (<20) on Windows-only run; baseline Windows run is also 19.57% and Linux sandbox tests are excluded on Windows. | `20261229T020721Z/checks/backend-full-race.log`, `backend-coverage.log`, `baseline-windows-timeout-test.log`, `baseline-sandbox-coverage.log` (Run 2026-12-29T02:07:21Z) | pass (with pre-existing Windows-only issues noted) |
| Checks: vet/format | `go vet ./...`; `gofmt -l .` | No findings | Both exit 0 with empty output | `20261229T020721Z/checks/go-vet.log`, `gofmt.log` (Run 2026-12-29T02:07:21Z) | pass |
| Checks: frontend API freshness and unit gates | `pnpm check`, `pnpm lint`, `pnpm test --coverage`, `pnpm gen:api`, `git diff --exit-code -- src/lib/api/openapi.json src/lib/api/schema.d.ts` | All pass; generated spec/client current | check/lint/test exit 0 (531 tests, coverage 95.42% statements); `gen:api` reproduces committed files with empty diff | `20261229T020721Z/checks/frontend-check.log`, `frontend-lint.log`, `frontend-vitest.log`, `gen-api.log`, `gen-api-diff.log` (Run 2026-12-29T02:07:21Z) | pass |

Verification: Verified for CHIT-117 acceptance criteria and SE1 fix.
Passed: 7/7 scenarios | Failed: 0 | Not run: 0

### Superseded Runs

- `20261229T015622Z` at `87e2116b6f273ca3b04a6d3ee37e84dc36032dad` (internal-review fixes at 87e2116; all acceptance scenarios/checks passed). Superseded by `7d720c6` for external review SE1 coalescing fix; artifacts preserved under `20261229T015622Z/`.
- `20261229T014827Z` at `095762c40ea4744a44622c7cdb8d271e8b3cc80f` (first implementation; all acceptance scenarios passed). Superseded by `87e2116`; artifacts preserved under `20261229T014827Z/`.

Unrelated pre-existing local Windows issues (reported, not hidden or worked around):
- `TestTimeoutKillsTheWholeTree` fails on Windows at baseline `caf1dae` as well as on this branch (`baseline-windows-timeout-test.log`); the branch does not touch `run`, `killWholeTree`, or the helper spawn code. This test file is Windows-only; CI runs Linux.
- `internal/sandbox` coverage is 19.57% on a Windows-only run (Linux sandbox tests are compiled out); baseline Windows run gives the same 19.57% (`baseline-sandbox-coverage.log`). CI runs Linux and its coverage profile is expected to remain above the 20% floor; no sandbox files changed.
