# CHIT-56 evidence, fix round 2
Final commit: 2b691f1b1605c800cc14f82c1b75c1708f941753 (clean tree; base f4e015c5d7482527474e84b0293bd688c67bf883). Only change since e930939: backend/internal/adapters/sqlite/profile_test.go (+100 lines, test-only; `git diff e930939 HEAD --name-only | grep -v _test.go` is empty).

| Check | Status | Where |
|---|---|---|
| go vet ./..., go test -race ./... (all packages), new test with -v | RERUN at 2b691f1 | backend-gate.log |
| Boundary mutations M1-M4 detected by the new test | RERUN at 2b691f1 | mutation-check.txt |
| floor-guard | RERUN at 2b691f1: clean | this report |
| Live API proof (restore, refusals, stale forms, 15 -> 15 revisions) | REUSED from e930939; the proof binary has vcs.revision e930939, vcs.modified=false, and no non-test file differs at 2b691f1 | ../proof2/proof-run.txt, build-provenance.txt |
| pnpm check/lint/test/build, gen:api drift, e2e (133 passed, 1 skipped) | REUSED from e930939; no frontend or non-test backend file differs at 2b691f1 | ../proof2/frontend-gate.log, e2e.log |
