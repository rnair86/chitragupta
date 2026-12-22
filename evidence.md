### Run 2026-12-22T16:45Z
- Revision: 8c26772 plus the uncommitted CHIT-74 change (committed unchanged afterwards)
- Environment: local, Windows, go 1.27.4, built binary on 127.0.0.1:8097, fictional seed profile
- Execution: bash run1/live.sh; go test -race ./... ; go vet ./...
- Artifacts: run1/live-output.log, run1/server.log

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Import token creates a work entry | version 1, next sort_order, default flags, highlight IDs in order | version 1, sort_order 1, full/false, 2 IDs | run1/live-output.log; TestAddProfileEntryCreates (sent flags) | pass |
| AC2 | History after the write | agent with token name; Starting profile first | live: agent "Profile import"; fresh member covered by test | run1/live-output.log; TestAddProfileEntryRecordsAnAgentRevision | pass |
| AC3 | Tailoring token lists and calls | tool absent, forbidden | as expected; read-only covered by test | run1/live-output.log; TestAddProfileEntryNeedsProfileWrite | pass |
| AC4 | Token revoked after authentication | forbidden, nothing written | as expected | TestAddProfileEntryRechecksTheTokenInTheWrite | pass |
| AC5 | Bad section, fields, rate | not_found, invalid_input, unsupported_field, rate_limited | as expected | run1/live-output.log (not_found); TestAddProfileEntryRejectsAndWritesNothing; TestAddProfileEntrySharesTheWriteRate | pass |

Verdict: Verified.

### Run 2026-12-22T17:00Z
- Revision: 62935725c5cdbacc8b65522a112137a23b35bc7b (clean)
- Environment: local, Windows, go 1.27.4, built binary on 127.0.0.1:8097, fictional seed profile
- Execution: the run 1 script plus three highlight id calls; go test -race ./... ; go vet ./...
- Artifacts: run2/live-output.log
- AC1 to AC3 and AC5 reran with the same results. AC4 is covered by the race suite at this revision.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| PW 3.4 | Create with highlight id null, "" or blank | invalid_input on data.highlights[i].id | as expected for all three | run2/live-output.log; TestAddProfileEntryRejectsAndWritesNothing | pass |
| PW 3.4 | Browser create with a blank highlight id | new ID assigned, unchanged | as expected | TestBrowserCreateTreatsABlankHighlightIDAsNew | pass |

Verdict: Verified.

### Run 2026-12-22T17:30Z
- Revision: c1015e02a0b44e7d1899075d952dfbc35cc4aec8 (clean)
- Environment: local, Windows, go 1.27.4, built binary on 127.0.0.1:8097, fictional seed profile
- Execution: the run 2 script; go test -race ./... ; go vet ./...
- Artifacts: run3/live-output.log (matches run 2 except generated IDs; every live row above reran)
- Statement coverage: app/profile_write.go 97.2% (70/72), domain/profile_write.go 100% (39/39)

Verdict: Verified.
