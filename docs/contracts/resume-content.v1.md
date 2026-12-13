# resume-content.v1

* **Status:** Proposed, awaiting maintainer approval (see Approval).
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
  basics:   { name, headline, email, phone, location, links, custom, summary_variant_id?, summary?, overrides? },
  sections: [ { section_id, slug, title, entry_type, overrides?, entries: [
                { entry_id, entry_version, display_style, is_featured, overrides?, data } ] } ]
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
| `summary_variant_id` | UUID, optional | The selected variant. Absent when none was selected. |
| `summary` | string, optional | Section 2.1. Absent when there is no summary. |
| `overrides` | object, optional | Phase 10: `{ "headline"?, "summary"? }` as saved. Absent until then and when nothing is overridden. |

### 1.2 Section object

| Key | Type | Source |
| --- | --- | --- |
| `section_id` | UUID | The selected section. |
| `slug`, `entry_type` | string | The profile section's values at save time. |
| `title` | string | The profile section's title at save time, or the Phase 10 title override. |
| `overrides` | object, optional | Phase 10: `{ "title" }` as saved. |
| `entries` | array | Selected entries, in the order the save gave. |

### 1.3 Entry object

| Key | Type | Source |
| --- | --- | --- |
| `entry_id` | UUID | The selected entry. |
| `entry_version` | integer >= 1 | The profile entry's `version` at save time. A newer profile version means the entry changed after the save. |
| `display_style` | `"full"` or `"compact"` | The entry's profile default, or the Phase 10 override. |
| `is_featured` | boolean | The entry's profile default, or the Phase 10 override. |
| `overrides` | object, optional | Phase 10: `{ "display_style"?, "is_featured"?, "fields"?, "highlights"? }` as saved. |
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
* **Phase 10 overrides.** A non-empty `field_overrides` value replaces that key in `data`; an empty one removes an optional key. `save_resume` rejects an empty override of a required field (`save_resume.v1.md` section 2.3), so a required field is never empty after freezing. A `highlight_overrides` item replaces the text of the highlight with that `id`, which keeps its `id`. The inputs are also kept in `overrides`.
* Keys that are empty after freezing are left out, as in profile snapshots (`profile-snapshot.v1.md` section 2.3). Required fields are always present: profile entries are validated on save, and overrides cannot empty them.

### 2.3 What is not frozen

* Unselected sections, entries and highlights, hidden-section flags, `sort_order`, entry `updated_at` and `version` fields other than `entry_version`, and every soft-deleted row.
* `summary_variants` other than the selected one, and `basics.title` when a variant headline replaced it.
* The job description (`jd_text`), which lives on the document head only.
* The theme and template: the revision stores those in its own columns (`template_id`, `template_version`, `theme_snapshot_json`; `save_resume.v1.md` section 3).

## 3. Storage

* `document_revisions.content_json` holds the content as **RFC 8785 canonical JSON**, encoded with the same encoder as profile snapshots (`profile-snapshot.v1.md` section 2.1). Numbers inside `custom` follow `profile-snapshot.v1.md` section 2.4. Canonical bytes make previews and exports of one revision compile from identical inputs (design §14.2, Phase 11 exit).
* `document_revisions.content_schema_version` is `1`, and the content carries the same number as `content_schema_version`. The two must match; a mismatch is an `internal_error` on read.
* Revisions are never edited (`AGENTS.md`, Never). A later `content_schema_version` is read through a pure upgrade function in `internal/domain`, like profile snapshots (design §6.3).

## 4. Versioning

* Adding an optional key, such as a Phase 10 override slot already listed here, does not change `content_schema_version`.
* Renaming, retyping or removing a key, or changing a freezing rule so the same input freezes differently, needs `resume-content.v2` with an upgrade function from v1, a new contract file and maintainer approval.
* `content_schema_version` is separate from `save_resume`'s `schema_version`: the input and the stored content can change independently.

## 5. Examples

* `fixtures/resume-content.v1/create.json` is frozen from `fixtures/save_resume/create.json` against `fixtures/profile.json`. Check: the variant headline "Platform Data Engineer" replaced `basics.title`; entry `…0201` keeps only highlights `…0303` then `…0301`; entry `…0203` has no `highlights` key; the skill entry keeps its `keywords` and `is_featured: true`; the unselected education section is absent.
* `fixtures/resume-content.v1/append.json` is frozen from `fixtures/save_resume/append.json`: three highlights on `…0201`, and the education section last because the input listed it last, although its profile `sort_order` is 1.

If the member later edits highlight `…0301` or deletes entry `…0203`, both files stay valid as they are, and `get_document` keeps returning them unchanged.

## 6. Rules for implementers

* Freeze in `internal/domain` (a pure function from profile and selection to content), so tests need no database.
* Build the content from the same profile read that produced `source_profile_revision_id`.
* Validate stored content against the field definitions before writing it; a failure there is an `internal_error`, never an agent-facing validation error, because the input was already validated.
* Never log content text (design §11.3).

## Approval

Proposed together with `save_resume.v1.md` and `template-data.v1.md`. Any later change needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending | |
