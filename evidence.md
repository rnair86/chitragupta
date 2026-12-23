# CHIT-88 evidence

Verification: Verified. 13 passed, 0 failed, 0 not run.
Local run on Windows, go1.27.4, fresh empty DATA_DIR, fictional data, MCP JSON-RPC over /mcp.
`go build ./cmd/chitragupta`, then `python -I verify.py <binary> <run-dir>`.
PUT /profile/basics replace behaviour is covered by app and http tests, not this live run.

### Run 2026-12-23T20:05:28Z (after external finding SP1)
- Revision: `dc445f5fb476c4ebdd36b7da11b351008a85298c` (clean)
- Includes blank, whitespace-only and padded variant id scenarios
- Artifacts: run3/table.md, run3/transcript.json, run3/server.log

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | no basics, expected_version 0 | created, version 1, stored | before version 0; created v1 | pass |
| AC2 | partial variant list | A,B2,C,D | A,B2,C,D | pass |
| AC2 | every current variant listed | request order D,E,C,B2,A | D,E,C,B2,A | pass |
| AC3 | unknown variant ID | not_found on basics.summary_variants[0].id, nothing written | not_found on ['basics.summary_variants[0].id']; state unchanged=True | pass |
| AC3 | more than 20 merged | invalid_input on basics.summary_variants, nothing written | invalid_input on ['basics.summary_variants']; state unchanged=True | pass |
| AC3 | missing field | invalid_input on basics.phone, nothing written | invalid_input on ['basics.phone']; state unchanged=True | pass |
| AC3 | stale version | conflict on basics.expected_version, nothing written | conflict on ['basics.expected_version']; state unchanged=True | pass |
| SP1 | blank variant id | invalid_input on basics.summary_variants[0].id, nothing written | invalid_input on ['basics.summary_variants[0].id']; state unchanged=True | pass |
| SP1 | whitespace-only variant id | invalid_input on basics.summary_variants[0].id, nothing written | invalid_input on ['basics.summary_variants[0].id']; state unchanged=True | pass |
| SP1 | padded variant id | invalid_input on basics.summary_variants[0].id, nothing written | invalid_input on ['basics.summary_variants[0].id']; state unchanged=True | pass |
| AC4 | basics and two entries in one batch | exactly one new revision, by agent | revisions 4 -> 5, last (5, 'agent') | pass |
| AC5 | unchanged basics | unchanged, version kept, no revision | unchanged v4, revision None | pass |
| Plan 6 | server log | no basics text | 90 log lines, leaked [] | pass |
