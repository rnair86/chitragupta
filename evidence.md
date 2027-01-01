# CHIT-129 evidence

Commit `25750e6748f45e135e967f9c4d4d516c0a5d7807`, run on Windows; merged as `b58d21e93196fcf1727ac915faf36e84bfc33084` with no difference under `backend` or `docs`.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | create.json and minimal.json, LF, CRLF, CR | byte-equal canonical output, round-trip | as expected | test.log | pass |
| AC2 | 24 rejection fixtures and extra cases | invalid_input with field and line, no echoed input | as expected | test.log | pass |
| AC3 | stored version and shape errors | internal_error | as expected | test.log | pass |
| Robustness | FuzzParseCoverLetter, 180s | no panic, accepted input decodes | 19.5M executions, pass | fuzz.log | pass |
| Vet | go vet ./... | clean | exit 0 | vet.log | pass |
| Coverage, local | scripts/check-coverage.sh | all floors | domain 98.63%, total 93.08%; internal/sandbox 19.57% under 20% (Windows, untouched package) | cov.log | fail (local only) |
| CI gate, PR | GitHub Actions on PR 153 | all checks pass | 12 of 12 passed | checks.log | pass |
