# Chitragupta Web UX

> **Scope & Authority:** This guide defines the visual system for Chitragupta's Svelte 5 frontend. The [project design](system_design.md) governs routes, contracts, phase boundaries, and dependencies. The walking skeleton covers Login, Change Password, Admin Users, Master Profile, API Tokens, and the Documents list and read-only detail. PDF export arrives in Phase 7.

## Overview
- **Aesthetic.** Use a quiet, ledger-like layout with a neutral canvas, clear card boundaries and restrained typography.
- **Theme.** Follow the OS color scheme by default. Offer Light, Dark and System in the top bar and save the user's choice locally.
- **Document preview.** From Phase 11, display Typst SVG pages through `<img>` on white paper with a subtle shadow in both app themes. Exported PDF colors come from the saved document theme.

## Colors
Light and dark tokens. Hierarchy relies on **tonal surface contrast** and **1px hairline borders** (`outline-variant` / `header-border`) rather than heavy drop shadows. Elevated cards always use `surface-container-lowest` (`#FFFFFF` in Light, `#1A1C1E` in Dark) on `background` (`#F8F9FA` in Light, `#121316` in Dark).

| Token | Light Mode | Dark Mode | Role / Usage |
| :--- | :--- | :--- | :--- |
| `primary` / `on-primary` | `#1E3A5F` / `#FFFFFF` | `#ADC8F5` / `#133155` | Primary buttons, focus rings, key accents |
| `primary-container` / `on-primary-container` | `#D5E3FF` / `#001C3B` | `#1E3A5F` / `#D5E3FF` | Info banners, active pills, selected cards |
| `secondary` / `on-secondary` | `#555F70` / `#FFFFFF` | `#BDC7DA` / `#273140` | Secondary actions, metadata icons |
| `secondary-container` / `on-secondary-container` | `#D9E3F7` / `#121C2A` | `#3E4757` / `#D9E3F7` | Neutral badges, secondary tonal buttons |
| `tertiary` / `on-tertiary` *(Light accent)* | `#7B5823` / `#FFFFFF` | — | Optional archival warm accent |
| `tertiary-container` / `on-tertiary-container` | `#FFDDB2` / `#291800` | — | Optional warm highlight tag |
| `error` / `on-error` | `#BA1A1A` / `#FFFFFF` | `#FFB4AB` / `#690005` | Destructive actions (Revoke), validation errors |
| `error-container` / `on-error-container` | `#FFDAD6` / `#410002` | `#93000A` / `#FFDAD6` | Error banners and destructive alert surfaces |
| `warning-container` / `on-warning-container` / `warning-border` | `#FFFBEB` / `#B45309` / `#FCD34D` | `#2D2106` / `#FCD34D` / `#78350F` | `409 Conflict` stale-version banners |
| `success-container` / `on-success-container` / `success-border` | `#F0FDF4` / `#15803D` / `#BBF7D0` | `#092917` / `#86EFAC` / `#166534` | Token-created callout, save confirmation |
| `background` / `on-background` | `#F8F9FA` / `#1A1C1E` | `#121316` / `#E3E2E6` | Viewport canvas and primary text |
| `surface` / `on-surface` | `#F8F9FA` / `#1A1C1E` | `#121316` / `#E3E2E6` | Base surface |
| `surface-container-lowest` | `#FFFFFF` | `#1A1C1E` | Elevated cards, top nav, modals |
| `surface-container-low` | `#F1F3F5` | `#1E2022` | Subtle grouped sections, table headers |
| `surface-container` | `#E9ECEF` | `#292A2D` | Secondary panels, hover fills |
| `surface-container-high` | `#E3E2E6` | `#343538` | Active/pressed neutral fills |
| `code-surface` | `#F1F5F9` | `#1E2229` | Monospace token `<textarea>`, MCP JSON blocks |
| `on-surface-variant` | `#43474E` | `#C4C6CF` | Labels, helper text, timestamps |
| `outline` / `outline-variant` | `#74777F` / `#C4C6CF` | `#8E9199` / `#43474E` | Control boundaries and card outlines |
| `header-border` | `#E2E8F0` | `#2D3037` | Top navigation hairline divider |

### CSS tokens (`frontend/src/app.css`)
Use the existing stylesheet and semantic CSS custom properties. Map `background` to the role of `--bg-canvas`, the card surface to `--bg-surface`, primary text to `--ink-primary`, and the primary action to `--accent`. Use the palette above when applying the visual design to the shell. Use plain CSS in shared stylesheets and Svelte scoped styles. Tailwind CSS, Sass/SCSS and UI component libraries are outside the frontend stack (see [project design §13](system_design.md#13-dependencies-and-license)).

## Typography
Bundle `.woff2` files locally in `frontend/static/fonts/` (loaded via `@font-face` in `app.css`) to preserve offline LAN operation and strict CSP compliance. Record OFL notices in `THIRD_PARTY_NOTICES`.

| Scale Token | Family | Size / Line-Height | Weight | Tracking | Usage |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `display-lg` | Wix Madefor Display | `40px / 48px` (mobile `30px / 36px`) | 700 | `-0.5px` (`-0.25px` mobile) | Wordmark / hero headers |
| `headline-lg` | Wix Madefor Display | `28px / 36px` | 600 | `-0.25px` | Page titles |
| `headline-md` | Wix Madefor Display | `22px / 28px` | 600 | `-0.15px` | Section headings |
| `title-lg` | Wix Madefor Display | `18px / 24px` | 600 | `0px` | Card titles |
| `body-lg` | Instrument Sans | `16px / 24px` | 400 | `0px` | Primary prose / summaries |
| `body-md` | Instrument Sans | `14px / 20px` | 400 | `0px` | Default UI body & table text |
| `body-sm` | Instrument Sans | `12px / 16px` | 400 | `0.1px` | Helper hints, footnotes |
| `label-lg` | Instrument Sans | `14px / 20px` | 600 | `0.1px` | Buttons, nav items |
| `label-md` | Instrument Sans | `13px / 18px` | 500 | `0.1px` | Form field labels |
| `label-sm` | Instrument Sans | `12px / 16px` | 500 | `0.2px` | Badges, status pills |
| `mono-sm` | Red Hat Mono | `12px / 18px` | 400 | `0px` | `cgt_` tokens, IDs, ISO dates, MCP JSON |

## Layout
- **Grid:** Strict `4px` / `8px` spacing scale (`4px`, `8px`, `16px`, `24px`, `32px`, `48px`). Outer page margin `24px` mobile / `32px` desktop.
- **Containers:** Centered auth cards (`max-width: 400px`); main app workspace (`max-width: 1040px`) beneath a `56px` top nav bar (`1px solid header-border`).
- **Mobile (iOS Safari):** Use at least 44 × 44 CSS px hit areas, stacked cards and full-width primary buttons where appropriate. Keep keyboard focus visible, give icon controls accessible names, and check text, control and focus contrast in both themes.

## Elevation & Depth
Depth comes from tonal surfaces and 1px hairlines, not shadows.
- **Cards:** `surface-container-lowest` with `1px solid outline-variant` and a subtle ambient shadow (`0 1px 3px rgba(0, 0, 0, 0.04)`, token `--shadow-card`).
- **Menus and dialogs:** the same surface with `--shadow-menu`; the modal backdrop is `rgb(0 0 0 / 0.4)`.
- **Motion:** State transitions (color/border/theme toggle) `120ms ease-out`; surface enter `200ms cubic-bezier(0.2, 0, 0, 1)`; surface exit `150ms cubic-bezier(0.3, 0, 1, 1)`. Respect `prefers-reduced-motion`.

## Shapes
- **Corner radii:** `8px` for inputs, buttons, notices and banners (`--radius-md`); `12px` for outer cards and dialogs (`--radius-lg`); `4px` for small badges (`--radius-sm`); `9999px` for pills.
- **Borders:** 1px everywhere. Section dividers inside a card are a top hairline in `header-border`.
- **Icons:** 18px to 20px line icons, `stroke: currentColor`, stroke width 1.6 to 1.75, round caps and joins.

## Components
Quiet, ledger-like controls. Every interactive control has a hit area of at least 44 × 44 CSS px and a visible `2px solid primary` focus outline with `2px` offset.

- **Button (`.button`):** the neutral default. `surface-container-lowest` fill, `1px solid outline`, `8px` radius, `label-lg` text, `8px 16px` padding, min height 44px. Hover: `surface-container-low` fill and `primary` border. Active: `primary-container` fill. Disabled: 60% opacity.
- **Primary button (`.button--primary`):** `primary` fill and border, `on-primary` text. One per form, labelled in Title Case (`Save Basics`, `Save Entry`).
- **Quiet and ghost buttons (`.button--quiet`, `.button--ghost`):** quiet keeps an `outline-variant` border; ghost has no border or fill until hover (`surface-container-low`). Use ghost for Cancel and for per-row Edit and Delete.
- **Destructive button (`.button--danger-solid`):** `error` fill with `surface-container-lowest` text. Only inside a confirmation dialog.
- **Icon button (`.icon-button`):** 44 × 44 ghost square with an 18px icon in `on-surface-variant` and an accessible name. Remove icons turn `error` on hover.
- **Text action (`.text-action`):** an inline `primary` label with a leading plus icon, no border, `primary-container` fill on hover, for secondary adds (`Add Link`, `Add Introduction`, `Add Highlight`).
- **Input (`.input`, `textarea`, `select`):** `surface-container-lowest` fill, `1px solid outline`, `8px` radius, `8px 12px` padding, min height 44px. Focus: `primary` border plus the focus outline. Label above in `label-md` and `on-surface-variant`; hint below in `body-sm`; the error message follows the hint in `error`.
- **Card (`.panel`):** `surface-container-lowest`, `1px solid outline-variant`, `12px` radius, `--shadow-card`, `24px` padding.
- **Notice (`.notice--warning`, `.notice--error`):** an icon, a title and body, and an optional action, on a grid; `8px` radius and `12px 16px` padding. Warning uses the `warning-*` tokens (409 conflicts); error uses `error-container` / `on-error-container`. The action button keeps the notice's own colors in every state.
- **Status badge (`.status-badge`):** a pill in `label-sm` on the matching container color (`success`, `warning`, `error`).
- **Entry row:** title (with a version badge) and organization on the left, dates in `mono-sm` with tabular numbers right-aligned, then ghost Edit and Delete. On mobile the row stacks and the dates align left.
- **Display flags:** the entry form ends with one checkbox row (`.check-row`): `Compact (one line on resumes)` for work and volunteer, with the hint that the profile keeps every highlight, or `Featured` for skill groups. A compact entry shows a `Compact` pill, styled like `Featured`, beside its title and keeps all its content on the profile.
- **Skill group (profile Skills section):** an entry row whose title is the group name as an `h3`, the level beside it in secondary ink, and the keywords as tags. Featured groups come first (stored order kept within each part, the stored order itself unchanged) with a `Featured` pill in `primary-container`. A missing level or keyword list leaves no label or empty list.
- **Introduction card (basics form):** every summary variant in its own `outline-variant` hairline card with `8px` radius, headed "Introduction N" with a Remove icon button, then `Introduction Name`, `Tagline` and `Summary`. A removed card stays in place with a dashed border, says it will be removed on save and offers Undo. The add action is replaced by a short note at 20. The read-only Basics card lists every introduction under "Introductions" (name, tagline in secondary ink, then summary with paragraph breaks), separated by `header-border` hairlines.
- **Section controls (profile page):** each section heading holds the title with a plain-text count under it ("1 entry", or "1 entry · Hidden"; no badges), `Add Entry` and a 44px three-dot button named "Actions for section <title>". From 601px wide, `Add Entry` and then the menu button sit at the end of the title row; on phones the menu button stays beside the title and `Add Entry` takes a full line below, and the DOM order follows so keyboard focus matches. The menu button follows Icon button, with an outline from 601px wide and a `surface-container-low` fill while its menu is open; menu actions are full-width, weight 500. The menu is a native popover of ordinary buttons (not an ARIA `menu`): `Rename`, `Hide`/`Show`, `Move up`, `Move down` and, on custom sections only, danger-colored `Delete` under a hairline. It anchors under the button and flips above it near the bottom of the screen; browsers without CSS anchor positioning show it as a sheet at the bottom. Escape, a click outside or tabbing past it closes it. Focus returns to the menu button after Escape or a click on empty space; a click on another control keeps focus there. Moving keeps the menu open with focus on the move action, so a section can move several steps; the other actions close it, as does a reorder notice. A hidden section stays editable. Rename opens a one-field form on its own header line, where the menu offers only the moves. `Add Section` is a full-width button after the last card that opens the same form. Deleting asks in a confirmation dialog; a section with entries says to remove them first. A refused or stale write uses the shared notice, keeps the typed title and offers Reload Latest. Entry rows carry their own move, Edit and Delete controls.
- **Confirmation dialog (`dialog.confirm-dialog`):** native modal `<dialog>`, max width 28rem, `24px` padding, `12px` radius. The safe action takes initial focus; the destructive action is `.button--danger-solid`.
- **Restore dialog (`dialog.restore-dialog`):** native modal `<dialog>` opened over the History drawer by "Restore this version", max width 28rem, with a title ("Restore v3?"), a one-line explanation (forward-only: a new revision is added and no earlier one changes), a scrolling summary and a footer of Cancel (ghost, initial focus) before the confirm action above a top hairline, stacking full-width in the same order on phones. Confirm is `.button--primary`, not danger: a restore appends a revision, so it can itself be undone from History. The summary lists "Basics will change", changed, removed and brought-back entries by "Section: Entry" label, and newer sections as "section hidden, its entries removed". When the restore would change nothing the dialog says so and offers only Close. Refusals, a stale preview (409 on `current_revision_id`, with a notice that a dropped connection may already have restored) and failed requests use the shared notice; Confirm is disabled while the request is in flight. **Restore and merge:** when the restore changes something, a "How to restore" radio group of two 44px option cards (selected card in `primary-container`) chooses Restore only (the default) or Restore and merge. Merge mode widens the dialog to 52rem and becomes a full-screen sheet on phones, with the title and footer fixed while the body scrolls. It lists newer sections, each with a native `<select>` to pair it with a restored section of the same entry type ("Don't pair" by default); newer entries in restored or paired sections, each with a `<select>` of Remove it (default), Keep it after the restored entries, or Pair with an older entry (never paired by title); and Conflicts, one fieldset per entry with two whole-entry radio cards, Use older version and Use current version, side by side when the panel is at least 36rem wide (container query) and stacked otherwise, each showing that side's differing fields as plain text with the compare view's struck-through and underlined marks. Selects use 16px text so iOS Safari does not zoom. An "After restoring" summary adds paired and kept entries and the final order of each restored section that takes them. The footer shows "N conflicts left to resolve" (above the buttons on phones) and Restore and merge stays disabled until it reaches zero.
- **Drawer (`dialog.history-drawer`):** native modal `<dialog>` that slides over from the right edge, full height (`100dvh`), max width 28rem, with a `1px` left hairline, `--shadow-menu` and the standard `rgb(0 0 0 / 0.4)` backdrop. Phones (max width 40rem) fill the whole screen. A header holds the title and a ghost Close button; the body scrolls. Escape closes it, and focus returns to the trigger button, which is focused explicitly because Safari does not focus buttons on click. Entering uses the surface-enter motion and is skipped under `prefers-reduced-motion`. Rows are 44px-minimum buttons; a burst of saves by one actor is one expandable row. Every open asks the server again: rows held from the last view stay hidden until the active member is confirmed, then the fresh first page merges over the held timeline and the selection is kept when the two touch or overlap. Across a gap of unseen versions the held rows and the selection are dropped. A refused account check or an ended session discards the held rows. Errors and refusals use the shared notice (`src/lib/ui/notice.css`, also used by the profile forms): icon, title and body, tone-preserving action, which drops beneath the text on phones. Load older is disabled while a first-page refresh is pending. **Footer:** selecting a revision shows a footer bar with "v3 selected", "Name checkpoint", "Compare with latest" ("Compare with another" on the newest revision) and "Restore this version". **Checkpoints:** "Name checkpoint" opens an inline form above the bar, for the selected revision only, with a `Checkpoint Name for v3` field (focused, 16px text so iOS Safari does not zoom), a hint ("Up to 100 characters on one line. This does not change your profile."), Cancel (ghost) before `Save Checkpoint` (primary), right-aligned and stacking full-width on phones. The server's message shows beneath the field as an alert for a refused name (400) or a duplicate or full revision (409), and a refused account check shows the usual account notice. A saved name appears as a pill under the row's meta line and is counted on a collapsed burst ("1 checkpoint"); the list updates that one row in place, so loaded pages, bursts and the selection stay put. A saved name shows on its own row even if the member selected another row while the request was in flight, and a refresh of the list never drops or doubles it, nor does closing and reopening History while the request is in flight. A status line confirms the save and focus returns to "Name checkpoint". **Compare:** the Compare button opens a compare view in the same drawer body with a Back button, a native `<select>` for the second revision (loaded revisions only), and Older / Newer labels where the lower version is always Older. Each change is a group (Added, Removed, Changed or Moved, as text, never colour alone) of fields showing an Older line and a Newer line; removed words are struck through, added words underlined, and every value is a plain text node (never `{@html}`) that can be selected and copied. Snapshots load through the member-bound client; a refused account check or ended session discards held rows and snapshots like the list does, and any other failure shows a Retry notice. A move is described against the items kept in both revisions ("Moved from the end, after X to the start, before Y"), so an item that keeps its absolute position but passes others still shows as moved; an item that moved with its neighbours (a block of three or more) is named by its place among the shared items ("Moved from position 6 of 7 to position 2 of 7"), and only a true zero-distance move stays silent. Every shared section or entry whose `sort_order` number differs also shows a "Sort order" change, even when an insertion, removal or move explains the shift; a group that only moved and took a new number stays labelled Moved.
- **Resume editor:** "Edit Resume" on the latest revision swaps the saved preview and sidebar for the editor; Close returns, keeping unsaved edits under "Continue Editing". Cards for Details, Introduction and each section; a section or entry that is off shows only its checkbox row. Order changes with 44px up and down buttons that stay focusable at either end (`aria-disabled`), and focus follows the moved row. Field wording sits in an "Edit wording" disclosure; an overridden value offers Reset. Undo, Redo, Close, Save, the save status and any save notice sit in a sticky footer, so the app header never covers them. Inputs use 16px text. "New Resume" on Documents and "Copy Resume" on a saved revision open the same editor on their own page, where Close reads Cancel, a section with no entries starts off, and a save opens the saved resume. With no name, headline or entries in the profile, New Resume says to add profile details first and links to Profile.
- **Form footer:** actions right-aligned, Cancel (ghost) before the primary action, above a top hairline. On mobile they stack full-width in the same order.

## Navigation & Plain-HTTP LAN Rules
- **Member Nav:** `Profile` | `Documents` | `API Tokens` | Theme Toggle | User Menu (`Change Password`, `Sign Out`).
- **Admin Nav (Strictly Isolated):** `Users` | Theme Toggle | User Menu (`Change Password`, `Sign Out`). Admin never sees Profile, Documents, or API Tokens.
- **Plain-HTTP Secret Copy:** Show newly created API tokens, temporary passwords, and minimal MCP snippets in visible, selectable, read-only textareas on `code-surface`. Provide a select action and manual copy instructions for plain HTTP.
- **Direct PDF Downloads:** `Download PDF` uses a standard server-backed signed link (`/dl/<token>`) compatible with iOS Safari, desktop Chrome, and Firefox.

## Voice & Content
- **Tone:** Calm, factual, direct; zero marketing fluff or exclamation marks.
- **Capitalization:** Sentence case for body copy, hints, and banners; Title Case for primary button labels (`Sign In`, `Update Password`, `Create Token`) and field labels (`Current Password`, `New Password`).
- **Error & Empty States:** Plain-spoken guidance explaining what happened and what to do next (e.g., `"Need an account or password reset? Ask your household admin."`, `"This entry changed elsewhere. Reload to continue."`).

## Implementation & References
Use the semantic CSS tokens in Colors and implement interactions in Svelte 5. The private Stitch mockups and Jira attachments illustrate the look and layout. Keep the exports and their prototype assets outside the application build and served files.
