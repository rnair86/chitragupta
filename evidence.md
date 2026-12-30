# Proof Evidence: CHIT-122

### Run 2026-12-30T19:12:00Z
- Revision: `bb305748f5e476035f3d8c853532dc6d83b71fb1` (clean)
- Environment: local Windows, Go with `-race`
- Execution:
  - `go test -v -race ./internal/domain -run "TestParseSaveResume(ThemeOverrides|RejectsInvalidInput)"`
  - `go test -v -race ./internal/app -run "TestSaveResume(AppliesThemeOverridesWholeObject|ValidatesMergedFontsAfterReplayAndBeforeReferences|StoresTheHeadsThemeOverridesOnTheRevision)"`
  - `go test -v -race ./internal/transport/mcp -run "TestSaveResume(ToolThemeOverrides|ToolContractErrors|ToolOverrides|InputSchemaMatchesTheContract)"`
  - Full backend CI: `go test -race -covermode=atomic -coverprofile=cover.out ./... && go vet ./... && sh ../scripts/check-coverage.sh cover.out`
- Artifacts:
  - `2026-12-30T191200Z/domain-theme-tests.log`
  - `2026-12-30T191200Z/app-theme-tests.log`
  - `2026-12-30T191200Z/mcp-theme-tests.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Whole-object `theme_overrides` on create/copy/append (set with custom font `Newsreader`, omit-to-keep/copy, replace, `{}` clear) | `documents.theme_overrides_json`, `document_revisions.theme_overrides_json`, and `theme_snapshot_json` match whole-object semantics | All create/copy/append set, omit, replace, and clear assertions passed in both `app` and MCP `tools/call` tests | `2026-12-30T191200Z/app-theme-tests.log`, `2026-12-30T191200Z/mcp-theme-tests.log` (Run 2026-12-30T19:12:00Z) | pass |
| AC2 | Unavailable font family (`Garamond Custom`) and out-of-range margin (`top: 4`) via `tools/call` | `isError: true`, `code: "invalid_input"`, exact field path (`theme_overrides.fonts.body`, `theme_overrides.page.margins_mm.top`), naming missing font | Passed; exact JSON error envelopes matched in `TestSaveResumeToolContractErrors` and `TestSaveResumeToolOverrides` | `2026-12-30T191200Z/mcp-theme-tests.log`, `2026-12-30T191200Z/domain-theme-tests.log` (Run 2026-12-30T19:12:00Z) | pass |
| AC3 | Idempotent replay after custom font removal | Step 6 replays stored result without failing step 7 font check; subsequent non-replay fails step 7 on `theme.fonts.body` before step 8 reference resolution | Passed in both `app` and MCP `tools/call` tests | `2026-12-30T191200Z/app-theme-tests.log`, `2026-12-30T191200Z/mcp-theme-tests.log` (Run 2026-12-30T19:12:00Z) | pass |
| Schema parity | Advertised MCP `save_resume` `inputSchema` matches contract file | `TestSaveResumeInputSchemaMatchesTheContract` passes | Passed | `2026-12-30T191200Z/mcp-theme-tests.log` (Run 2026-12-30T19:12:00Z) | pass |

## Verification Verdict
Verification: Verified
Passed: 4 | Failed: 0 | Not run: 0

Note: Full backend `go test -race` passed all touched packages (`internal/domain` 98.48%, `internal/app` 97.08%, `internal/transport/mcp` 87.27%, `total` 92.71%) and `go vet ./...` passed. Two unrelated Windows-specific issues occurred in untouched packages: `internal/adapters/typst` `TestTimeoutKillsTheWholeTree` failed on Windows process-tree timing, and `internal/sandbox` coverage was 19.57% (min 20%) on Windows where Linux sandbox tests do not run.
