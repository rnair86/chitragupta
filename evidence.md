### Run 2026-12-25T03:36:10Z
- Revision: `c671f7cc5d2e1db91a557f6327c4ec941a4c970f` (clean: 0 changes)
- Environment: local, Windows, throwaway DATA_DIR with the fictional seed profile, http://127.0.0.1:8177, go1.27.4
- Execution: `python live.py <repo> <run-dir>`; `go test -v ./internal/domain -run 'OverrideFixture|MatchesTheContractFixtures'`
- Artifacts: 2026-12-25T033610Z/results.md, transcript.json, server.log, fixture-match.log

| Criterion | Scenario | Status | Observed |
|---|---|---|---|
| AC1 | headline, summary and section title are frozen as overridden | pass | 'Overridden Headline' / 'Overridden summary.' / 'Overridden Section' |
| AC1 | source holds the pre-override profile values | pass | {"basics": {"headline": "Software Engineer", "summary": ""}, "section": {"title": "Work"}, "entry": {"display_style": "full", "fields": {"location": "", "position": "Software Engineer"}, "highlights": [{"id": "01a2ab45-4ad9-7f4f-b092-86808d5c1df3", "text": "Built reliable data tools."}]}, "skill": {"is_featured": false}} |
| AC1 | entry data carries the overrides, order and optional removal | pass | [{"id": "01a2ab45-4ad9-7f4f-b092-86808d5c1df3", "text": "Overridden highlight."}] |
| edge | empty field override removes an optional field and keeps its source | pass | {"institution": "Fictional State University"} |
| AC1 | source versions match the profile rows | pass | basics_version=1 section_version=1 entry_version=1 |
| edge | empty headline and summary overrides blank the values | pass | {"headline": "", "summary": null, "overrides": {"headline": "", "summary": ""}, "source": {"headline": "Software Engineer", "summary": ""}} |
| AC2 | display_style on a skill entry | pass | invalid_input content.sections[0].entries[0].display_style: is not allowed for this entry type |
| AC2 | is_featured on a work entry | pass | invalid_input content.sections[0].entries[0].is_featured: is not allowed for this entry type |
| AC2 | empty value on a required field | pass | invalid_input content.sections[0].entries[0].field_overrides.position: is required |
| AC2 | highlight override outside the selection | pass | invalid_input content.sections[0].entries[0].highlight_overrides[0].id: must be a selected highlight of this entry |
| AC3 | theme_overrides | pass | unsupported_field theme_overrides: This field is not supported yet |
| AC4 | duplicate highlight_overrides id | pass | invalid_input content.sections[0].entries[0].highlight_overrides[1].id: repeats an earlier ID |
| AC4 | duplicate id is reported before the target lookup | pass | invalid_input content.sections[0].entries[0].highlight_overrides[1].id: repeats an earlier ID |
| edge | saving overrides leaves the profile unchanged | pass | get_profile is identical before and after |
| docs | advertised schema no longer says Phase 10 is rejected | pass | no 'Phase 10' text; theme_overrides still marked Phase 11 |
| AC1 | override fixture freezes byte-identically (fixture-match.log) | pass | TestFreezeResumeMatchesTheOverrideFixtureByteForByte |

Verdict: Verified. Passed 16, failed 0, not run 0.
