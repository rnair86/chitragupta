# profile-snapshot.v1

* **Status:** Approved (see Approval).
* **Binding source:** `docs/system_design.md` §5.2 (profile tables), §6.2 (entry types), §6.3 (revisions) and §6.4 (versions and soft delete). If this file and the design disagree, the design wins and this file is corrected.
* **Used by:** every explicit Master Profile save from Phase 4 on (form submit, `chitragupta seed`, and later the MCP profile writes), and by restore (Phase 8), which reads snapshots back.
* **Out of scope:** the snapshot encoder and its tests (CHIT-17), history UI, checkpoints and restore.

A snapshot is the full Master Profile written to `profile_revisions.snapshot_json` after an explicit save. This file fixes what goes in it, the exact bytes, and the hash that decides whether a save creates a revision.

## 1. Content

A snapshot is one JSON object with exactly three keys.

| Key | Type | Content |
| --- | --- | --- |
| `snapshot_schema_version` | integer | `1` for this contract. Equals the `snapshot_schema_version` column. |
| `basics` | object | The user's `profile_basics` row (section 1.1). `{}` when nothing is set. |
| `sections` | array | Every live section, each with its live entries (sections 1.2 and 1.3). |

**Live** means `deleted_at IS NULL`. Soft-deleted sections and soft-deleted entries are never in a snapshot. Hidden sections (`is_hidden = 1`) are live and are included.

### 1.1 `basics`

| Key | From column | Notes |
| --- | --- | --- |
| `name` | `name` | |
| `title` | `title` | The default headline. |
| `email` | `email` | |
| `phone` | `phone` | |
| `location` | `location_json` | Stored object after the absent-value rule. Its shape is fixed by the Phase 4 basics form. |
| `links` | `links_json` | Stored array, in stored order, each item after the absent-value rule. Its shape is fixed by the Phase 4 basics form. |
| `summary_variants` | `summary_variants_json` | `[{ id, name, headline?, summary }]` in stored order. |
| `custom` | `custom_json` | Free-form map, copied as stored. |

Every `basics` key follows the absent-value rule (section 2.3).

### 1.2 Section object

| Key | Type | From column |
| --- | --- | --- |
| `id` | string (UUIDv7) | `id` |
| `slug` | string | `slug` |
| `title` | string | `title` |
| `entry_type` | string | `entry_type` |
| `sort_order` | integer | `sort_order` |
| `is_hidden` | boolean | `is_hidden` (0/1 becomes `false`/`true`) |
| `is_custom` | boolean | `is_custom` |
| `entries` | array | The section's live entries (section 1.3). `[]` when there are none. |

All eight keys are always present.

### 1.3 Entry object

| Key | Type | From column |
| --- | --- | --- |
| `id` | string (UUIDv7) | `id` |
| `data` | object | `data_json`, after the absent-value rule (section 2.3) |
| `display_style` | string | `display_style` |
| `is_featured` | boolean | `is_featured` |
| `sort_order` | integer | `sort_order` |

All five keys are always present. `data` holds the entry type's fields (design §6.2) with JSON Resume keys, plus `custom` when set. Highlights stay inside `data` as `highlights: [{ id, text }]`, in stored order. Both highlight keys are always present, because validation rejects a highlight with an empty `id` or `text`.

An entry does not repeat `section_id` or `entry_type`: nesting gives the section, and an entry's type always equals its section's type (design §6.2).

### 1.4 Excluded

`version`, `updated_at` and `deleted_at` (design §6.3), and `user_id`, which the revision row already holds. Nothing else is added: no timestamps, no revision metadata, no derived values such as durations or chunks.

## 2. Canonical form

### 2.1 Encoding

The snapshot is serialized with the JSON Canonicalization Scheme, [RFC 8785](https://www.rfc-editor.org/rfc/rfc8785). In short:

* UTF-8, no byte-order mark, no whitespace between tokens, no trailing newline.
* Object keys are sorted by their UTF-16 code units, at every depth, including inside `data` and `custom`. Key order in the input never matters.
* Strings escape only `"`, `\` and U+0000 to U+001F (as `\b`, `\t`, `\n`, `\f`, `\r` or lowercase `\u00xx`). Everything else, including `<`, `>`, `&`, U+2028 and U+2029, is written as the literal character.
* Numbers use the ECMAScript shortest form (`0`, `7`, `1.5`, `1e+21`), and `-0` is written as `0`. Only `snapshot_schema_version`, `sort_order` and values inside `custom` are numbers (section 2.4).
* `true`, `false` and, inside `custom` only, `null` are literals.

Strings are not trimmed or Unicode-normalized by the encoder. Validation at the boundary decides what is stored; the snapshot records what was stored.

### 2.2 Array order

Arrays are order-sensitive: the same items in a different order produce different bytes. The encoder therefore fixes the order of every array it builds:

| Array | Order |
| --- | --- |
| `sections` | `sort_order` ascending, then `id` ascending (byte order) |
| `entries` | `sort_order` ascending, then `id` ascending |
| `highlights`, `summary_variants`, `links`, and `list` fields such as `keywords` and `courses` | Stored order, unchanged. This order is the user's choice, so moving a highlight is a real change and creates a revision. |
| Arrays inside `custom` | Stored order, unchanged |

So the order in which the database returns rows never changes the bytes, but the order the user chose always does.

### 2.3 Absent values

Outside `custom`, a key whose value is missing, `null`, `""`, `[]` or `{}` is **omitted**, at every depth: in `basics`, inside `location`, in each `links` and `summary_variants` item, in `data`, and in any object nested inside them. Pruning works bottom-up, so an object whose keys were all pruned becomes `{}` and is itself omitted. A snapshot never contains `null`, `""`, `[]` or `{}` in those places, so a cleared form field and a never-set field produce the same bytes.

Array elements are never removed by this rule. Validation at the input boundary rejects `null`, `""`, `[]` and `{}` elements in `links`, `summary_variants`, `highlights` and `list` fields (an element that would be `{}` after pruning counts as empty), so the encoder never meets one.

The rule does not apply to:

* the fixed keys of the snapshot, section and entry objects (sections 1, 1.2 and 1.3), which are always written: `sections` is `[]` when there are no live sections, `entries` is `[]` for an empty section, and `basics` and `data` are `{}` when every field inside them is absent;
* the values inside `custom`, which are copied as stored (section 2.4 covers their numbers). A `custom` that is missing, `null` or `{}` is omitted like any other key.

Because absent fields are omitted, adding a new optional field to a definition (design §6.2) leaves every existing snapshot's bytes and hash unchanged.

### 2.4 Numbers inside `custom`

Validation at the input boundary checks each number inside `custom` on its raw JSON token, before any conversion:

* A token whose magnitude is above the largest finite IEEE 754 double (for example `1e309`) is rejected with `invalid_input`. In Go, this is exactly the case where `strconv.ParseFloat(s, 64)` returns `strconv.ErrRange`. A tiny nonzero token that rounds to zero (for example `1e-400`) is accepted and written as `0`, which is also what Go's `ParseFloat` returns for it.
* An integer token (no `.`, `e` or `E`) whose magnitude is above 2^53 − 1 is rejected with `invalid_input`, because a double cannot hold it exactly.
* Any other token is accepted and stored as written. The snapshot writes its nearest double in the form of section 2.1, so `1`, `1.0` and `1e0` all become `1`, and `-0` becomes `0`.

## 3. Hash, storage and skipped saves

* `content_hash` is the SHA-256 of the canonical bytes, written as 64 lowercase hex characters.
* `snapshot_json` stores exactly those canonical bytes, so recomputing the hash from the column gives `content_hash`.
* A save first builds the snapshot from the state it is about to commit, inside the same transaction. If its `content_hash` equals the `content_hash` of the user's latest revision (highest `version`), no revision is appended. Otherwise one revision is appended with the next `version`.
* The hash covers `snapshot_schema_version`, so the first save after a schema bump always appends a revision even when nothing else changed. This is expected.

## 4. Versioning

`snapshot_schema_version` is `1`. It changes, with a new `profile-snapshot.vN.md`, when:

* a field in a definition is renamed or retyped (design §6.2);
* the snapshot's shape changes (a key is added, removed or renamed in sections 1 to 1.4);
* any rule in section 2 or 3 changes, including the hash algorithm.

Adding an optional field to an entry definition does not change the version (section 2.3). Older snapshots are read through pure upgrade functions in `internal/domain` (design §6.3); stored rows are never rewritten.

## 5. Examples

All data is fictional. IDs are UUIDv7-shaped placeholders.

### 5.1 A soft-deleted entry is left out

Stored state:

| Row | Key values | Live |
| --- | --- | --- |
| `profile_basics` | name `Jordan Example`, title `Data Engineer`, email `jordan@example.com`, phone `""`, location Springfield, US, one link, one summary variant, `custom_json` `{}` | |
| Section `…0101` | slug `work`, sort_order 0, visible | yes |
| Section `…0102` | slug `education`, sort_order 1, hidden, no entries | yes |
| Entry `…0201` in `work` | Example Robotics, Data Engineer, from 2022-03, `endDate` `""`, two highlights, `custom` `{}`, sort_order 0, version 7 | yes |
| Entry `…0202` in `work` | Sample Logistics, Analyst, 2019-06 to 2022-02, sort_order 1, `deleted_at` set | **no** |

The snapshot, shown with indentation for reading:

```json
{
  "basics": {
    "email": "jordan@example.com",
    "links": [{ "label": "Portfolio", "url": "https://example.com/jordan" }],
    "location": { "city": "Springfield", "countryCode": "US" },
    "name": "Jordan Example",
    "summary_variants": [
      {
        "id": "01960a3e-b000-7d00-8000-000000000401",
        "name": "Default",
        "summary": "Builds reliable data pipelines for small teams."
      }
    ],
    "title": "Data Engineer"
  },
  "sections": [
    {
      "entries": [
        {
          "data": {
            "employment_type": "full_time",
            "highlights": [
              { "id": "01960a3e-a000-7c00-8000-000000000301", "text": "Cut nightly batch time from 4 hours to 50 minutes." },
              { "id": "01960a3e-a000-7c00-8000-000000000302", "text": "Mentored two junior engineers." }
            ],
            "name": "Example Robotics",
            "position": "Data Engineer",
            "startDate": "2022-03"
          },
          "display_style": "full",
          "id": "01960a3e-9000-7b00-8000-000000000201",
          "is_featured": false,
          "sort_order": 0
        }
      ],
      "entry_type": "work",
      "id": "01960a3e-8000-7a00-8000-000000000101",
      "is_custom": false,
      "is_hidden": false,
      "slug": "work",
      "sort_order": 0,
      "title": "Work"
    },
    {
      "entries": [],
      "entry_type": "education",
      "id": "01960a3e-8000-7a00-8000-000000000102",
      "is_custom": false,
      "is_hidden": true,
      "slug": "education",
      "sort_order": 1,
      "title": "Education"
    }
  ],
  "snapshot_schema_version": 1
}
```

What to check:

* Entry `…0202` is absent because it is soft-deleted. Only the live entry `…0201` is in `work`.
* The hidden `education` section is present, with `entries: []`.
* `phone`, `custom`, `endDate` and the entry's empty `custom` are omitted (section 2.3).
* No `version`, `updated_at`, `deleted_at`, `user_id`, `section_id` or entry `entry_type` appears.

The canonical bytes (1,150 bytes, one line, no trailing newline):

```text
{"basics":{"email":"jordan@example.com","links":[{"label":"Portfolio","url":"https://example.com/jordan"}],"location":{"city":"Springfield","countryCode":"US"},"name":"Jordan Example","summary_variants":[{"id":"01960a3e-b000-7d00-8000-000000000401","name":"Default","summary":"Builds reliable data pipelines for small teams."}],"title":"Data Engineer"},"sections":[{"entries":[{"data":{"employment_type":"full_time","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"name":"Example Robotics","position":"Data Engineer","startDate":"2022-03"},"display_style":"full","id":"01960a3e-9000-7b00-8000-000000000201","is_featured":false,"sort_order":0}],"entry_type":"work","id":"01960a3e-8000-7a00-8000-000000000101","is_custom":false,"is_hidden":false,"slug":"work","sort_order":0,"title":"Work"},{"entries":[],"entry_type":"education","id":"01960a3e-8000-7a00-8000-000000000102","is_custom":false,"is_hidden":true,"slug":"education","sort_order":1,"title":"Education"}],"snapshot_schema_version":1}
```

```text
content_hash = 5e48db9b83c6dbba4fbf3b38177c560db083030a91ced33dc0edbd01d1b6c9ab
```

The same bytes result when the rows are read in any other order (section 2.2). The `location`, `links` and `display_style` values are illustrative; their shapes and allowed values are fixed by the Phase 4 forms. The snapshot writes `display_style` as stored and applies the absent-value rule (section 2.3) to `location` and `links`.

### 5.2 Reordered keys give equal bytes

These two inputs hold the same entry. Their keys are in different orders at every depth (entry, `data` and highlight items), and their whitespace differs.

Input A:

```json
{
  "id": "01960a3e-9000-7b00-8000-000000000201",
  "sort_order": 0,
  "is_featured": false,
  "display_style": "full",
  "data": {
    "position": "Data Engineer",
    "name": "Example Robotics",
    "startDate": "2022-03",
    "employment_type": "full_time",
    "highlights": [
      { "text": "Cut nightly batch time from 4 hours to 50 minutes.", "id": "01960a3e-a000-7c00-8000-000000000301" },
      { "text": "Mentored two junior engineers.", "id": "01960a3e-a000-7c00-8000-000000000302" }
    ]
  }
}
```

Input B:

```json
{"data":{"highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"employment_type":"full_time","startDate":"2022-03","name":"Example Robotics","position":"Data Engineer"},
 "display_style":"full", "is_featured":false, "sort_order":0,
 "id":"01960a3e-9000-7b00-8000-000000000201"}
```

Both render to the same canonical bytes:

```text
{"data":{"employment_type":"full_time","highlights":[{"id":"01960a3e-a000-7c00-8000-000000000301","text":"Cut nightly batch time from 4 hours to 50 minutes."},{"id":"01960a3e-a000-7c00-8000-000000000302","text":"Mentored two junior engineers."}],"name":"Example Robotics","position":"Data Engineer","startDate":"2022-03"},"display_style":"full","id":"01960a3e-9000-7b00-8000-000000000201","is_featured":false,"sort_order":0}
```

```text
SHA-256 = f348a761ba0ffa30520a1ba13ccbee437029c110de67f95b216e7e834a973995
```

This is the entry object exactly as it appears inside the snapshot in section 5.1.

### 5.3 Reordered highlights are a change

Swapping the two highlights of entry `…0201` in section 5.1, with nothing else changed, gives:

```text
content_hash = fcc453adeba1ccecdf3883e5f49d72c99ff6c85af54a925607f0d1d36502a16a
```

The hash differs from section 5.1, so that save appends a revision. Object-key order never matters; array order does where section 2.2 says it is the user's.

## 6. Rules for implementers

* Build the snapshot in `internal/domain` with the standard library only. Do not use `encoding/json` to write any part of it, not even single strings or numbers: in Go 1.27 it always escapes U+2028 and U+2029, escapes `<`, `>` and `&` by default, writes `-0`, sorts map keys by UTF-8 bytes rather than UTF-16 code units, and writes struct fields in declaration order. A small canonical writer over decoded values is enough. Decoding input with `encoding/json` and `UseNumber` is fine.
* Use the three examples in section 5 as test vectors. The encoder must reproduce their bytes and hashes exactly.
* Apply the number checks in section 2.4 at the input boundary, on `json.Number` tokens, before converting to `float64`.
* Never log snapshot bytes; they are profile text (design §11.3).
* After approval, any change that section 4 lists needs a new version file and a `snapshot_schema_version` bump. Any other change, such as wording or examples, needs the maintainer's approval in its own pull request.

## Approval

Approved. Phase 4 implementation (CHIT-16 onward) may begin. Any later change to this file follows the rules in section 6 and needs the maintainer's approval in its own pull request.

| Reviewer | Decision | Date |
| --- | --- | --- |
| rnair86 (maintainer) | approved, by merging https://github.com/rnair86/chitragupta/pull/32 | 2026-12-10 |
