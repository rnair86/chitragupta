# Proof of Verification: CHIT-63

### Run 2026-12-18T02:36:00Z
- Revision: `a10389de820db2f1e3b46679147064ddd829a796` (clean)
- Environment:
  - CI: GitHub Actions `ubuntu-24.04` (`image (amd64)` job, `E2E_IMAGE=chitragupta:ci`, `E2E_BASE_URL=http://chitragupta.test:8090`)
  - Local: Windows 11, Node 26, Go 1.27 (`E2E_BASE_URL=http://chitragupta.test:8090`, no `E2E_IMAGE`)
- Execution:
  - Before-fix evidence: inspected PR #67 `image (amd64)` job `154806506176` (`813862d`) and captured `ip -ts monitor link addr route` during bridge-networked `E2E_IMAGE` runs (`50205410533`, job `154836574053`).
  - After-fix `ip monitor` check: captured `ip -ts monitor link addr route` during host-networked `E2E_IMAGE` runs (`50207028957`, job `154841943072`).
  - After-fix CI verification: 5 consecutive `image (amd64)` runs on `a10389de820db2f1e3b46679147064ddd829a796` (run `50207557442`, jobs `154843713003`, `154845963944`, `154847894842`, `154849648055`, `154852007908`).
  - Local `frontend/` verification: `pnpm check`, `pnpm lint`, `pnpm test`, and `pnpm test:e2e --workers=2` with `BUNDLED_FONTS_DIR` set.
- Artifacts:
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\b4ddd6832bc545f610ab77f0d7f4c9a9\brain\647ad105-ecf6-484e-bb6d-a492bc8adb77\scratch\proof\CHIT-63\before-pr67-err-network-changed.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\b4ddd6832bc545f610ab77f0d7f4c9a9\brain\647ad105-ecf6-484e-bb6d-a492bc8adb77\scratch\proof\CHIT-63\before-ip-monitor-bridge.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\b4ddd6832bc545f610ab77f0d7f4c9a9\brain\647ad105-ecf6-484e-bb6d-a492bc8adb77\scratch\proof\CHIT-63\after-ip-monitor-host.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\b4ddd6832bc545f610ab77f0d7f4c9a9\brain\647ad105-ecf6-484e-bb6d-a492bc8adb77\scratch\proof\CHIT-63\after-ci-5-runs.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\b4ddd6832bc545f610ab77f0d7f4c9a9\brain\647ad105-ecf6-484e-bb6d-a492bc8adb77\scratch\proof\CHIT-63\local-e2e.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| Root cause & before-fix | Bridge-networked `E2E_IMAGE` on Linux CI | Reproduces `ERR_NETWORK_CHANGED` and shows `veth`/`docker0` netlink events during test run | Job `154806506176` failed `documents.spec.ts:41` with `net::ERR_NETWORK_CHANGED`; `ip -ts monitor` in `154836574053` recorded `veth*` IPv6 DAD (`RTM_NEWADDR`) ~2s after container start and `RTM_NEWLINK` ~15s after start | `before-pr67-err-network-changed.log`, `before-ip-monitor-bridge.log` | pass |
| Network stability | Host-networked `E2E_IMAGE` on Linux CI (`--network host` + `LISTEN_ADDR=127.0.0.1:8090`) | Zero `ip monitor` interface/address/route events during e2e run | `ip -ts monitor link addr route` produced 0 lines across 2 consecutive Chromium e2e runs | `after-ip-monitor-host.log` | pass |
| AC1 | 5 consecutive `image (amd64)` CI runs | 0 flaky tests and 0 `ERR_NETWORK_CHANGED` across all 5 runs | All 5 runs passed (`89 passed, 1 skipped` each; 0 flaky, 0 `ERR_NETWORK_CHANGED`): `154843713003` (2.7m), `154845963944` (2.0m), `154847894842` (1.8m), `154849648055` (2.6m), `154852007908` (1.7m) | `after-ci-5-runs.log` | pass |
| AC2 | Browser guard still fails on real console errors | `attachBrowserGuards` in `frontend/e2e/helpers.ts` unchanged and fails on unexpected `console.error` | `git diff origin/main -- frontend/e2e/helpers.ts` is empty; `type === 'error'` still fails `expect(consoleIssues).toEqual([])` | `git diff origin/main` | pass |
| AC3 | Local run without `E2E_IMAGE` | `pnpm check && pnpm lint && pnpm test && pnpm test:e2e` behaves as before | `pnpm check` (0 errors), `pnpm lint` (clean), `pnpm test` (88/88 passed), `pnpm test:e2e --workers=2` with `BUNDLED_FONTS_DIR` (89 passed, 1 skipped) | `local-e2e.log` | pass |

## Verification Verdict

Verification: Verified
Passed: 5 | Failed: 0 | Not run: 0
