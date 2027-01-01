# Verification Evidence: CHIT-72

## Verification Context

### Run 2027-01-01T04:52:00Z
- Revision: `71b05316d0b7b53bb25859c8d8364bd0db34d529` (dirty: `M docs/system_design.md`, SHA-256 of `git diff`: `af3ad268d70e5c010b89d988eca617003f0f72fe144d1c444f3d0d6c8f79a798`)
- Environment: local Windows 11 amd64, `go1.27.4 windows/amd64` (stdlib only, no third-party dependencies)
- Execution:
  - `go run <proof-dir>/2027-01-01T045200Z/probe.go`
  - `git status --short` and `git diff --check` in `.worktrees/CHIT-72-cover-letter-front-matter`
- Artifacts:
  - `2027-01-01T045200Z/probe.go`
  - `2027-01-01T045200Z/probe-output.log`
  - `2027-01-01T045200Z/git-check.log`

### Run 2027-01-01T04:56:00Z
- Revision: `fb9c9ce77fdcd18db59ac2bf829a763cdddb8e58` (clean)
- Environment: local Windows 11 amd64, `git diff --check origin/main..fb9c9ce77fdcd18db59ac2bf829a763cdddb8e58`
- Execution:
  - Verified updated §7.1 rationale (covering both human phone plain-text editing and MCP agent authoring ergonomics) and §16 row removal
  - `git status --short` and `git diff --check origin/main..HEAD`
- Artifacts:
  - `2027-01-01T045600Z/git-check.log`

## Authoring Ergonomics Evaluation (Probe Summary)

- **Human editing in a plain text box on a phone (DU4):** `key: value` lines inside `---` fences avoid braces, quotes, commas, `\n` escapes, and iOS smart-quote syntax breakage; multiline values (such as multi-line recipient addresses) use indented continuation lines that preserve line breaks. JSON fails immediately on iOS smart quotes (`line 3`) and raw newlines inside strings (`line 3`), and requires typing strict punctuation on a mobile keyboard.
- **MCP agent authoring:** `key: value` avoids double-escaping JSON (`\"`, `\\n`) inside MCP JSON tool string payloads; Contract 12 will explicitly document and guard against YAML-style habits (such as quoting values with colons or using `|` block scalars).

## Evidence Table

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Compare fictional JSON and `key: value` samples using Go stdlib (`encoding/json`, custom line scanner, `net/textproto.ReadMIMEHeader`), evaluate phone and MCP agent ergonomics, and record chosen format + rationale in `docs/system_design.md` §7.1 and remove §16 open item | Both JSON and `key: value` parse full fictional samples; `ReadMIMEHeader` folds multiline values and drops line numbers; `docs/system_design.md` records `key: value` with phone + MCP rationale and removes §16 row | All 19 probe assertions passed; `docs/system_design.md` updated in §7.1 (with phone + MCP agent ergonomics rationale) and §16 with clean diff and no probe files in repo | `2027-01-01T045200Z/probe-output.log` (Run 2027-01-01T04:52:00Z), `2027-01-01T045600Z/git-check.log` (Run 2027-01-01T04:56:00Z) | pass |
| AC2 | Malformed front matter (unclosed fence, missing colon, orphan continuation, unknown key, duplicate key, leading `#` line) | Chosen `key: value` parser reports exact 1-based line numbers for every malformed case | Reported exact line numbers: unclosed fence (line 1), orphan continuation (line 2), leading `#` (line 2), unknown key (line 3), missing colon (line 4), duplicate key (line 4) | `2027-01-01T045200Z/probe-output.log` (Run 2027-01-01T04:52:00Z) | pass |
| AC3 | Values containing `#`, `@`, colons (`:`), Unicode, CRLF, iOS smart quotes, and multiline addresses (including literal `---` and `:` on continuation lines) | All values survive unchanged | All `#`, `@`, colons, Unicode (`José García`), smart quotes, CRLF, and multiline values (including indented `---`) preserved verbatim; iOS smart quotes failed JSON syntax on line 3 | `2027-01-01T045200Z/probe-output.log` (Run 2027-01-01T04:52:00Z) | pass |
| Verification | Repository hygiene and whitespace check (`git status --short`, `git diff --check`) | Only `docs/system_design.md` modified; zero probe files in repo; `git diff --check` exits 0 | Clean working tree at `fb9c9ce77fdcd18db59ac2bf829a763cdddb8e58`; only `docs/system_design.md` changed vs `origin/main`; `git diff --check` exited 0 | `2027-01-01T045600Z/git-check.log` (Run 2027-01-01T04:56:00Z) | pass |

## Verification Verdict

```
Verification: Verified
Passed: 4 | Failed: 0 | Not run: 0
```
