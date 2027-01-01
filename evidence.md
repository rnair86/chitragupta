# Verification Evidence: CHIT-73

## Verification Context

### Run 2027-01-01T05:30:00Z (superseded)
- Revision: `fb4f4587c61ce0b42a7869ea93a544f1cf686c58` (dirty working tree across slices S1-S4)
- Artifacts: `2027-01-01T053000Z/validate.go`, `2027-01-01T053000Z/schema-validation.log`, `2027-01-01T053000Z/go-test.log`, `2027-01-01T053000Z/git-check.log`

### Run 2027-01-01T05:55:00Z (superseded)
- Revision: `4175dfbdf25b639c7eb324abd60fce23fb2f88fe` (clean)
- Artifacts: `2027-01-01T055500Z/validate.go`, `2027-01-01T055500Z/schema-validation.log`, `2027-01-01T055500Z/go-test.log`, `2027-01-01T055500Z/git-check.log`

### Run 2027-01-01T06:05:00Z (superseded)
- Revision: `a461a6e70f4ca8bcb02ecab753030a9d0983ba27` (clean)
- Artifacts: `2027-01-01T060500Z/validate.go`, `2027-01-01T060500Z/schema-validation.log`, `2027-01-01T060500Z/go-test.log`, `2027-01-01T060500Z/git-check.log`

### Run 2027-01-01T06:40:00Z
- Revision: `a377fa76d78db9f8cf95832486abc524701fe95a` (clean)
- Environment: local Windows 11 amd64, `go1.27.4 windows/amd64`, `github.com/google/jsonschema-go` Draft 2020-12
- Execution:
  - `go run <proof-dir>/2027-01-01T064000Z/validate.go <worktree>/docs/contracts`
  - `go test -count=1 ./templates ./internal/transport/mcp` in `<worktree>/backend`
  - `git status --short` and `git diff --check origin/main a377fa76d78db9f8cf95832486abc524701fe95a` in `<worktree>`
- Artifacts:
  - `2027-01-01T064000Z/validate.go`
  - `2027-01-01T064000Z/schema-validation.log`
  - `2027-01-01T064000Z/go-test.log`
  - `2027-01-01T064000Z/git-check.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Allowed Markdown (nested bold/italic, `***deterministic***`, bullet & numbered lists, `https`/`mailto` links, literal `#` and `@`, colons, Unicode `José García`, smart quotes `“Streaming Platform”`, multiline addresses) and minimal no-front-matter letter | Parsed `front_matter` and `blocks` specified by example and validate against `cover-letter-content.v1.schema.json`, `template-data.v1.cover-letter.data.schema.json`, and `save_resume.v1.outputs.schema.json#/$defs/revision_detail` | `create.json`, `minimal.json`, `cover-letter-data.json`, `cover-letter-theme.json`, and `revision_detail` with cover-letter content all validated cleanly | `2027-01-01T064000Z/schema-validation.log` (Run 2027-01-01T06:40:00Z) | pass |
| AC2 | Headings (ATX, Setext including 1-char underline), horizontal rules, pipe tables (multi-column & single-column), raw HTML (inline + multiline `<img\nsrc=x>`), code blocks, inline code, blockquotes, images, nested lists, disallowed `javascript:` links, unclosed emphasis, and malformed front matter (including bare YAML `|` guard, invalid field names, static unknown-field message) | Each rejection specifies `invalid_input` naming exact 1-based line number without echoing untrusted input; schema rejects `javascript:` links, hostless and port-only URLs, C0/C1 control chars and whitespace, 7-line addresses, depth-4 inline nesting, and unknown keys | All 24 rejection fixtures verified with exact 1-based line numbers; all 11 negative schema checks rejected as expected | `2027-01-01T064000Z/schema-validation.log` (Run 2027-01-01T06:40:00Z) | pass |
| AC3 | Token without required scope (`read` calling `save_cover_letter` or `write_cover_letter`; `documents:write` calling `improve_profile`) | Tool refused with `isError: true` + `code: "forbidden"`; prompt refused with JSON-RPC `-32003` + `data.error.code: "forbidden"` | All 3 scope-refusal fixtures validated against `save_cover_letter.v1.outputs.schema.json#/$defs/error` and JSON-RPC `-32003` rules | `2027-01-01T064000Z/schema-validation.log` (Run 2027-01-01T06:40:00Z) | pass |
| Regression | Existing backend contract tests (`go test -count=1 ./templates ./internal/transport/mcp`) | Existing resume schemas and MCP tests remain green (uncached) | Both packages passed uncached (`./templates` 5.010s, `./internal/transport/mcp` 16.473s) against `a377fa76d78db9f8cf95832486abc524701fe95a` | `2027-01-01T064000Z/go-test.log` (Run 2027-01-01T06:40:00Z) | pass |
| Verification (git) | `git diff --check origin/main a377fa76d78db9f8cf95832486abc524701fe95a` and docs-only boundary across all committed modified and added files | Zero whitespace errors; clean tree; only `docs/` contracts, schemas, fixtures, and `system_design.md` touched | Clean working tree at `a377fa76d78db9f8cf95832486abc524701fe95a`; `git diff --check` exited 0 across all 26 changed/added files | `2027-01-01T064000Z/git-check.log` (Run 2027-01-01T06:40:00Z) | pass |
| Verification (approval) | Maintainer approval recorded on Phase 12 contracts | Maintainer approves by reviewing and merging the CHIT-73 PR | Pending rows recorded in all updated contract Approval tables (`cover-letter-content.v1.md`, `save_cover_letter.v1.md`, `save_resume.v1.md`, `template-data.v1.md`, `mcp-tools.md`, `rest-routes.md`, `errors.v1.md`, `render_document.v1.md`). Maintainer explicitly approved proceeding to PR with this pending-merge gap on 2027-01-01 (matching CHIT-71). | Approved exception: awaiting maintainer PR review and merge | not run |

## Verification Verdict

```
Verification: Incomplete (user-approved gap)
Passed: 5 | Failed: 0 | Not run: 1
Approved gap: Maintainer approval is recorded when the maintainer reviews and merges the CHIT-73 PR (explicitly approved by maintainer on 2027-01-01).
```
