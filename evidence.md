# CHIT-40 verification
Revision e2cfd8d1973a8a924970dd0d57d55a35ef92c35f. Local Git for Windows Bash, synthetic token and Docker/JQ stubs. No registry was contacted.
| Criterion | Scenario | Observed | Evidence | Status |
|---|---|---|---|---|
| Token only via stdin | Each authenticated path | Dummy token reached the login stub through stdin. Subsequent registry commands had no token environment and outputs did not contain it. | workflow-probe.log | Pass |
| End registry login before tests | Both build jobs and manifest, success and failure | Logout ran last in 17 simulated paths, including failed login, build, digest, pull, manifest create/inspect and logout. A logout failure failed the step. | workflow-probe.log | Pass |
| Keep CI credential-free | Compare CI and release workflow | CI retains read-only permissions and the locally built image. Visibility check precedes registry login in the manifest job. | workflow-probe.log | Pass |
| Reproduce original credential lifetime | Inspect baseline workflow | Three inline token expansions in Docker login commands and no logout. | baseline.log | Pass |

The probe rejected all three mutations in mutation.log. Backend race tests and vet passed. Frontend check, lint, 82 unit tests, and build passed. Docker-backed Playwright passed 89 tests with one existing skip (90 scheduled, three workers). Native Windows Playwright failed before the Docker rerun. Actionlint passed with its unsupported, pre-existing queue field excluded. The tag-only release was verified with synthetic inputs and was not triggered.
