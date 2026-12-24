# CHIT-91 verification

### Run 2026-12-24T00:57Z
- Revision: 56bc5bbd3f3b685174a85fc94dae04127a573867 (tests only; product code equals origin/main)
- Environment: local Windows, real server binary, fresh temporary DATA_DIR, fictional data
- Execution: `python prove.py <binary> <out-dir>`
- Artifacts: scenarios.log, server.log, mutation.log

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | One-call import on a fresh account, restore to before it | Starting profile plus one agent revision; restored profile equals the start apart from a hidden empty section | As expected; get_profile omits the section without include_hidden; repeat import gets conference-talks-2 | scenarios.log | pass |
| AC2 | Delete a section, recreate the title, restore | Original section and entry IDs and slug return; newer one hidden | As expected | scenarios.log | pass |
| AC3 | Restore to 51 live sections | Rename, reorder and entry writes work; create refused | As expected, from browser routes and MCP | scenarios.log | pass |
| AC4 | get_document before and after restore | Byte-identical | 1966 bytes both times, identical | scenarios.log | pass |

Verification: Verified (4 passed, 0 failed, 0 not run)
