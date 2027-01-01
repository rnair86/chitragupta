# template-data.v1

* **Status:** Proposed, awaiting maintainer approval (see Approval).
* **Binding source:** `docs/system_design.md` §6.2 (entry types), §7.2 (templates), §7.3 (rendering sandbox) and §11.5 (fonts). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** every resume and cover-letter template: the built-in `resume-classic` (CHIT-24) and `cover-letter-classic` (Phase 12), their compile tests (`backend/templates/builtin_test.go`), the Phase 7 renderer, Phase 11 previews and Phase 18 custom templates.
* **Machine-readable parts:** `schemas/template-data.v1.data.schema.json` (resume `data.json`, generated from the entry-type field definitions), `schemas/template-data.v1.cover-letter.data.schema.json` (Phase 12 cover-letter `data.json`) and `schemas/template-data.v1.theme.schema.json` (shared by both kinds). Fixtures: `fixtures/template-data.v1/data.json`, `theme.json`, `cover-letter-data.json` and `cover-letter-theme.json`.
* **Out of scope:** the sandbox itself (`render_document.v1`, Phase 7) and how templates are stored (design §5.3).

A template never reads the database. It receives two JSON files built by Go from one saved revision: `data.json` (what to print) and `theme.json` (how to print it). The template decides layout only.

## 1. Compile root

Each compile gets a fresh root folder (design §7.3) holding exactly:

| File | Content |
| --- | --- |
| `main.typ` | The template version's source. |
| `data.json` | Section 2. |
| `theme.json` | Section 3. |

The template reads them with `json("data.json")` and `json("theme.json")`. Nothing else is in the root, no package can be imported, and only the fonts on the font path exist (design §7.3).

## 2. `data.json`

Built from the revision's frozen content (`resume-content.v1.md`) only, never from the mutable document head, so the same revision always yields the same bytes. It is a projection with every key always present, so a template never has to test whether a key exists.

```text
{
  template_data_version: 1,
  kind: "resume",
  document: { title, company, role },
  basics:   { name, headline, email, phone, location: { address, postalCode, city, region, countryCode }, links, summary, custom },
  sections: [ { slug, title, entry_type, entries: [ { display_style, is_featured, fields, highlights, custom } ] } ]
}
```

### 2.1 Value rules

* **Strings or `null`.** Every scalar a template may print is a non-empty string or `null`. An empty or missing value is `null`, never `""` and never absent. In Typst, `null` reads as `none`.
* **Lists are arrays.** A `list` field is an array of strings, `[]` when empty. `highlights` is an array of strings, `[]` when none.
* **Order is print order.** `sections`, `entries`, `highlights`, `links` and list items appear in the order to print. Templates do not sort them, except as section 4 allows.
* **Text is data.** Every string is user or agent text. It may contain any character, including `#`, `$`, `*`, `@`, `<`, `\` and `]`.

### 2.2 Keys

| Key | Type | Built from |
| --- | --- | --- |
| `template_data_version` | `1` | Fixed. |
| `kind` | `"resume"` | The document kind. |
| `document.title` | string | The revision's frozen `document.title` (always set). |
| `document.company`, `document.role` | string or `null` | The revision's frozen `document` values. The job description is **never** included. |
| `basics.name`, `headline`, `email`, `phone` | string or `null` | Frozen `basics`. |
| `basics.location` | object | All five keys, each a string or `null`. |
| `basics.links` | array | `[{ "label", "url" }]`, `[]` when none. |
| `basics.summary` | string or `null` | Frozen `basics.summary`. |
| `basics.custom` | object | Frozen `basics.custom` as stored (for example `monogram`); `{}` when empty. |
| `sections[].slug`, `title`, `entry_type` | string | The frozen section. `entry_type` is one of the eleven types (design §6.2). |
| `entries[].display_style` | `"full"` or `"compact"` | The frozen entry. |
| `entries[].is_featured` | boolean | The frozen entry. |
| `entries[].fields` | object | **Every** key of the entry type's field definition except `highlights`: a string or `null` for `text`, `longtext`, `date`, `url` and `enum` fields, an array for `list` fields. A required field is never `null`. The schema lists the keys per type. Key order inside `fields` carries no meaning. |
| `entries[].highlights` | array of strings | The frozen highlight texts in print order. Always `[]` for types without highlights. |
| `entries[].custom` | object | The frozen entry `custom`, `{}` when empty. |

* **Dates** stay as stored: `YYYY`, `YYYY-MM` or `YYYY-MM-DD`. The template formats them and computes durations (design §6.2). A `work` entry whose `endDate` is `null` is a current role.
* **Enums** stay as their stored values (`full_time`, `coming_soon`); the template maps them to labels.
* **`longtext`** values keep their line breaks (`\n`); paragraphs are separated by a blank line.
* Template-data keys are never removed or renamed within version 1. A key may be added; templates ignore keys they do not know.

### 2.3 Cover letters (`kind: "cover_letter"`, Phase 12)

Built from one frozen cover-letter revision (`cover-letter-content.v1.md`) only, selected by `documents.kind == "cover_letter"` (an unknown `kind` or `content_schema_version` is `internal_error`). Every key is always present, with `null` for an empty scalar so cover-letter templates never test key existence:

```text
{
  template_data_version: 1,
  kind: "cover_letter",
  document: { title, company, role },
  sender:   { name, email, phone, address, monogram },
  letter:   { date, recipient_name, recipient_title, recipient_org, recipient_address,
              subject, salutation, closing, signature },
  blocks:   [ <paragraph | bullet_list | numbered_list>, ... ]
}
```

| Key | Type | Built from |
| --- | --- | --- |
| `template_data_version` | `1` | Fixed. |
| `kind` | `"cover_letter"` | The document kind. |
| `document.title` | string | The revision's frozen `document.title` (always set). |
| `document.company`, `document.role` | string or `null` | The revision's frozen `document` values (`jd_text` is **never** included). |
| `sender.name`, `email`, `phone`, `address`, `monogram` | string or `null` | `front_matter.sender_name`, `sender_email`, `sender_phone`, `sender_address` (keeps `\n` line breaks), `sender_monogram`; `null` when absent. |
| `letter.date`, `recipient_name`, `recipient_title`, `recipient_org`, `recipient_address`, `subject`, `salutation`, `closing` | string or `null` | Matching `front_matter` keys (`recipient_address` keeps `\n` line breaks); `null` when absent. |
| `letter.signature` | string or `null` | `front_matter.signature` when present, else `front_matter.sender_name` when present, else `null`. |
| `blocks` | array | The revision's parsed `blocks` in order (`paragraph`, `bullet_list`, `numbered_list`, with `text`, `bold`, `italic`, `link` inline nodes; `cover-letter-content.v1.md` section 3). Raw `markdown` is **never** passed to the template. |

Cover-letter templates share the exact same `theme.json` schema (`theme_version: 1`, section 3). Built-in `cover-letter-classic` sets `layout.company_grouping: false` in its default `theme.json` and ignores `layout.company_grouping` when rendering.

### 2.4 Rules for cover-letter templates (Phase 12)

1. **Print every inline node as data.** Render `text` with `#text(node.text)`, `bold` with `#strong[...]`, `italic` with `#emph[...]` and `link` with `#link(node.url)[...]` (recursing over `children` or `label`). Never pass text or URLs to `eval` or Typst markup parsing; `#`, `@`, `$`, `*`, `\` and `<` in `text`, `sender` and `letter` must print literally.
2. **Handle `null` fields cleanly.** Any `sender` or `letter` field may be `null` (for example a minimal letter with no front matter); omit empty header, recipient, subject, salutation or closing blocks without leaving stray punctuation or blank boxes.
3. **Preserve multiline addresses.** Split `sender.address` and `letter.recipient_address` on `\n` and print each line as plain text separated by line breaks.

## 3. `theme.json`

The complete theme of the revision: the template version's default theme merged with the document's theme overrides. It is stored on each revision (`document_revisions.theme_snapshot_json`) and written to the compile root unchanged.

### 3.1 Keys

| Key | Type | Rules |
| --- | --- | --- |
| `theme_version` | `1` | Fixed. |
| `page.paper` | `"us-letter"` or `"a4"` | Typst paper names. |
| `page.margins_mm.top`, `right`, `bottom`, `left` | number | 5 to 40 millimetres. |
| `fonts.body`, `fonts.heading` | string | A font family on the font path (section 3.2). |
| `fonts.size_pt` | number | Body text size, 8 to 14 points. |
| `colors.text`, `colors.accent` | string | Lowercase `#rrggbb`. |
| `layout.company_grouping` | boolean | Group consecutive roles at the same company under one heading (design §1, "Company grouping"). |

Every key is always present. These are the theme controls of Phase 11 (font, accent, margins, company grouping) plus paper and text size.

### 3.2 Fonts

* The bundled fonts (`build/fonts.lock`) provide five families: `Inter`, `IBM Plex Serif`, `Lato`, `Source Sans 3` and `Source Serif 4`.
* **Phases 6 to 10:** a family name must be one of those five, exactly. The server checks the built-in default themes against this fixed list (a Go constant kept beside `build/fonts.lock`) at startup sync. It reads no font files and runs no Typst, so the check works even where the fonts have not been fetched.
* **From Phase 11** the available font list is discovered at startup from the fonts actually on the font path (`BUNDLED_FONTS_DIR` plus optional `CUSTOM_FONTS_DIR`, default `/fonts`) via `typst fonts --ignore-system-fonts --font-path ...` through `sandbox-exec`, and cached alongside `font_fingerprint` (which hashes both directories when `CUSTOM_FONTS_DIR` is present). If `CUSTOM_FONTS_DIR` does not exist or has no font files, the server starts normally with bundled fonts only. `GET /api/v1/fonts` exposes the sorted list (`bundled` or `custom`; if a custom font shares a family name with a bundled font, the family appears once as `bundled`).
* **Missing font refusal (Phase 11):** before any save (browser create/copy/append or MCP `save_resume` / Phase 12 `save_cover_letter`, after idempotency replay) and before any compile (preview or uncached PDF export), the server checks both `fonts.body` and `fonts.heading` of the **merged or frozen theme** against the discovered font list — catching both newly supplied overrides and inherited or previously saved custom fonts removed from `CUSTOM_FONTS_DIR`. On saves and previews, a missing font returns `invalid_input` (REST 400) on `theme_overrides.fonts.body`/`heading` (or `theme.fonts.body`/`heading` when inherited), naming the missing font (`font family "<name>" is not available`). On an uncached PDF export (`render_document` or REST export), a missing font fails before invoking Typst (so a wrong-font PDF is never stored) with `render_failed` (`details: [{ "category": "missing_font", "message": "font family \"<name>\" is not available" }]`; `render_document.v1.md` section 6). Stored PDF artifacts from earlier exports continue to be served unchanged.
* A template must not name any other font in its source.

### 3.3 Defaults and overrides

* Each template version ships a complete default `theme.json` (`template_versions.default_theme_json`). A built-in whose default theme is not valid against `schemas/template-data.v1.theme.schema.json` fails the startup sync.
* Document theme overrides (`documents.theme_overrides_json` and `document_revisions.theme_overrides_json`; set from Phase 11) are a partial theme: the same keys, each optional, without `theme_version` (`$defs.partial_theme` in the schema).
* **Whole-object replacement (Phase 11):** across browser saves, preview and MCP `save_resume` / Phase 12 `save_cover_letter`, `theme_overrides` replaces the entire overrides object rather than deep-merging onto prior overrides. Supplying `{}` clears all overrides back to template defaults; omitting `theme_overrides` keeps the current or base overrides (or `{}` on create).
* **Merge:** start from the template version's default theme; for each key in the overrides, an object merges key by key and any other value replaces the default. Only keys that exist in the default may be overridden. The result must be valid against the full theme schema and available font list.
* The merged theme is frozen on the revision when it is saved (`document_revisions.theme_snapshot_json`). A later change to the template's default theme or to the document's overrides never changes a saved revision. `POST /api/v1/documents/preview` applies the exact same merge and validation rules without writing to storage.

## 4. Rules for templates

1. **Print text as data.** Insert strings as plain text (for example `#text(value)` or `#value` where `value` is a string). Never pass data to `eval`, never build markup or code from it, and never use it as a file path. A highlight containing `#import` or `$x$` prints those characters literally.
2. **Read only the three root files** and only the fonts on the font path. No `read` or `image` of other paths and no `@preview` or other package imports (they fail in the sandbox).
3. **Handle every value.** Any `fields` value may be `null` except the type's required fields, and any list may be empty. A section may have no entries: the template still prints its heading, because the save selected it (`save_resume.v1.md` section 2.3).
4. **Handle every entry type.** A template prints all eleven types (design §6.2). A type it has no special layout for is printed generically: the type's first required field in the design §6.2 table (for `work`, `name`) as the heading, then the other non-null fields and the highlights. A template looks fields up by name and never relies on key order.
5. **`display_style: "compact"`** prints the entry on one line (for work: position, company and dates) without summary or highlights (design §1, "Compact role").
6. **`is_featured`.** In a `skill` section, a template may print featured entries first and keep print order within each group (design §1, "Featured skills"). It does not reorder anything else.
7. **`layout.company_grouping`.** When `true`, consecutive `work` entries with the same `fields.name` share one company heading.
8. **Use the theme.** Page size, margins, fonts, text size and colors come from `theme.json`, not from constants in the template.
9. **Ignore unknown keys** in both files, so adding a key never breaks a template.

## 5. Fixture

`fixtures/template-data.v1/data.json` and `theme.json` are the contract fixture: `data.json` is built from revision 2 of document `…0801` (`fixtures/resume-content.v1/append.json`), and `theme.json` is the proposed default theme of `resume-classic`.

* CHIT-24's `backend/templates/builtin_test.go` compiles the built-in template against these two files, so a template that cannot read the contract fails in Phase 6.
* The fixture covers: a current role (`endDate: null`) and an ended role, a role with no highlights, null location keys, a featured skill group with `keywords`, an education entry with null `score` and empty `courses`, a section listed out of profile order, and `basics.custom.monogram`.
* Both files must stay valid against their schemas; the Phase 6 template test may add more fixtures (for example one entry of every type) beside them.
* **Phase 12 cover-letter fixtures:** `fixtures/template-data.v1/cover-letter-data.json` (projected from `fixtures/cover-letter-content.v1/create.json`) and `fixtures/template-data.v1/cover-letter-theme.json` (default theme of `cover-letter-classic`) must stay valid against `schemas/template-data.v1.cover-letter.data.schema.json` and `schemas/template-data.v1.theme.schema.json`. The Phase 12 `builtin_test.go` compiles `cover-letter-classic` against them and verifies literal `#`, `@`, colons and Unicode output.

## 6. Versioning

* `template_data_version` and `theme_version` are each `1`. Adding a key keeps the version (templates ignore unknown keys, rule 9).
* Removing, renaming or retyping a key, or changing a value rule (for example sending `""` instead of `null`), needs version 2 of the file concerned, a new contract file and maintainer approval. Templates declare nothing; the server always sends the current version, so a version 2 also needs every built-in updated in the same change.

## Approval

Proposed together with `save_resume.v1.md` and `resume-content.v1.md`. Any later change needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-71 contract PR (Phase 11 custom font discovery, missing-font refusal across save/preview/export and whole-object override rules) | |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR (Phase 12 `kind: "cover_letter"` template data and fixtures) | |
