# CHIT-82 evidence

### Run 2026-12-23T23:58:24Z
- Revision: e1494fc (clean)
- Environment: local, http://127.0.0.1:18282, fresh data dir, fictional seed member, Windows
- Execution: go build ./cmd/chitragupta; serve; seed; python -I prove.py (HTTP calls plus read-only SQLite checks)
- Artifacts: run1/api-transcript.log

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | POST work entry with display_style compact | stored, returned, in new revision | 201 compact; row compact; revision 12 -> 13 holds compact | pass |
| AC2 | POST skill entry with is_featured true | stored | 201 true; row is_featured=1; revision holds true | pass |
| AC3 | Wrong type / bad value, create and update (8 requests) | 400 on field, nothing written | all 400 invalid_input on the flag; entries, versions, revisions unchanged | pass |
| AC4 | Update without flags, same and changed data | flags kept | same data: no write; changed data: version 2, still compact | pass |
| Rule 3 | Flag-only update | version up, new revision | version 2, row and revision updated | pass |

Verdict: Verified (5 pass, 0 fail, 0 not run)

HEAD 6d2236e differs from the verified e1494fc by one Go comment only.
