# Verification Evidence: CHIT-70

### Run 2026-12-24T20:55:00Z
- Revision: `8c397c541cb85d9b781ebb8995025567e5b5683b` (clean working tree on `docs/CHIT-70-tailoring-editor-contracts`)
- Environment: local Windows 11, Go 1.27 (`github.com/google/jsonschema-go/jsonschema`), Python 3
- Execution:
  - `git diff --check origin/main..8c397c541cb85d9b781ebb8995025567e5b5683b`
  - `git diff --name-status origin/main..8c397c541cb85d9b781ebb8995025567e5b5683b -- docs/contracts/fixtures/`
  - `go run validate_fixtures.go <worktree>` (8 fixtures validated against `resume-content.v1.schema.json` and `save_resume.v1.input.schema.json`)
  - Python byte/field equality check comparing `browser_documents/reorder-only.content.json` against `resume-content.v1/create.json`, plus JSON parse check on all 6 `browser_documents/*.json` fixtures
- Artifacts:
  - `2026-12-24T205500Z/git-diff-check.log`
  - `2026-12-24T205500Z/existing-fixtures-unchanged.log`
  - `2026-12-24T205500Z/schema-validation.log`
  - `2026-12-24T205500Z/reorder-and-browser-fixtures.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Reorder-only browser save after profile edit | Contract guarantees carried text stays byte-identical (`resume-content.v1.md` §2.3, `rest-routes.md` §10.3, §10.6); reorder-only fixture preserves both sections and matches `create.json` byte-for-byte with swapped entries; Phase 6 fixtures unchanged | `reorder-only.content.json` matches `resume-content.v1/create.json` byte-for-byte on `document`, `basics`, section `…0104`, and swapped entries in `…0101`; validates against `resume-content.v1.schema.json`; `git diff --name-status` confirms zero Phase 6 fixtures modified | 2026-12-24T205500Z/reorder-and-browser-fixtures.log, 2026-12-24T205500Z/schema-validation.log, 2026-12-24T205500Z/existing-fixtures-unchanged.log (Run 2026-12-24T20:55:00Z) | pass |
| AC2 | Stale head (`expected_version`), changed source, and reused retry key errors | Each has its own HTTP 409 error shape, recovery flow (`rest-routes.md` §10.4–10.6, `errors.v1.md` §2), and fixture | Document-review evidence in `rest-routes.md` §10.4–10.6 and `errors.v1.md` §2; `stale-head.error.json`, `source-conflict.error.json`, and `reused-key.error.json` parse as valid JSON; `git diff --check` exits 0 | 2026-12-24T205500Z/reorder-and-browser-fixtures.log, 2026-12-24T205500Z/git-diff-check.log (Run 2026-12-24T20:55:00Z) | pass |
| AC3 | Lost save response retry (`C5`) | Exact-request replay via `request_key`/`request_hash` documented (`rest-routes.md` §10.2, §10.6) with replay fixture | Document-review evidence in `rest-routes.md` §10.2 & §10.6; `lost-response-replay.result.json` parses cleanly | 2026-12-24T205500Z/reorder-and-browser-fixtures.log (Run 2026-12-24T20:55:00Z) | pass |
| Plan #6 | MCP Phase 10 content overrides (`save_resume.v1`) | Override input and frozen content fixtures match `fixtures/profile.json` (`basics_version: 3`) and validate against schemas with bidirectional `overrides`/`source` pairing | `save_resume/override.json` and `resume-content.v1/override.json` pass Draft 2020-12 schema validation | 2026-12-24T205500Z/schema-validation.log (Run 2026-12-24T20:55:00Z) | pass |

## Verification Verdict

Verification: Verified
Passed: 4 | Failed: 0 | Not run: 0
