# CHIT-79 evidence

Verification: Verified. 22 live scenarios passed, 0 failed, 0 not run.

### Run 2026-12-22T184705Z
- Revision: `ea1a5f2` (clean)
- Environment: local Windows 11, go1.27.4, loopback server, fresh temp data dir with the fictional seed profile
- Execution: `go build ./cmd/chitragupta`, live MCP calls; `CHITRAGUPTA_REQUIRE_TYPST=1 go test -race -count=1 ./...` and `go vet ./...` passed
- Artifacts: `2026-12-22T184705Z/mcp-transcript.log`, `2026-12-22T184705Z/server.log`, `2026-12-22T184705Z/go-test-race.log`

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | text update | ["A", "new text", "C"] | ["A", "new text", "C"] | pass |
| AC1 | partial list and new | ["A", "B", "C", "D"] | ["A", "B", "C", "D"] | pass |
| AC1 | full reorder | ["C", "A", "B"] | ["C", "A", "B"] | pass |
| AC1 | survivors and new | ["C", "D", "A"] | ["C", "D", "A"] | pass |
| AC1 | removal only | ["A", "C"] | ["A", "C"] | pass |
| AC2 | omitted summary is cleared | false | false | pass |
| AC2 | omitted display_style is kept | true | true | pass |
| AC2 | is_featured on work | "invalid_input" | "invalid_input" | pass |
| AC3 | unknown highlight id | "not_found" | "not_found" | pass |
| AC3 | repeated highlight id | "invalid_input" | "invalid_input" | pass |
| AC3 | id both sent and removed | "invalid_input" | "invalid_input" | pass |
| AC3 | 101 merged highlights | ["invalid_input", "data.highlights"] | ["invalid_input", "data.highlights"] | pass |
| AC3 | 101 unknown ids give one detail | ["invalid_input", ["data.highlights"]] | ["invalid_input", ["data.highlights"]] | pass |
| AC3 | compact highlight id refused | ["invalid_input", ["A"]] | ["invalid_input", ["A"]] | pass |
| AC3 | create reports the missing section first | ["not_found", "section_id"] | ["not_found", "section_id"] | pass |
| AC4 | stale expected_version | "conflict" | "conflict" | pass |
| AC4 | nothing written | {"id": "01a29f14-229f-7a77-a8bc-47a6ab25c25a", "data": {"highlights": [{"id": "01a29f14-229f-7a76-8042-1736bbac7a78", "text": "A"}], "name": "Example Robotics", "position": "Data Engineer", "startDate": "2022-03"}, "display_style": "compact", "is_featured": false, "sort_order": 6, "version": 3, "updated_at": "2026-12-22T18:47:06Z"} | {"id": "01a29f14-229f-7a77-a8bc-47a6ab25c25a", "data": {"highlights": [{"id": "01a29f14-229f-7a76-8042-1736bbac7a78", "text": "A"}], "name": "Example Robotics", "position": "Data Engineer", "startDate": "2022-03"}, "display_style": "compact", "is_featured": false, "sort_order": 6, "version": 3, "updated_at": "2026-12-22T18:47:06Z"} | pass |
| AC5 | equal update | [3, "unchanged", null] | [3, "unchanged", null] | pass |
| AC6 | is_featured only | [2, "updated", true] | [2, "updated", true] | pass |
| AC6 | display_style only | [4, "updated", true] | [4, "updated", true] | pass |
| AC6 | is_featured persisted across restart | true | true | pass |
| AC6 | display_style persisted across restart | true | true | pass |

The server log contains none of the profile text or the API token used.
