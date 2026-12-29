# CHIT-120 Verification Evidence

### Run 2026-12-29T22:00:00Z (Windows local dev, final reviewed SHA)
- Revision: `8d647288519534e75e91aaad304e251dce779206` (clean working tree)
- Environment: local Windows amd64, Go 1.27.4, in-memory fakes for `Renderer.Fonts` in app tests; real SQLite store and HTTP/MCP handlers for transport tests; no Typst compile needed for missing-font refusal.
- Execution:
  - `go test -race -count=1 -v -covermode=atomic -coverprofile=cover-focused.out ./internal/domain ./internal/app ./internal/transport/http ./internal/transport/mcp`
  - `go vet ./...`
- Acceptance-scenario artifact: `2026-12-29T-final/jira-verification.log`
- Supporting artifact: `2026-12-29T-final/vet.log`
- Earlier full-repo run at parent `329d54974884b0d5e844daf44cbb2f586514ee8d` (same production code except the frozen-theme error-classification fix): `2026-12-29T-progress/full-suite.log`, `2026-12-29T-progress/coverage-check.log`, `2026-12-29T-progress/typst-timeout-retry.log`.

### Run 2026-12-29T21:00:00Z (Windows local dev, full-repo check)
- Revision: `329d54974884b0d5e844daf44cbb2f586514ee8d` (clean working tree)
- Execution: full `go test -race -covermode=atomic -coverprofile=cover.out ./...`, `sh ../scripts/check-coverage.sh cover.out`, and standalone rerun of the failing typst test.
- Artifacts: `2026-12-29T-progress/full-suite.log`, `2026-12-29T-progress/coverage-check.log`, `2026-12-29T-progress/typst-timeout-retry.log`.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Domain error shape for `missing_font` | `render_failed` detail serializes as `{"category":"missing_font","message":"font family \"<name>\" is not available"}` | Passed unit tests `TestRenderFailedMissingFontNamesTheFamily`, `TestRenderFailedMissingFontSerializesTheContractDetail` | `2026-12-29T-final/jira-verification.log` (domain section) | pass |
| AC1 | Uncached export via app with missing body font before queue/render | `render_failed`/`missing_font`; `RenderPDF` not called; no artifact or queue slot used; full export queue still returns `missing_font` rather than `busy` | Passed `TestExportRefusesUnavailableFrozenFontsBeforeRendering`, `TestExportRefusesAnUncachedMissingFontBeforeTheFullQueue` | `2026-12-29T-final/jira-verification.log` (app section) | pass |
| AC1 | REST `POST /api/v1/documents/{id}/export` with missing font | HTTP 500 `render_failed` with `details: [{category:"missing_font", message:"font family \"Source Sans 3\" is not available"}]`; no compile on refusal and nothing stored | Passed `TestExportRefusesAnUncachedRevisionWithAMissingFont` | `2026-12-29T-final/jira-verification.log` (HTTP section) | pass |
| AC1 | MCP `render_document` with missing font | `isError: true`, `structuredContent.error.code == "render_failed"`, detail `missing_font` naming family; no compile or stored artifact | Passed `TestRenderDocumentRefusesAMissingFontBeforeRendering` | `2026-12-29T-final/jira-verification.log` (MCP section) | pass |
| AC2 | Stored artifact whose frozen font is removed | REST 200 OK signed link and stored PDF download; MCP success with same SHA/bytes; no `Fonts` call or compile | Passed `TestExportStoredArtifactBypassesTheFrozenFontCheck`, `TestExportServesAStoredArtifactAfterItsFrozenFontIsRemoved`, `TestRenderDocumentServesAStoredArtifactAfterItsFrozenFontIsRemoved` | `2026-12-29T-final/jira-verification.log` (app/HTTP/MCP sections) | pass |
| AC3 | Body available, heading missing | `missing_font` names heading (`Garamond Custom`), nothing rendered or stored; body is checked before heading when both are missing | Passed subtests `heading_missing` and `body_checked_before_heading` in `TestExportRefusesUnavailableFrozenFontsBeforeRendering` | `2026-12-29T-final/jira-verification.log` (app section) | pass |
| Verification | Frozen-theme corruption classification | Malformed or structure-invalid stored theme maps to an internal failure, never `invalid_input` | Passed `TestThemeFontFamiliesRejectsThemesWithoutBothFonts` and app subtests `malformed frozen theme` / `frozen theme without fonts`, asserting `!errors.Is(err, domain.ErrInvalidInput)` | `2026-12-29T-final/jira-verification.log` (domain/app sections) | pass |
| Verification | `go test -race` on domain, app, HTTP, MCP | All pass | Passed: domain 3.164s (98.8%), app 6.168s (97.4%), HTTP 176.477s (88.6%), MCP 59.046s (87.3%) | `2026-12-29T-final/jira-verification.log` | pass |
| Verification | `go vet ./...` | No findings | Exit 0, no output | `2026-12-29T-final/vet.log` | pass |
| Limitation | Full-repo `/...` suite on this Windows host | All backend packages pass | All packages passed except pre-existing Windows-only `internal/adapters/typst.TestTimeoutKillsTheWholeTree` ("the helper's child outlived the timeout"); reproduced alone on unchanged adapter code, unrelated to CHIT-120 | `2026-12-29T-progress/full-suite.log`, `2026-12-29T-progress/typst-timeout-retry.log` | limitation |
| Limitation | Coverage gate on this Windows host | All floors met | Domain 98.81%, app 97.35%, HTTP 88.57%, MCP 87.27%, total 92.77% pass their floors; `internal/sandbox` reports 19.57% on Windows because Linux-only sandbox files/tests are excluded, not touched by CHIT-120 (Linux CI covers it) | `2026-12-29T-progress/coverage-check.log`, `2026-12-29T-final/jira-verification.log` | limitation |

Verification verdict for CHIT-120 acceptance criteria: **Verified** (6/6 acceptance scenarios passed; 0 failed; no acceptance gaps).
Local full-gate limitations are environmental/pre-existing Windows-only failures unrelated to the diff; CI runs on Linux with Typst/fonts present.
