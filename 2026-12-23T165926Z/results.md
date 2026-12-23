| Criterion | Scenario | Observed | Status |
|---|---|---|---|
| contract 7.1 | tools/list advertises sections and section_ref | sections (maxItems 50) and entries.section_ref present | pass |
| AC1 | PW 8.1 creates section and entry, ref maps to new ID, one revision | slug conference-talks, entry in new section, revisions 12->13 | pass |
| AC1 | Repeating the key returns the same bytes | bytes identical=True, state unchanged=True | pass |
| PW 3.2 | Same title again gets a suffixed slug | slug conference-talks-2 | pass |
| PW 3.2 | Rename changes title and version only | outcome updated, version 2, slug conference-talks | pass |
| PW 4.2 | Equal title is unchanged | outcome unchanged, revision None | pass |
| AC2 | Stale rename (PW 8.4) plus a new section and entry | conflict on sections.expected_version: section changed since you loaded it; state unchanged=True | pass |
| AC3 | Undeclared section_ref | invalid_input on entries.section_ref: names no section created in this request; state unchanged=True | pass |
| AC3 | Duplicate ref | invalid_input on sections.ref: repeats an earlier section; state unchanged=True | pass |
| AC3 | Duplicate section_id | invalid_input on sections.section_id: repeats an earlier section; state unchanged=True | pass |
| AC3 | Item with both section_id and ref | invalid_input on sections.ref: is not allowed together with section_id; state unchanged=True | pass |
| AC3 | Item with neither section_id nor ref | invalid_input on sections.section_id: Send section_id to rename or ref to create; state unchanged=True | pass |
| AC3 | Entry with both section_id and section_ref | invalid_input on entries.section_ref: is not allowed together with section_id; state unchanged=True | pass |
| AC5 | Bad date in the second entry after a valid new section and rename | invalid_input on entries.data.startDate: must be a date written YYYY, YYYY-MM or YYYY-MM-DD; state unchanged=True | pass |
| AC4 | Fill to 50 live sections in one batch | 50 live sections, 12 entries, 16 revisions | pass |
| AC4 | Create at 50 live sections | invalid_input on sections.title: a profile holds at most 50 sections; state unchanged=True | pass |
| AC4 | Rename works at 50 live sections | outcome updated, version 3 | pass |
