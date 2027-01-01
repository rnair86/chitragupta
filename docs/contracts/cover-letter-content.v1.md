# cover-letter-content.v1

* **Status:** Proposed, awaiting maintainer approval (see Approval).
* **Binding source:** `docs/system_design.md` §4 (core rules), §5.3 (`document_revisions`), §7.1 (documents and saving) and §7.2 (templates). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** `document_revisions.content_json` for `kind: "cover_letter"`, written by MCP `save_cover_letter` (`save_cover_letter.v1.md`) and browser cover-letter saves (`rest-routes.md` section 12); read by `get_document`, the document page, preview (`POST /api/v1/documents/preview`) and the template-data builder (`template-data.v1.md`).
* **Machine-readable part:** `schemas/cover-letter-content.v1.schema.json`. Examples: `fixtures/cover-letter-content.v1/`.
* **Out of scope:** resume content (`resume-content.v1.md`), theme snapshots (`template-data.v1.md` section 3), MCP tool and prompt envelopes (`save_cover_letter.v1.md`) and custom cover-letter templates (Phase 18).

A cover-letter revision is **self-contained and frozen**. It stores the normalized Markdown source alongside the parsed front matter and parsed body blocks, plus the frozen `document` metadata (`title`, `company`, `role`). Sender contact details are pre-populated into front matter from the Master Profile (without links) when a new letter is started, and edited per letter without binding to live profile rows; `source_profile_revision_id` is always `null`. Editing the Master Profile afterwards never changes a saved cover letter.

## 1. Stored content

```text
{
  content_schema_version: 1,
  document:     { title, company, role },
  markdown:     "...",
  front_matter: { sender_name?, sender_email?, sender_phone?, sender_address?, sender_monogram?,
                  date?, recipient_name?, recipient_title?, recipient_org?, recipient_address?,
                  subject?, salutation?, closing?, signature? },
  blocks:       [ <paragraph | bullet_list | numbered_list>, ... ]
}
```

| Key | Type | Rule |
| --- | --- | --- |
| `content_schema_version` | `1` | Fixed. Must match `document_revisions.content_schema_version` (section 5). |
| `document` | object | Frozen `{ "title", "company", "role" }` as of this save (`company` and `role` are `""` when unset). `jd_text` is never frozen; it lives on the document head only. Used for PDF download filenames and document restore, matching `resume-content.v1.md` section 1. |
| `markdown` | string | Normalized source Markdown (`\r\n` and lone `\r` converted to `\n`, UTF-8, at most 65,536 bytes). Preserves line breaks as authored so line numbers stay aligned with the editor. |
| `front_matter` | object | Parsed fields from the optional `---` block (section 2). Keys that are absent or empty after trimming are omitted (`{}` when there is no front matter or no non-empty key). |
| `blocks` | array | Non-empty ordered list of parsed body blocks (section 3), at most 100 blocks. |

## 2. Front-matter format (`key: value` lines)

Settled by the Phase 12 probe (CHIT-72, design §7.1). Parsed in `internal/domain` using only the Go standard library (no YAML library, and not `net/textproto.ReadMIMEHeader`).

### 2.1 Delimiters and line numbering

* Line numbers are **1-based** against `markdown` after line-ending normalization (`\r\n` and `\r` -> `\n`), before any trimming of leading blank lines, so every reported line matches the line the user or agent sees.
* Front matter is **optional**. A `---` block starts **only** when line 1 equals `---` (exact three hyphens, no leading or trailing spaces). If line 1 is anything else, `front_matter` is `{}` and body parsing starts on line 1.
* The block closes at the first subsequent line equal to `---` (exact three hyphens, unindented). Body parsing starts on the next line.
* If line 1 is `---` and no closing `---` line exists before EOF, reject with `invalid_input`: `line 1: front matter block opened with '---' is not closed`.
* An empty front-matter block (only blank lines between opening and closing `---`) is valid and yields `front_matter: {}`.

### 2.2 Syntax rules inside `---` ... `---`

* **Blank lines** (empty or spaces/tabs only) are ignored between keys and inside multiline continuations (trailing blank lines are not added to values).
* **Key lines** (lines not starting with space or tab):
  * Split on the **first `:`** (`strings.Cut`). Missing `:` -> `line N: expected 'key: value'`.
  * Key name is trimmed of spaces/tabs on both sides; empty key -> `line N: empty field name before ':'`.
  * Key name must match `^[a-z0-9_]+$`; otherwise reject with a static message that echoes no input: `line N: invalid front matter field name`.
  * If a syntactically valid key is not one of the 14 allowed keys in section 2.3, reject with a static message echoing no input: `line N: unknown front matter field`.
  * Duplicate keys -> `line N: duplicate front matter field '<key>'`.
  * Value after the first `:` is trimmed of leading and trailing spaces/tabs.
* **Literal text:** `#`, `@`, additional colons (`:`), quotes (`"`, `'`, `“`, `”`), backslashes and Unicode survive unchanged. There are no `#` comments, no escape sequences and no quote unwrapping. A line starting with `#` inside front matter has no valid key and fails on that line (`expected 'key: value'` or `invalid front matter field name`).
* **YAML block-scalar guard:** if the trimmed inline value on a key line is a bare YAML block-scalar indicator (`|`, `>`, `|-`, `|+`, `>-`, `>+`), reject with `invalid_input`: `line N: remove YAML block marker from '<key>' (use indented continuation lines for address fields)`. (Quotes are kept literal; MCP tool and prompt descriptions instruct agents not to wrap values in YAML quotes.)
* **Multiline continuation lines** (lines starting with one or more spaces or tabs):
  * Allowed only after a multiline-capable key (`sender_address`, `recipient_address`).
  * Indented line before any key -> `line N: indented continuation line without a preceding key`.
  * Indented line after a single-line key -> `line N: '<key>' does not allow multiple lines`.
  * Leading spaces/tabs and trailing spaces/tabs on each continuation line are stripped, and lines join with `\n`. Because continuation lines are indented, a continuation line containing `---` or `:` never closes the fence or starts a new key.
  * If a multiline key has an empty inline value after `:` followed by indented continuation lines, its value starts with the first continuation line (no leading `\n`). If it has both an inline value and continuation lines, they join with `\n`.

### 2.3 Allowed front-matter keys

Every key is optional. Empty values (for example `recipient_title:` with no continuation lines) are omitted from `front_matter`.

| Key | Multiline | Limits and rules |
| --- | --- | --- |
| `sender_name` | no | Single line, trimmed, max 200 chars. Pre-populated from profile `basics.name`. |
| `sender_email` | no | Single line, trimmed, max 254 chars, no whitespace or control characters, containing exactly one `@` with non-empty text on both sides. Pre-populated from `basics.email`. |
| `sender_phone` | no | Single line, trimmed, max 50 chars. Pre-populated from `basics.phone`. |
| `sender_address` | **yes** | Up to 6 lines, max 500 chars total (including `\n`). Pre-populated from `basics.location` lines (`address`, `city`/`region`/`postalCode`, `countryCode`). |
| `sender_monogram` | no | Single line, trimmed, max 4 chars. Pre-populated from `basics.custom.monogram`. |
| `date` | no | Single line, trimmed, max 50 chars. Free display string (for example `2026-04-15` or `April 15, 2026`); printed literally without reformatting. |
| `recipient_name` | no | Single line, trimmed, max 200 chars (for example `Hiring Manager` or `José García`). |
| `recipient_title` | no | Single line, trimmed, max 200 chars (for example `VP, Engineering & Platform`). |
| `recipient_org` | no | Single line, trimmed, max 200 chars (for example `Acme Corp`). |
| `recipient_address` | **yes** | Up to 6 lines, max 500 chars total (including `\n`). |
| `subject` | no | Single line, trimmed, max 200 chars (for example `Re: Senior C# / Go Engineer: Platform Systems`). |
| `salutation` | no | Single line, trimmed, max 200 chars (for example `Dear José García,`). |
| `closing` | no | Single line, trimmed, max 100 chars (for example `Sincerely,`). |
| `signature` | no | Single line, trimmed, max 200 chars. Optional override for the printed signature line; when omitted, the Go template-data builder falls back to `sender_name` (`template-data.v1.md` section 2.3). |

Profile `basics.links` are intentionally not pre-populated into cover letters.

## 3. Markdown subset grammar (`blocks`)

Body parsing begins after the closing `---` (or on line 1 when there is no front matter). Leading and trailing blank lines around the body are skipped. A body with no blocks is rejected with `invalid_input`: report `line <closingFenceLine>: cover letter body is required` when `markdown` ends immediately on the closing `---` line with no subsequent lines, else the first body line (`closingFenceLine + 1`, or `1` when there is no front matter).

### 3.1 Size limits

| Limit | Cap |
| --- | --- |
| Total `markdown` (front matter + body) | 65,536 bytes UTF-8 (design §11.5) |
| Blocks in `blocks` | 100 |
| Items per list (`bullet_list` or `numbered_list`) | 50 |
| Characters per paragraph or list item (source text) | 10,000 |
| Link URL length | 1 to 2,048 characters |
| Inline nesting depth (`bold` / `italic` / `link`) | 3 |

Exceeding a cap returns `invalid_input` with the 1-based line number where the limit is crossed (or without a line number if total `markdown` exceeds 65,536 bytes before parsing).

### 3.2 Allowed blocks

Blocks are separated by one or more blank lines, or by a transition between a paragraph and a list (or between bullet and numbered lists).

1. **`paragraph`**
   ```json
   { "type": "paragraph", "inlines": [ ... ] }
   ```
   Consecutive non-blank lines that do not start a list item or a rejected block construct join with a single ASCII space (`" "`) after trimming leading/trailing spaces on each line.

2. **`bullet_list`**
   ```json
   {
     "type": "bullet_list",
     "items": [
       { "inlines": [ ... ] }
     ]
   }
   ```
   Consecutive unindented lines starting with `- ` or `* ` (hyphen or asterisk followed by one or more spaces/tabs). Blank lines end the list. Flat single-level only: each item is one non-empty line of inline text.

3. **`numbered_list`**
   ```json
   {
     "type": "numbered_list",
     "start": 1,
     "items": [
       { "inlines": [ ... ] }
     ]
   }
   ```
   Consecutive unindented lines starting with `<digits>. ` (one or more ASCII digits, value `>= 1` and `<= 9999`, followed by `.` and one or more spaces/tabs). `start` is the integer parsed from the first item. Flat single-level only.

### 3.3 Allowed inline nodes

Every `inlines` array is non-empty and holds nodes discriminated by `type`. Adjacent `text` nodes are merged into one.

1. **`text`:** `{ "type": "text", "text": "..." }` (non-empty string). Plain literal text; `#`, `@`, `$`, `<` (when not raw HTML) and Unicode are preserved verbatim.
2. **`bold`:** `{ "type": "bold", "children": [ ... ] }`. Delimited by `**...**`. Non-empty; may contain `text`, `italic` and `link` (no nested `bold`).
3. **`italic`:** `{ "type": "italic", "children": [ ... ] }`. Delimited by `*...*`, or `_..._` when not flanked on both sides by ASCII/Unicode word characters (so `snake_case_name` stays plain `text`). Non-empty; may contain `text`, `bold` and `link` (no nested `italic`). `***...***` parses deterministically as `bold` containing `italic`.
4. **`link`:** `{ "type": "link", "label": [ ... ], "url": "..." }`. Written `[label](url)`.
   * `label` is parsed as inline nodes (`text`, `bold`, `italic`; nested `link` is rejected with a line number) and must be non-empty.
   * `url` is trimmed, 1 to 2,048 characters, contains no whitespace or control characters, and must use one of three allowed schemes (case-insensitive): **`http`**, **`https`** (absolute URL with non-empty host), or **`mailto`** (`mailto:<local>@<domain>`). Any other scheme (`javascript:`, `data:`, `file:`, relative paths) or malformed URL is rejected with `invalid_input` naming the 1-based line number.

**Backslash escapes:** `\*`, `\_`, `\[`, `\]`, `\\` inside body inline text emit the literal second character. A backslash before any other character is kept literally. `#` and `@` need no escaping.

### 3.4 Explicitly rejected constructs (line-numbered errors)

The parser scans top to bottom and rejects the **first** unsupported or malformed construct with `invalid_input` and `details: [{ "field": "<markdown path>", "message": "line <N>: <reason>" }]`. (`<markdown path>` is `markdown` on MCP `save_cover_letter`, and `content.markdown` on browser `/documents` routes.) Error messages never quote the untrusted line content (design §11.3, `errors.v1.md` section 6).

| Construct | Detection | Example message |
| --- | --- | --- |
| ATX heading | Line matching `^ {0,3}#{1,6}([ \t]\|$)` | `line 12: headings are not supported in cover letters` |
| Setext heading | Paragraph line followed by a line of 1+ `=` or `-` characters (`^ {0,3}(=+|-+)[ \t]*$`); reports the heading's first line | `line 1: headings are not supported in cover letters` |
| Horizontal rule | Standalone line (optional up to 3 leading spaces) of 3+ `-`, `*` or `_` (with optional spaces between them) | `line 16: horizontal rules are not supported in cover letters` |
| Pipe table | Non-blank header line followed by a table delimiter row containing at least one `\|` and one `-` (`^ {0,3}\|?[\s:]*-+[\s:-]*\|[\s\|:-]*$` or `^ {0,3}\|[\s:]*-+[\s:-]*\|?[ \t]*$`), or a standalone line starting and ending with `\|`; reports the first (header) line of the table | `line 18: tables are not supported in cover letters` |
| Raw HTML | Any line containing `<[A-Za-z/!]` (rejecting inline tags such as `<script>`, multiline tags such as `<img\nsrc=x>`, and HTML comments such as `<!--` on the 1-based line where `<` opens) | `line 20: raw HTML is not supported in cover letters` |
| Fenced code block | Line matching `^ {0,3}(`{3,}\|~{3,})` | `line 22: code blocks are not supported in cover letters` |
| Indented code block | Line at block start indented by 4+ spaces or a tab (outside a list) | `line 24: code blocks are not supported in cover letters` |
| Inline code | Backtick `` ` `` anywhere in body text | `line 25: inline code is not supported in cover letters` |
| Blockquote | Line starting with `>` (with optional up to 3 leading spaces) | `line 26: blockquotes are not supported in cover letters` |
| Image | `![...](...)` in body text | `line 27: images are not supported in cover letters` |
| Nested list | Indented `- `, `* ` or `<digits>. ` (1+ leading spaces or tab) | `line 28: nested lists are not supported in cover letters` |
| Disallowed or malformed link | Empty label, missing/empty URL, whitespace in URL, nested link, or scheme other than `http`/`https`/`mailto` | `line 29: link URL must use http, https, or mailto` |
| Unclosed emphasis or link | Opening `**`, `*`, `_`, or `[` without a matching closing delimiter on the same block | `line 30: unclosed bold emphasis` |
| Malformed front matter | Any rule in section 2 (unclosed `---`, missing `:`, invalid/unknown/duplicate key, YAML `\|`/`>` marker, orphan or disallowed continuation, length/email cap) | `line 4: expected 'key: value'` |

**Literal `#` and `@` rule:** `#` inside text (`C#`, `Suite #400`, `jobs#42`, `#tag` with no space after `#`) and `@` anywhere (`jobs@acme.example`, `@team`) are **never** treated as headings, comments, or Typst markup; they remain plain `text` nodes and print literally.

## 4. Storage and kind dispatch

* `document_revisions.content_json` holds the content as **RFC 8785 canonical JSON**, using the same canonical encoder as `resume-content.v1.md` section 3.
* `document_revisions.content_schema_version` is `1` and must equal `content_json.content_schema_version`.
* `document_revisions.source_profile_revision_id` is always `null` for cover letters.
* **Kind dispatch (read, preview, export, restore):** `documents.kind` selects the revision decoder and template-data mapper:
  * `"resume"` -> `resume-content.v1` decoder and resume `template-data.v1` mapper.
  * `"cover_letter"` -> `cover-letter-content.v1` decoder and cover-letter `template-data.v1` mapper.
  * Any other `documents.kind`, any unknown `content_schema_version`, or a column/body schema-version mismatch returns `internal_error` (never falls back to resume decoding).
* Revisions are immutable (`AGENTS.md`, Never).

## 5. Versioning

* `content_schema_version` is `1`. Adding an optional key to `front_matter` or `content` keeps version `1`.
* Changing the block or inline node shape, changing the Markdown grammar so existing stored `markdown` parses differently, or removing/renaming a key requires `cover-letter-content.v2` with a pure upgrade function in `internal/domain` and maintainer approval.

## 6. Examples (fixtures)

* `fixtures/cover-letter-content.v1/create.json`: full fictional cover letter (`Jordan Example` applying to `Acme Corp`) exercising all 14 front-matter keys (including multiline `sender_address` and `recipient_address`), Unicode (`José García`), smart quotes (`“Streaming Platform”`), colons, literal `#` (`C#`, `Suite #400`, `jobs#42`) and `@` (`jobs@acme.example`), nested bold+italic (`**Senior Data Engineer (*“Streaming Platform”*)**`), `***deterministic***`, bullet list, numbered list (`start: 1`), and `https` + `mailto` links.
* `fixtures/cover-letter-content.v1/minimal.json`: valid minimal cover letter without a `---` block (`front_matter: {}`, single paragraph).
* `fixtures/cover-letter-content.v1/rejected-cases.json`: 24 rejection examples (each specifying `expected_code`, `expected_line` and `expected_message`, with the field path documented in the fixture's top-level `description`) covering headings (ATX, Setext, and single-char Setext), horizontal rules, pipe tables (multi-column and single-column), raw HTML (inline and split across lines), fenced and indented code blocks, inline code, blockquotes, images, nested lists, disallowed `javascript:` link scheme, unclosed emphasis, and malformed front matter (unclosed fence, missing colon, YAML `|` guard, invalid field name, unknown key, duplicate key, multiline on single-line key, orphan continuation, empty body).

## 7. Rules for implementers

* Implement the front-matter and Markdown-subset parser as a pure Go function in `internal/app` (or pure parsing helpers in `internal/domain` called by `internal/app`, standard library only; no third-party Markdown or YAML dependencies per design §13).
* Never render `markdown` or parsed text as HTML on the backend or frontend (`AGENTS.md`, Never).
* Never log `markdown`, `front_matter` values, or `blocks` text (design §11.3); log only document/revision IDs and byte lengths.
* Validate stored content and check `documents.kind` + `content_schema_version` strictly on decode; failures there are `internal_error`.

## Approval

Proposed together with `save_cover_letter.v1.md` and the Phase 12 updates to `template-data.v1.md`, `mcp-tools.md`, `rest-routes.md` and `docs/system_design.md`. Phase 12 build tickets follow once the maintainer approves by merging the CHIT-73 pull request (M2).

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | pending — approved when the maintainer merges the CHIT-73 contract PR | |
