### Run 2026-12-17
- Revision: f2ac8d42e1e2bd9eac5caf4949b130e7c1e51b53 (clean)
- Environment: local, Go test suite with real SQLite store (sqlite and HTTP tests) and in-memory fake store (app tests)
- Execution: go test -race -count=1 ./... ; go vet ./... ; targeted -v run

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | First basics save and first entry create | v1 system "Starting profile" then v2 change | 2 revisions as expected | targeted-tests.txt | pass |
| AC2 | All-empty first basics save | basics version 1, zero revisions; next change appends v1 and v2 | as expected | targeted-tests.txt | pass |
| AC3 | Unchanged write with revisions | no new revision | none appended | targeted-tests.txt | pass |
| AC4 | Failure after starting revision insert | neither revision stored | zero revisions (app and sqlite level) | targeted-tests.txt | pass |
| All | Full gate | race tests and vet green | green | full-gate.txt | pass |

Verification: Verified. Passed 5, Failed 0, Not run 0.
