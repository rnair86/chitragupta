### Run 2026-12-25T02:30:00Z
- Revision: `792c72a` (clean)
- Environment: test; Windows 11, Go 1.27.4, throwaway DATA_DIR, fictional seed member, 127.0.0.1:18097
- Execution: scripts/upgrade.py (origin/main binary, then this branch on the same data dir); go test -race ./...; targeted go test -v
- Artifacts: run1/upgrade.out, run1/go-test-race.log, run1/targeted.log, run1/coverage.txt, run1/typst-timeout-on-*.log

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 upgraded | schema 9 database with a saved revision, start new binary | schema 10, 3 columns, partial index, old row NULL, backup taken | as expected | run1/upgrade.out | pass |
| AC1 fresh | migrations on an empty database | all 10 steps apply | schema_version 10 asserted by cmd and sqlite tests, both packages pass | run1/go-test-race.log | pass |
| AC2 | lookup by owner, other member, unknown and empty key | owner gets row, others ErrNotFound | as expected | run1/targeted.log | pass |
| AC3 | invalid JSON into theme_overrides_json | CHECK rejects | rejected | run1/upgrade.out | pass |
| AC4 | EXPLAIN QUERY PLAN on the lookup | uses document_revisions_request_key | SEARCH v USING INDEX document_revisions_request_key | run1/targeted.log | pass |
| Regression | MCP append and get_document after upgrade | version 2, both revisions listed, '{}' overrides | as expected | run1/upgrade.out | pass |

Verification: Verified (6 passed, 0 failed, 0 not run). The lookup has no HTTP or MCP entry point yet, so AC2 and AC4 are proven at the repository level.

Full suite on 792c72a (-count=1 -race): one failure, internal/adapters/typst TestTimeoutKillsTheWholeTree, a package this branch does not change.
It passes 3 of 3 runs alone on both origin/main and this branch (run1/typst-timeout-on-*.log), so it is load-sensitive on Windows.
The coverage script fails only internal/sandbox (19.57%, minimum 20%), also untouched and a known Windows-only gap.
The upgrade script was published with its throwaway admin password replaced by a generated one.
