# CHIT-118 Evidence

### Run 2026-12-29T03:52:28Z

- Revision: `7b34345f7f7a5aeea010eaaf5ea33a17b346a162` (clean working tree; `git status --porcelain` empty; supersedes Run `20261229T033853Z` at `29015e6` after self-review QA1/QA2 fixes)
- Environment: local Windows 11 (`windows/amd64`), Go 1.27.4, CGO/GCC enabled (race detector available), Typst 0.15.1 on PATH, bundled fonts fetched into gitignored `build/.cache/fonts` from pinned `build/fonts.lock`, frontend untouched (no frontend or API contract changes)
- Execution:
  - `CHITRAGUPTA_REQUIRE_TYPST=1 go test -race -count=1 -v ./internal/adapters/typst -run '^(TestThreePageResumeCompilesToOrderedSVGs|TestRenderSVG.*|TestSlowSVGRenderTimesOut|TestCancelledSVGCallerGetsItsContextError)$'` (from `backend/`)
  - `CHITRAGUPTA_REQUIRE_TYPST=1 go test -race -count=1 -covermode=atomic -coverprofile=cover.out -skip '^TestTimeoutKillsTheWholeTree$' ./...` (from `backend/`; passed on rerun after one pre-existing timing-sensitive MCP rate-limit test flake under parallel package load, see below)
  - `sh ../scripts/check-coverage.sh cover.out` (from `backend/`)
  - `go vet ./...`, `gofmt -l .` (from `backend/`)
  - `CHITRAGUPTA_REQUIRE_TYPST=1 go test -race -count=1 -v ./internal/adapters/typst -run '^TestTimeoutKillsTheWholeTree$'` on HEAD and on a detached `origin/main` (`929ff72`) baseline worktree (Run `20261229T033853Z`)
  - `go test -count=1 -cover ./internal/sandbox` on the detached `origin/main` baseline worktree (Run `20261229T033853Z`)
- Artifacts:
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/acceptance-svg.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/backend-full-race-skip-windows-baseline-retry.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/backend-full-race-skip-windows-baseline.log` (first attempt, MCP timing flake)
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/mcp-rerun-alone.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/backend-coverage.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/go-vet.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/gofmt.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T035228Z/windows-timeout-baseline-test.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T033853Z/baseline-windows-timeout-test.log`
  - `C:/Users/rohit/AppData/Local/Temp/opencode/proof/CHIT-118/20261229T033853Z/baseline-sandbox-coverage.log`

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Three-page fictional resume template/data/theme compiled through the real sandbox test helper and Typst 0.15.1 with `CHITRAGUPTA_REQUIRE_TYPST=1` | `RenderSVG` returns 3 ordered UTF-8 `<svg ...>` strings and removes its temp directory | `TestThreePageResumeCompilesToOrderedSVGs` passed: 3 pages (`419157`, `281751`, `63888` bytes), each starts `<svg viewBox="0 0 612 792" ...` and ends `</svg>`, all valid UTF-8; `renderSVG` asserts the temp root is empty after return | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| AC1 (argv/work folder) | `RenderSVG` compile flags and shared temp workspace (fake helper records args/env/files) | `typst compile --format svg --root <root> --ignore-system-fonts --font-path <dir> --package-path <work>/packages --package-cache-path <work>/package-cache --jobs 2 <root>/main.typ <root>/page-{p}.svg`; same helper limits and read-only package dirs as PDF; temp dir removed | Exact argv/env/work-folder match asserted; PASS; helper flags `--memory-bytes 536870912 --cpu-seconds 12 --file-bytes 20971520 --proxy http://127.0.0.1:9 --request-id req-1` | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| AC1 (page ordering & temp path) | Fake Typst writes page 10, 2, 1 out of order with UTF-8 content; temp root name contains glob metacharacters (`tmp[render]`) | Returned slices ordered 1, 2, 10 with UTF-8 (`—`, `é`) preserved; temp root containing `[` works and is removed | `TestRenderSVGCompilesPagesInNumericOrder` passed (1, 2, 10 numeric order); `TestRenderSVGWithGlobCharactersInTempRoot` passed after QA1 fix (`os.ReadDir` instead of `filepath.Glob`) | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| AC2 | Multi-page SVG files sum to more than 20 MB; second case makes page 1 unreadable (directory) so any read before sizing fails | `os.Stat` sum catches overflow before reading any file; returns `render_failed` (`category: output_too_large`); temp directory removed | `TestRenderSVGOverCapBeforeReading` passed for `svg-over-cap` (two 10,485,761-byte pages = 20,971,522 bytes) and `svg-over-cap-unreadable` (unreadable page 1 plus 20,971,521-byte page 2); both returned `output_too_large` and cleaned the temp root. `TestRenderSVGAcceptsExactlyTheSizeCap` passed at exactly 20,971,520 bytes (boundary) | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| AC3 | Caller cancels `ctx` while fake Typst helper is running (marker proves helper started before cancel); timeout also checked | Subprocess terminated, `ctx.Err()` (`context.Canceled`/`context.DeadlineExceeded`) returned, temp directory removed | `TestCancelledSVGCallerGetsItsContextError` passed: waited for `<work>/root/started` marker from the fake helper after QA2 fix, then cancelled; returned `context.Canceled`, uncategorised internal error, nil pages, temp root empty. `TestSlowSVGRenderTimesOut` passed with `timeout` category and temp root empty | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| AC3 (failure cleanup) | Fake helper returns template diagnostic, no pages, or unexpected `page-x.svg` | Correct error mapping and temp directory removed on every path | `TestRenderSVGFailuresRemoveTheWorkFolder` passed for all three cases (`template_error`, internal no-pages, internal unexpected-page); `renderSVG` asserts temp root empty on each | `20261229T035228Z/acceptance-svg.log` (Run 2026-12-29T03:52:28Z) | pass |
| Backend gate: tests | Full backend suite with `-race`, `CHITRAGUPTA_REQUIRE_TYPST=1`, skipping only pre-existing Windows-only `TestTimeoutKillsTheWholeTree` | All packages pass | Retry run passed all packages (`cmd/chitragupta`, argon2, sqlite, typst, app, domain, sandbox, http, mcp, templates); typst package 88.2%. First attempt hit a timing-sensitive rate-limit assertion in untouched MCP `TestSaveResumeToolScopeAndRateLimit` under parallel package load; isolated rerun passed | `20261229T035228Z/backend-full-race-skip-windows-baseline-retry.log`, `mcp-rerun-alone.log` (Run 2026-12-29T03:52:28Z) | pass |
| Backend gate: coverage floors | `sh scripts/check-coverage.sh cover.out` | All project floors pass; total >= 90%; changed packages above floors | `cmd` 88.03 >= 85, argon2 92.73 >= 90, sqlite 85.39 >= 76, typst 88.19 >= 85, app 97.65 >= 95, domain 98.80 >= 95, http 88.57 >= 85, mcp 87.27 >= 85, total 92.72 >= 90. Only `internal/sandbox` 19.57% (< 20) fails on this Windows host because Linux-only sandbox tests are compiled out; baseline `origin/main` on the same host reports the same 19.57% (`baseline-sandbox-coverage.log`) | `20261229T035228Z/backend-coverage.log`, `20261229T033853Z/baseline-sandbox-coverage.log` (Run 2026-12-29T03:52:28Z) | pass (with pre-existing Windows-only limitation noted) |
| Backend gate: vet/format | `go vet ./...`, `gofmt -l .` | No findings | Both exit 0 with empty output | `20261229T035228Z/go-vet.log`, `gofmt.log` (Run 2026-12-29T03:52:28Z) | pass |
| Pre-existing Windows timeout test | `TestTimeoutKillsTheWholeTree` on HEAD and baseline `origin/main` | Identification of baseline failure | Fails identically on HEAD (`renderer_windows_test.go:22: the helper's child outlived the timeout`) and on unmodified `origin/main` `929ff72`; this branch does not touch `run`, `killWholeTree`, or the Windows helper path | `20261229T035228Z/windows-timeout-baseline-test.log`, `20261229T033853Z/baseline-windows-timeout-test.log` (Run 2026-12-29T03:52:28Z) | pass (baseline confirmed) |
| Scope: domain/app/transport | Interface method added to `domain.Renderer`; `RenderPDF`/`RenderSVG` tests; fakes updated in app export tests, HTTP download tests and MCP render tests | All compile and existing tests pass | Full suite above passes; no production app/transport behavior changed because preview route/admission control is out of scope | `20261229T035228Z/backend-full-race-skip-windows-baseline-retry.log` (Run 2026-12-29T03:52:28Z) | pass |

Verification: Verified for CHIT-118 acceptance criteria on local Windows.
Passed: 11 | Failed: 0 | Not run: 0

Review round 1 (self-review, Low level, reviewers SP + QA against `29015e6`):
- SP: no findings.
- QA1 [Nit]: `filepath.Glob` treated temp-root characters as pattern syntax. Fixed in `7b34345` by listing with `os.ReadDir`; regression test `TestRenderSVGWithGlobCharactersInTempRoot` added.
- QA2 [Nit]: cancellation test used a fixed sleep. Fixed in `7b34345` with a `hang-started` fake helper marker and `waitForRenderStart`; test now cancels only after the helper is running.

Limitations (pre-existing on local Windows, not caused by this change):
- Linux resource limits (`RLIMIT_AS`/`RLIMIT_CPU`/`RLIMIT_FSIZE`) and proxy black-hole behavior are enforced only on Linux; local Windows uses the helper pass-through. CI on `ubuntu-24.04` runs the same real-Typst tests with `CHITRAGUPTA_REQUIRE_TYPST=1` and `-race`.
- `TestTimeoutKillsTheWholeTree` fails identically at the `origin/main` baseline on this Windows host (`baseline-windows-timeout-test.log`).
- `internal/sandbox` tests are Linux-gated, so local Windows coverage for that package is 19.57% at baseline and HEAD (`baseline-sandbox-coverage.log`), below the 20% floor CI enforces on Linux. No sandbox files were changed.
- One full-suite attempt at `7b34345` hit `TestSaveResumeToolScopeAndRateLimit` (untouched MCP rate-limit test) under parallel package load; isolated package rerun and full-suite retry both passed (`mcp-rerun-alone.log`, `backend-full-race-skip-windows-baseline-retry.log`).
- Frontend gates were not run because the diff touches no frontend, contract, or generated API files (`git diff --name-only origin/main..HEAD` lists only backend files).

### Superseded Run 2026-12-29T03:38:53Z

- Revision: `29015e654df978e409cc34264b86866fb1d2076f`. All acceptance scenarios, checks, and pre-existing Windows baseline comparisons passed there; superseded by `7b34345` for the two self-review Nit fixes, so its artifacts are preserved under `20261229T033853Z/`.
