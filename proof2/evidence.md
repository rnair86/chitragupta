# CHIT-56 evidence, fix round 1
Tested commit: e930939f5aafddae5a9a36f27f37e15bbb7fc30a (clean tree, base f4e015c5d7482527474e84b0293bd688c67bf883). Binary: vcs.revision e930939, vcs.modified=false (build-provenance.txt), built before any frontend build.

| Criterion | Evidence | Result |
|---|---|---|
| Live state matches vN, versions bump once where differing, one "Restored from vN" revision, documents untouched | proof-run.txt (restore, entry 2->3, basics 2->3, added entry gone); backend-gate.log (TestRestoreOnlyPutsTheProfileBack..., Recovers..., Reverses..., DataAndSortOrder...) | Verified |
| Repeat / equal-hash restore appends nothing | proof-run.txt "repeat restore appends nothing"; backend-gate.log | Verified |
| Empty target basics clears, bumps, keeps row | backend-gate.log (ClearsBasicsAndKeepsTheRow, LeavesAMissingBasicsRowAlone) | Verified |
| Stale current_revision_id: 409, nothing written | proof-run.txt (409 on field; revisions 15 -> 15, same latest ID) | Verified |
| Rollback on mid-transaction failure | backend-gate.log (RollsBackEverythingWhenAWriteFails) | Verified |
| Foreign/unknown 404, bad schema 500, stale forms 409 (basics and entry, baseline loaded after drift) | proof-run.txt; backend-gate.log | Verified |
| Non-UUIDv7 current_revision_id 400 | proof-run.txt; backend-gate.log | Verified |
| Section versions: migration 1, bumped value visible in live list | backend-gate.log (TestMigration0008...) | Verified |
| Restore reads no unneeded historical deleted entries | backend-gate.log (NeverReadsHistoricalDeletedEntries..., ProfileEntriesByIDs store test) | Verified |
| Frontend/build/e2e | frontend-gate.log (check 0 errors, lint, 103 tests, build, no generated API drift); e2e.log 133 passed, 1 skipped | Verified |
Server log: server.log. Process ran from proof2/chitragupta.exe (sha256 prefix ea759168a4be0544).
