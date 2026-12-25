# resume-content.v1

* **Status:** Phase 10 additions approved; the Phase 6 baseline approval is still pending (see Approval).
* **Binding source:** `docs/system_design.md` §5.3 (`document_revisions`), §6.2 (entry types), §6.3 (snapshots), §7.1 (documents and saving) and §7.2 (templates). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** `document_revisions.content_json` for `kind: "resume"`, written by `save_resume` (`save_resume.v1.md`) from Phase 6 and by the web editor from Phase 10; read by `get_document`, the document page and the template-data builder (`template-data.v1.md`).
* **Machine-readable part:** `schemas/resume-content.v1.schema.json`, generated from the entry-type field definitions (design §6.2). Examples: `fixtures/resume-content.v1/`.
* **Out of scope:** cover-letter content (`save_cover_letter.v1`, Phase 12) and the theme (`template-data.v1.md`).

A resume revision is **frozen**: it holds the resolved text of every selected item, not references that are looked up later. Editing or deleting profile entries afterwards never changes a saved revision (design §7.1). The content also keeps the source IDs and versions, so the Phase 10 editor can show what changed in the profile since the save.

## 1. Content

```text
{
  content_schema_version: 1,
  document: { title, company, role },
  basics:   { name, headline, email, phone, location, links, custom, basics_version?, summary_variant_id?, summary?, overrides?, source? },
  sections: [ { section_id, section_version?, slug, title, entry_type, overrides?, source?, entries: [
                { entry_id, entry_version, display_style, is_featured, overrides?, source?, data } ] } ]
}
```

`document` holds the document head's `title`, `company` and `role` as they stand after this save (`company` and `role` are `""` when unset). The head can change on a later append, so a template reads these frozen values, never the head (`template-data.v1.md` section 2.2). The job description is not frozen; it stays on the head only.

### 1.1 `basics`

| Key | Type | Source |
| --- | --- | --- |
| `name`, `email`, `phone` | string | Profile basics. `""` when unset. |
| `headline` | string | Section 2.1. `""` only if the profile has no `title` and the variant has no headline. |
| `location` | object | Profile basics `location`, with only the keys that have a value (`address`, `postalCode`, `city`, `region`, `countryCode`). `{}` when none. |
| `links` | array | Profile basics `links` in stored order, `[{ "label", "url" }]`. `[]` when none. |
| `custom` | object | Profile basics `custom` as stored (for example `monogram`). `{}` when empty. |
| `basics_version` | integer >= 0, optional | Phase 10: `profile_basics.version` when the contact block was frozen (`0` when no basics row existed). Absent on Phase 6 revisions. |
| `summary_variant_id` | UUID, optional | The selected variant. Absent when none was selected. |
| `summary` | string, optional | Section 2.1. Absent when there is no summary. |
| `overrides` | object, optional | Phase 10: `{ "headline"?, "summary"? }` as saved. Absent when nothing is overridden. |
| `source` | object, optional | Phase 10: pre-override resolved profile values for keys present in `overrides` (`{ "headline"?, "summary"? }`, with `""` when the profile had no value). Absent when `overrides` is absent. |

### 1.2 Section object

| Key | Type | Source |
| --- | --- | --- |
| `section_id` | UUID | The selected section. |
| `section_version` | integer >= 1, optional | Phase 10: the profile section's `version` when its title was frozen. Absent on Phase 6 revisions. |
| `slug`, `entry_type` | string | The profile section's values at save time. |
| `title` | string | The profile section's title at save time, or the Phase 10 title override. |
| `overrides` | object, optional | Phase 10: `{ "title" }` as saved. Absent when the title is not overridden. |
| `source` | object, optional | Phase 10: `{ "title" }`, the profile section's title before `overrides.title` was applied. Absent when `overrides` is absent. |
| `entries` | array | Selected entries, in the order the save gave. |

### 1.3 Entry object

| Key | Type | Source |
| --- | --- | --- |
| `entry_id` | UUID | The selected entry. |
| `entry_version` | integer >= 1 | The profile entry's `version` at save time. A newer profile version means the entry changed after the save. |
| `display_style` | `"full"` or `"compact"` | The entry's profile default, or the Phase 10 override. |
| `is_featured` | boolean | The entry's profile default, or the Phase 10 override. |
| `overrides` | object, optional | Phase 10: `{ "display_style"?, "is_featured"?, "fields"?, "highlights"? }` as saved. Absent when nothing is overridden. |
| `source` | object, optional | Phase 10: pre-override profile values for keys present in `overrides` (`{ "display_style"?, "is_featured"?, "fields"?, "highlights"? }`). For `fields`, an optional key that was absent in the profile is recorded as `""`. For `highlights`, each item is `{ "id", "text" }` holding the profile highlight text before the override. Absent when `overrides` is absent. |
| `data` | object | The frozen entry data (section 2.2). Keys follow the entry type's field definition plus `custom`; `schemas/resume-content.v1.schema.json` lists them per type. |

Sections and entries appear **in print order**, which is the order of the save input, not the profile's `sort_order`. Highlights inside `data.highlights` are in print order too.

## 2. Freezing rules

The server applies these inside the save transaction, against the member's live profile (`save_resume.v1.md` section 3).

### 2.1 Headline and summary

| Selection | `headline` | `summary` |
| --- | --- | --- |
| No `summary_variant_id` | profile `basics.title` | absent |
| A variant with a non-empty `headline` | the variant's `headline` | the variant's `summary` |
| A variant without `headline` | profile `basics.title` | the variant's `summary` |
| Phase 10 `headline_override` / `summary_override` | the override (an empty override clears it: `headline` `""`, `summary` absent) | the override |

### 2.2 Entry data

* `data` is a copy of the profile entry's stored `data` (already pruned of empty values, `rest-routes.md` section 4.3), including `custom`.
* **Highlights.** When the save sends `highlight_ids`, `data.highlights` holds exactly those highlights `{ "id", "text" }` in that order, with their current text. When it sends `[]`, the `highlights` key is absent. When it omits `highlight_ids`, `data.highlights` is the entry's highlights in profile order (absent if the entry has none).
* **Phase 10 overrides and provenance.** A non-empty `field_overrides` value replaces that key in `data`; an empty one removes an optional key. Both MCP `save_resume` and browser saves reject an empty override of a required field (`save_resume.v1.md` section 2.3), so a required field is never empty after freezing. A `highlight_overrides` item replaces the text of the highlight with that `id`, which keeps its `id`. Whenever any override is active on basics, a section or an entry, the override inputs are kept in `overrides` and the corresponding pre-override profile values are kept in `source`, so the Phase 10 editor can detect profile edits underneath overridden text without false positives from no-op version bumps.
* Keys that are empty after freezing are left out, as in profile snapshots (`profile-snapshot.v1.md` section 2.3). Required fields are always present: profile entries are validated on save, and overrides cannot empty them.

### 2.3 Browser carry-forward and whole-unit refresh (Phase 10)

MCP `save_resume` (create, append and copy) and browser create (`POST /api/v1/documents`) always resolve every selected item against the live profile. Browser append and browser copy (`rest-routes.md` section 10) instead carry frozen text forward from a stored `base_version` revision and pull live profile text only for newly added or explicitly refreshed units:

* **Refresh units:** (1) the basics contact block (`name`, `email`, `phone`, `location`, `links`, `custom`), (2) the Introduction (`summary_variant_id`, `headline`, `summary`), (3) each section's `title`, and (4) each entry (its `entry_version`, `display_style`, `is_featured`, `data` and `highlights`).
* **Application order:** for each unit, start from the base revision's pre-override values (reconstructed from `source` where overridden in the base revision, else the frozen fields; never from client-submitted text), replace them with live profile text if the unit is newly added or marked for refresh, then apply the request's overrides and record `source` from those pre-override values.
* **Reorder-only save:** when no unit is newly added or refreshed and no override changes, every carried unit's text, `source`, `overrides` and `entry_version` stay byte-identical to the base revision, even if the profile changed in the meantime.
* **Clearing an override:** removing an override (omitting it from the request) refreshes that unit from the live profile (so removing a `headline_override` restores the current profile headline, not an older carried one; sending `""` for `headline_override` or `summary_override` is still an active override that leaves the field blank). If the unit's profile source has been soft-deleted, the override may be edited to new text but cannot be removed. Deselecting an overridden highlight is not clearing its override: no live text is needed, so the entry is not refreshed and the highlight and its override are left off, whether or not the source still exists.
* **Introduction inheriting `basics.title`:** when `summary_variant_id` is absent, or the selected variant has an empty `headline`, the Introduction unit's source headline comes from `basics.title`. Refreshing the Introduction reads `basics.title` alongside the variant.
* **Deleted and moved sources:** a carried entry, section or summary variant that was soft-deleted from the profile remains valid as carried text; attempting to refresh a soft-deleted source owned by the signed-in member is rejected with 409 `conflict` (`rest-routes.md` section 10.4), while unknown or foreign profile IDs always return 404 `not_found`. A carried entry whose live profile row moved to another section of the same `entry_type` stays in its current resume section and refreshes its data and highlights in place. When an entry is refreshed, any highlight deleted from the live profile entry is dropped along with its `highlight_overrides` item (the editor warns before confirming the refresh).
* **`source_profile_revision_id`:** set to the member's latest profile revision (or `null` if they have none) only when every unit in the revision was resolved from the live profile during this save. Whenever any unit carries text from a base revision, `source_profile_revision_id` is `null`.

### 2.4 Detecting profile changes in the editor (Phase 10)

To compute the "Profile changes" list without false positives from a profile restore that bumped row versions without changing text (the one exception is under Entry below), the editor reconstructs each unit's pre-override source values (from `source` where overridden, else from the frozen fields) and compares them canonically against the live profile:

* **Contact block:** compare frozen `name`, `email`, `phone`, `location`, `links`, `custom` directly against live `profile_basics` (contact fields have no overrides).
* **Introduction:** compare un-overridden `headline` and `summary` against what the live profile resolves for `summary_variant_id` (including `basics.title` when `summary_variant_id` is absent or the variant has no headline). If `summary_variant_id` was deleted from the profile, mark the Introduction source as removed.
* **Section title:** compare un-overridden `title` against the live section's `title` (or mark removed if the section was soft-deleted).
* **Entry:** compare un-overridden `display_style`, `is_featured`, `data` fields and selected highlights (including selected highlights deleted from the live entry) against the live profile entry (or mark removed if soft-deleted).
* **Highlights not in this resume:** when the live entry's `version` differs from `entry_version`, the editor also lists the live highlights that the saved revision does not hold, described as "not in this resume" and never as newly added. A revision does not record the highlights left off it, so two limits are accepted: a new highlight cannot be told from one left off at save time, and the same highlights are listed again after every later change to the entry, even one that changed no text. While `version` equals `entry_version`, none are listed.

### 2.5 What is not frozen

* Unselected sections, entries and highlights, hidden-section flags, `sort_order`, entry `updated_at`, `version` fields other than `basics_version`, `section_version` and `entry_version`, and every soft-deleted row.
* `summary_variants` other than the selected one, and `basics.title` when a variant headline replaced it.
* The job description (`jd_text`), which lives on the document head only.
* The theme and template: the revision stores those in its own columns (`template_id`, `template_version`, `theme_overrides_json`, `theme_snapshot_json`; `save_resume.v1.md` section 3).

## 3. Storage

* `document_revisions.content_json` holds the content as **RFC 8785 canonical JSON**, encoded with the same encoder as profile snapshots (`profile-snapshot.v1.md` section 2.1). Numbers inside `custom` follow `profile-snapshot.v1.md` section 2.4. Canonical bytes make previews and exports of one revision compile from identical inputs (design §14.2, Phase 11 exit).
* `document_revisions.content_schema_version` is `1`, and the content carries the same number as `content_schema_version`. The two must match; a mismatch is an `internal_error` on read.
* Revisions are never edited (`AGENTS.md`, Never). A later `content_schema_version` is read through a pure upgrade function in `internal/domain`, like profile snapshots (design §6.3).

## 4. Versioning

* Adding an optional key, such as the Phase 10 `overrides`, `source`, `basics_version` and `section_version` fields defined here, does not change `content_schema_version`. Phase 6 revisions and fixtures remain valid under `content_schema_version: 1` with no upgrader.
* Renaming, retyping or removing a key, or changing a freezing rule so the same input freezes differently, needs `resume-content.v2` with an upgrade function from v1, a new contract file and maintainer approval.
* `content_schema_version` is separate from `save_resume`'s `schema_version`: the input and the stored content can change independently.

## 5. Examples

* `fixtures/resume-content.v1/create.json` and `append.json` are Phase 6 revisions, so they carry no `basics_version` or `section_version`. Freezing the same inputs from Phase 10 on adds those two keys (section 1) and changes nothing else.
* `fixtures/resume-content.v1/create.json` was frozen from `fixtures/save_resume/create.json` against `fixtures/profile.json`. Check: the variant headline "Platform Data Engineer" replaced `basics.title`; entry `…0201` keeps only highlights `…0303` then `…0301`; entry `…0203` has no `highlights` key; the skill entry keeps its `keywords` and `is_featured: true`; the unselected education section is absent.
* `fixtures/resume-content.v1/append.json` was frozen from `fixtures/save_resume/append.json`: three highlights on `…0201`, and the education section last because the input listed it last, although its profile `sort_order` is 1.
* `fixtures/resume-content.v1/override.json` (Phase 10) is frozen from `fixtures/save_resume/override.json`: `basics_version`, `section_version`, `overrides` and `source` are recorded alongside the overridden `headline`, section `title`, `display_style`, `position` and highlight `…0301`, while Phase 6 fixtures stay unchanged.

If the member later edits highlight `…0301` or deletes entry `…0203`, both files stay valid as they are, and `get_document` keeps returning them unchanged.

## 6. Rules for implementers

* Freeze in `internal/domain` (a pure function from profile and selection to content), so tests need no database.
* Build the content from the same profile read that produced `source_profile_revision_id`.
* Validate stored content against the field definitions before writing it, including verifying that `overrides` and `source` carry the exact same field keys (in `fields`) and highlight IDs (in `highlights`); a failure there is an `internal_error`, never an agent-facing validation error, because the input was already validated.
* Never log content text (design §11.3).

## Approval

Proposed together with `save_resume.v1.md` and `template-data.v1.md`. Any later change needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending (Phase 6 baseline) | |
| rnair86 (maintainer) | approved (Phase 10 provenance, overrides and carry-forward rules) | 2026-12-24 |
| rnair86 (maintainer) | approved (deselecting an overridden highlight needs no refresh; by merging https://github.com/rnair86/chitragupta/pull/116) | 2026-12-25 |
