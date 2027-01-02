# Verification Evidence: CHIT-130

## Verification Context

### Run 2027-01-02T00:50:00Z
- Revision: `17540d4b3d386c83214d0a879d3e30f9672e7678` (clean)
- Environment: local Windows (`go1.27`), built `chitragupta.exe` listening on `http://127.0.0.1:18130` with isolated temp SQLite DB seeded via `chitragupta seed --force-dev` and three real API tokens (`read`, `documents:write`, `profile:write`).
- Execution:
  - `go test -race ./internal/transport/mcp` (passed after Stage 2 CR1 fix)
  - `go vet ./...` (passed)
  - `pwsh -NoProfile -File run-proof.ps1` (live HTTP `POST /mcp` calls against compiled `chitragupta.exe`)
- Artifacts:
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\3f4fb72a70a872b205ed7969a3e20ec8\brain\843f57c1-1b28-464b-b60d-cad206de48b4\scratch\proof\CHIT-130\2027-01-02T003700Z\prompts-list-scopes.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\3f4fb72a70a872b205ed7969a3e20ec8\brain\843f57c1-1b28-464b-b60d-cad206de48b4\scratch\proof\CHIT-130\2027-01-02T003700Z\prompts-get-scope-refusal.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\3f4fb72a70a872b205ed7969a3e20ec8\brain\843f57c1-1b28-464b-b60d-cad206de48b4\scratch\proof\CHIT-130\2027-01-02T003700Z\prompts-get-validation-and-nonces.log`
  - `C:\Users\rohit\AppData\Roaming\orca\agy-sessions\3f4fb72a70a872b205ed7969a3e20ec8\brain\843f57c1-1b28-464b-b60d-cad206de48b4\scratch\proof\CHIT-130\2027-01-02T003700Z\server-logs.log`

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | `prompts/list` with `read`, `documents:write`, and `profile:write` tokens | `read` sees `[]`; `documents:write` sees `tailor_resume_for_jd`, `write_cover_letter`; `profile:write` sees `improve_profile` | Exact scope-filtered prompt lists returned over HTTP `/mcp` | 2027-01-02T003700Z/prompts-list-scopes.log (Run 2027-01-02T00:50:00Z) | pass |
| AC2 | `prompts/get` scope refusal (`read` -> `write_cover_letter` without `job_description`; `documents:write` -> `improve_profile`) | JSON-RPC `-32003` with `data.error.code == "forbidden"` before validation | Both calls returned `-32003` with exact `forbidden` envelope | 2027-01-02T003700Z/prompts-get-scope-refusal.log (Run 2027-01-02T00:50:00Z) | pass |
| AC3a | `prompts/get` invalid arguments (missing `job_description`, whitespace-only `job_description`, invalid UUID `base_document_id`) and unknown prompt | Invalid args return JSON-RPC `-32602` with `data.error.code == "invalid_input"` + `details`; unknown prompt falls through to SDK `-32602` | Exact `-32602` `data.error` envelopes returned for all invalid args; unknown prompt returned SDK `-32602` | 2027-01-02T003700Z/prompts-get-validation-and-nonces.log (Run 2027-01-02T00:50:00Z) | pass |
| AC3b | Valid `prompts/get` for all 3 prompts, delimiter-breakout payload in `job_description`, fresh per-request nonces | §4.1–§4.3 workflow instructions with distinct 16-hex `crypto/rand` nonces enclosing breakout payload | Distinct 16-hex nonces wrapped all user-supplied args including breakout payload | 2027-01-02T003700Z/prompts-get-validation-and-nonces.log (Run 2027-01-02T00:50:00Z) | pass |
| AC3c | Server JSON log redaction and unknown prompt logging | Zero argument text or tokens in logs; unknown prompt logged as `"(unknown)"`; registered prompts logged with `request_id`, `user_id`, `api_token_id`, `outcome`, `duration` | All assertions passed; zero leaks; `"prompt":"(unknown)"` and structured `protocol_error:forbidden`/`invalid_input` logged | 2027-01-02T003700Z/server-logs.log (Run 2027-01-02T00:50:00Z) | pass |

## Verification Verdict

Verification: Verified
Passed: 5 | Failed: 0 | Not run: 0
