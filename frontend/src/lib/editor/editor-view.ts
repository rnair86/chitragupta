// What the resume editor shows: draft rows merged with the profile rows left off, each value taken
// from the text a save would use (the override, else the base revision or the live profile).
import type { ApiError, FieldDefinition, ProfileData, ProfileEntry } from '#lib/api/client.ts';
import { formatDateRange } from '../profile/definition-form.ts';
import { entryHeading, entrySubtitle } from '../profile/entry-display.ts';
import {
  applyEdit,
  baseEntry,
  baseSection,
  canClearOverride,
  contactNeedsRefresh,
  entryNeedsRefresh,
  highlightsOf,
  introductionNeedsRefresh,
  keptHighlights,
  liveEntry,
  liveSection,
  openRevision,
  type PartialTheme,
  titleNeedsRefresh,
  type ContentEntry,
  type ContentSection,
  type Draft,
  type DraftEntry,
  type DraftSection,
  type DraftState,
  type Edit,
  type Override,
  type ResumeContent
} from './draft-state.ts';
import { contactOf, resolveIntroduction } from './profile-changes.ts';
import type { SaveBody } from './request-builder.ts';
import type { DraftRecord } from '../drafts/storage.ts';

export type Value = {
  value: string;
  overridden: boolean;
  // False when clearing the override would need profile text that no longer exists.
  canReset: boolean;
  error?: string;
};

export type Flag = Omit<Value, 'value' | 'error'> & { value: boolean };

export type FieldRow = Value & Pick<FieldDefinition, 'key' | 'label' | 'kind' | 'enum_values'>;

export type HighlightRow = Value & {
  id: string;
  selected: boolean;
  // A save would drop it: the entry is read from the profile, which no longer has it.
  removed: boolean;
  canMoveUp: boolean;
  canMoveDown: boolean;
};

type Row = {
  id: string;
  included: boolean;
  canMoveUp: boolean;
  canMoveDown: boolean;
  removed: boolean;
};

export type EntryRow = Row & {
  heading: string;
  subtitle: string;
  dates: string;
  compact?: Flag;
  featured?: Flag;
  fields: FieldRow[];
  highlights: HighlightRow[];
};

export type SectionRow = Row & {
  name: string;
  title: Value;
  hidden: boolean;
  entries: EntryRow[];
};

const OVERRIDABLE = new Set(['text', 'longtext', 'date', 'url', 'enum']);

const text = (value: unknown) => (typeof value === 'string' ? value : '');

function valueOf(
  state: DraftState,
  profile: ProfileData,
  target: Override,
  override: string | undefined,
  source: string
): Value {
  const overridden = override !== undefined;
  return {
    value: override ?? source,
    overridden,
    canReset: overridden && canClearOverride(state, profile, target)
  };
}

function flagOf(
  state: DraftState,
  profile: ProfileData,
  target: Override,
  override: boolean | undefined,
  source: boolean
): Flag {
  const overridden = override !== undefined;
  return {
    value: override ?? source,
    overridden,
    canReset: overridden && canClearOverride(state, profile, target)
  };
}

// Which of the included rows can trade places with a neighbour.
function moves<T extends { included: boolean }>(
  rows: T[]
): (T & Pick<Row, 'canMoveUp' | 'canMoveDown'>)[] {
  const first = rows.findIndex((r) => r.included);
  const last = rows.findLastIndex((r) => r.included);
  return rows.map((row, i) => ({
    ...row,
    canMoveUp: row.included && i > first,
    canMoveDown: row.included && i < last
  }));
}

type EntrySource = {
  data: Record<string, unknown>;
  display_style: string;
  is_featured: boolean;
};

// The values before any override: live when a save would read the profile, else as the base took
// them. An entry the profile no longer has falls back to the base, and to nothing when a save since
// has left it out of the base too.
function entrySource(
  state: DraftState,
  draft: DraftEntry | undefined,
  base: ContentEntry | undefined,
  live: ProfileEntry | undefined
): EntrySource {
  if (live && (!draft || !base || entryNeedsRefresh(state, draft))) return live;
  if (!base) return { data: {}, display_style: 'full', is_featured: false };
  const taken = new Map(base.source?.highlights?.map((h) => [h.id, h.text]));
  return {
    data: {
      ...base.data,
      ...base.source?.fields,
      highlights: highlightsOf(base.data).map((h) => ({ ...h, text: taken.get(h.id) ?? h.text }))
    },
    display_style: base.source?.display_style ?? base.display_style,
    is_featured: base.source?.is_featured ?? base.is_featured
  };
}

function highlightRows(
  state: DraftState,
  profile: ProfileData,
  draft: DraftEntry,
  source: EntrySource,
  base: ContentEntry | undefined,
  live: ProfileEntry | undefined
): HighlightRow[] {
  const known = new Map(
    [
      ...highlightsOf(base?.data ?? {}),
      ...highlightsOf(live?.data ?? {}),
      ...highlightsOf(source.data)
    ].map((h) => [h.id, h.text])
  );
  const off = [...known.keys()].filter((id) => !draft.highlightIds.includes(id));
  const last = draft.highlightIds.length - 1;
  const kept = keptHighlights(state, profile, draft);
  // The order a save sends, which is what a move has to change.
  const sent = draft.highlightIds.filter(kept);
  return [...draft.highlightIds, ...off].map((id, i) => {
    const removed = !kept(id);
    const selected = i <= last && !removed;
    const row = valueOf(
      state,
      profile,
      { kind: 'highlight', entryId: draft.id, highlightId: id },
      draft.highlights[id],
      known.get(id) ?? ''
    );
    return {
      ...row,
      ...(selected && row.value.trim() === '' && { error: 'A highlight cannot be empty.' }),
      id,
      selected,
      removed,
      canMoveUp: selected && sent.indexOf(id) > 0,
      canMoveDown: selected && sent.indexOf(id) < sent.length - 1
    };
  });
}

function entryRow(
  state: DraftState,
  profile: ProfileData,
  entryType: string,
  id: string,
  draft: DraftEntry | undefined
): Omit<EntryRow, 'canMoveUp' | 'canMoveDown'> {
  const base = baseEntry(state, id);
  const live = liveEntry(profile, id)?.entry;
  const source = entrySource(state, draft, base, live);
  const data = { ...source.data, ...draft?.fields };
  const definitions =
    profile.field_definitions.find((d) => d.entry_type === entryType)?.fields ?? [];
  const included = draft?.included ?? false;
  const row = {
    id,
    included,
    removed: !live,
    heading: entryHeading(data),
    subtitle: entrySubtitle(data),
    dates: formatDateRange(entryType, data),
    fields: [] as FieldRow[],
    highlights: [] as HighlightRow[]
  };
  if (!draft || !included) return row;

  row.fields = definitions
    .filter((f) => OVERRIDABLE.has(f.kind))
    .map(({ key, label, kind, enum_values, required }) => {
      const value = valueOf(
        state,
        profile,
        { kind: 'field', entryId: id, key },
        draft.fields[key],
        text(source.data[key])
      );
      return {
        ...value,
        ...(required && value.value.trim() === '' && { error: `${label} is required.` }),
        key,
        label,
        kind,
        enum_values
      };
    });
  if (definitions.some((f) => f.kind === 'highlights')) {
    row.highlights = highlightRows(state, profile, draft, source, base, live);
  }
  return {
    ...row,
    ...((entryType === 'work' || entryType === 'volunteer') && {
      compact: flagOf(
        state,
        profile,
        { kind: 'display_style', entryId: id },
        draft.displayStyle && draft.displayStyle === 'compact',
        source.display_style === 'compact'
      )
    }),
    ...(entryType === 'skill' && {
      featured: flagOf(
        state,
        profile,
        { kind: 'is_featured', entryId: id },
        draft.isFeatured,
        source.is_featured
      )
    })
  };
}

function sectionRow(
  state: DraftState,
  profile: ProfileData,
  id: string,
  draft: DraftSection | undefined,
  held: Set<string>
): Omit<SectionRow, 'canMoveUp' | 'canMoveDown'> {
  const base = baseSection(state, id);
  const live = liveSection(profile, id);
  const entryType = live?.entry_type ?? base?.entry_type ?? '';
  const frozen = base?.source?.title ?? base?.title;
  const source =
    draft && base && !titleNeedsRefresh(state, draft) ? frozen : (live?.title ?? frozen);
  const gone = !live && !base;
  const title = valueOf(
    state,
    profile,
    { kind: 'title', sectionId: id },
    draft?.title,
    source ?? ''
  );
  const included = draft?.included ?? false;
  // An unchecked row that neither side has any more has nothing to show or send.
  const drafted = (draft?.entries ?? []).filter(
    (e) => e.included || baseEntry(state, e.id) || liveEntry(profile, e.id)
  );
  const extras = (live?.entries ?? []).filter((e) => !held.has(e.id));
  const entries = !included
    ? []
    : [
        ...drafted.map((e) => entryRow(state, profile, entryType, e.id, e)),
        ...extras.map((e) => entryRow(state, profile, entryType, e.id, undefined))
      ];
  return {
    id,
    name: title.value || (gone ? 'removed section' : ''),
    title: {
      ...title,
      ...(title.value.trim() === '' && { error: 'A section title cannot be empty.' })
    },
    hidden: live?.is_hidden ?? false,
    removed: !live,
    included,
    entries: moves(entries)
  };
}

export function editorRows(state: DraftState, profile: ProfileData): SectionRow[] {
  const { sections } = state.draft;
  const drafted = new Set(sections.map((s) => s.id));
  const held = new Set(sections.flatMap((s) => s.entries.map((e) => e.id)));
  const shown = sections.filter(
    (s) => s.included || baseSection(state, s.id) || liveSection(profile, s.id)
  );
  return moves([
    ...shown.map((s) => sectionRow(state, profile, s.id, s, held)),
    ...profile.sections
      .filter((s) => !drafted.has(s.id))
      .map((s) => sectionRow(state, profile, s.id, undefined, held))
  ]);
}

export function introductionValues(state: DraftState, profile: ProfileData) {
  const { base, draft } = state;
  const live = resolveIntroduction(profile, draft.summaryVariantId);
  const taken =
    base && !introductionNeedsRefresh(state)
      ? base.basics
      : { headline: live?.headline, summary: live?.summary, source: undefined };
  return {
    // The selected variant is no longer in the profile.
    missingVariant: !live,
    headline: valueOf(
      state,
      profile,
      { kind: 'headline' },
      draft.headline,
      taken.source?.headline ?? taken.headline ?? ''
    ),
    summary: valueOf(
      state,
      profile,
      { kind: 'summary' },
      draft.summary,
      taken.source?.summary ?? taken.summary ?? ''
    )
  };
}

// Nothing to build a resume from: no name, no headline and no entries.
export function isEmptyProfile({ basics, sections }: ProfileData): boolean {
  return (
    basics.name.trim() === '' &&
    basics.title.trim() === '' &&
    sections.every((s) => s.entries.length === 0)
  );
}

export function titleError(title: string): string | undefined {
  return title.trim() === '' ? 'Title is required.' : undefined;
}

// Whether anything on screen would be refused.
export function hasErrors(state: DraftState, rows: SectionRow[]): boolean {
  return (
    titleError(state.draft.metadata.title) !== undefined ||
    rows.some(
      (section) =>
        section.included &&
        (section.title.error !== undefined ||
          section.entries.some(
            (entry) =>
              entry.included && [...entry.fields, ...entry.highlights].some((value) => value.error)
          ))
    )
  );
}

// Typing in one box is a single undo step: a merged edit keeps the history from before it.
export function editDraft(
  state: DraftState,
  edit: Edit,
  profile: ProfileData,
  merge = false
): DraftState {
  const next = applyEdit(state, edit, profile);
  return merge && next !== state ? { ...next, past: state.past } : next;
}

// Several edits made by one press are one undo step.
export function editAll(state: DraftState, edits: Edit[], profile: ProfileData): DraftState {
  return edits.reduce((next, edit, i) => editDraft(next, edit, profile, i > 0), state);
}

// Moves the editor onto the revision a save created. With nothing edited since, the draft is
// reopened from it; newer edits stay, now measured against it.
export function afterSave(
  state: DraftState,
  saved: {
    documentId: string;
    version: number;
    content: ResumeContent;
    jdText: string;
    themeOverrides?: PartialTheme;
    templateVersion?: number;
    // The save carried a job description of the member's.
    jdSent?: boolean;
  },
  unchanged: boolean
): DraftState {
  const opened = openRevision({ operation: 'append', ...saved });
  if (unchanged) return { ...opened, draftGeneration: state.draftGeneration };
  // The head's job description may have moved under a stale save. Where the member had not edited
  // it, here or in the undo history, the old one would read as an edit and be saved back.
  const rebase = (draft: Draft): Draft => ({
    ...draft,
    // A new resume names no template version until its first save gives it one.
    ...(draft.templateVersion === undefined &&
      saved.templateVersion !== undefined && { templateVersion: saved.templateVersion }),
    ...(!saved.jdSent &&
      draft.metadata.jdText === state.saved.metadata.jdText && {
        metadata: { ...draft.metadata, jdText: saved.jdText }
      })
  });
  return {
    ...state,
    draft: rebase(state.draft),
    past: state.past.map(rebase),
    future: state.future.map(rebase),
    operation: 'append',
    documentId: saved.documentId,
    sourceDocumentId: null,
    baseVersion: saved.version,
    expectedVersion: saved.version,
    base: saved.content,
    saved: opened.draft
  };
}

// Names the unit a refused save points at, for example `content.sections[0].entries[1]`.
export function describeUnit(
  field: string,
  body: Pick<SaveBody, 'content'> | null,
  rows: SectionRow[]
): string {
  if (field === 'content.basics.contact') return 'Contact details';
  if (field === 'content.basics.introduction') return 'Introduction';
  const match = /^content\.sections\[(\d+)\](?:\.entries\[(\d+)\])?/.exec(field);
  if (!match) return field;
  const [, i, j] = match;
  // A unit that was never sent is named by its place among the included rows.
  const included = rows.filter((s) => s.included);
  const sent = body?.content.sections[Number(i)];
  const section = sent ? rows.find((s) => s.id === sent.section_id) : included[Number(i)];
  if (!section) return field;
  if (j === undefined) return `Section "${section.name}"`;
  const sentId = sent?.entries[Number(j)]?.entry_id;
  const entry = sentId
    ? section.entries.find((e) => e.id === sentId)
    : section.entries.filter((e) => e.included)[Number(j)];
  if (!entry) return field;
  return `${section.name}: ${[entry.heading, entry.subtitle].filter(Boolean).join(' · ')}`;
}

export function isSourceConflict(status: number, error: ApiError | undefined): boolean {
  return status === 409 && (error?.details?.some((d) => d.field?.startsWith('content.')) ?? false);
}

export function isStaleVersion(status: number, error: ApiError | undefined): boolean {
  return status === 409 && error?.details?.[0]?.field === 'expected_version';
}

// The entry as a save would freeze it. Null when it has neither a profile source nor a base copy,
// which a save refuses.
function entryContent(
  state: DraftState,
  profile: ProfileData,
  draft: DraftEntry
): ContentEntry | null {
  const base = baseEntry(state, draft.id);
  const found = liveEntry(profile, draft.id)?.entry;
  if (!base && !found) return null;
  const source = entrySource(state, draft, base, found);
  const kept = keptHighlights(state, profile, draft);
  const texts = new Map(
    [
      ...highlightsOf(base?.data ?? {}),
      ...highlightsOf(found?.data ?? {}),
      ...highlightsOf(source.data)
    ].map((h) => [h.id, h.text])
  );
  const selected = draft.highlightIds.filter(kept);
  const worded = selected
    .filter((id) => id in draft.highlights)
    .map((id) => ({ id, text: draft.highlights[id] }));
  const overrides = {
    ...(Object.keys(draft.fields).length > 0 && { fields: draft.fields }),
    ...(worded.length > 0 && { highlights: worded }),
    ...(draft.displayStyle !== undefined && { display_style: draft.displayStyle }),
    ...(draft.isFeatured !== undefined && { is_featured: draft.isFeatured })
  };
  const data: Record<string, unknown> = { ...source.data, ...draft.fields };
  if (Array.isArray(source.data.highlights)) {
    data.highlights = selected.map((id) => ({
      id,
      text: draft.highlights[id] ?? texts.get(id) ?? ''
    }));
  }
  return {
    entry_id: draft.id,
    entry_version: base?.entry_version ?? 0,
    display_style: draft.displayStyle ?? source.display_style,
    is_featured: draft.isFeatured ?? source.is_featured,
    ...(Object.keys(overrides).length > 0 && { overrides }),
    data
  };
}

function sectionContent(
  state: DraftState,
  profile: ProfileData,
  draft: DraftSection
): ContentSection {
  const base = baseSection(state, draft.id);
  const found = liveSection(profile, draft.id);
  const frozen = base?.source?.title ?? base?.title;
  const source = base && !titleNeedsRefresh(state, draft) ? frozen : (found?.title ?? frozen);
  return {
    section_id: draft.id,
    slug: base?.slug ?? found?.slug ?? '',
    title: draft.title ?? source ?? '',
    entry_type: base?.entry_type ?? found?.entry_type ?? '',
    ...(draft.title !== undefined && { overrides: { title: draft.title } }),
    entries: draft.entries
      .filter((entry) => entry.included)
      .map((entry) => entryContent(state, profile, entry))
      .filter((entry) => entry !== null)
  };
}

// The draft as the revision a save would create, for comparing it with a saved one.
export function draftContent(state: DraftState, profile: ProfileData): ResumeContent {
  const { base, draft } = state;
  const { title, company, role } = draft.metadata;
  const { headline, summary } = introductionValues(state, profile);
  const overrides = {
    ...(draft.headline !== undefined && { headline: draft.headline }),
    ...(draft.summary !== undefined && { summary: draft.summary })
  };
  const contact = contactNeedsRefresh(state) ? contactOf(profile.basics) : contactOf(base!.basics);
  return {
    content_schema_version: 1,
    document: { title, company, role },
    basics: {
      ...contact,
      headline: headline.value,
      summary: summary.value,
      ...(Object.keys(overrides).length > 0 && { overrides })
    },
    sections: draft.sections
      .filter((section) => section.included)
      .map((section) => sectionContent(state, profile, section))
  };
}

// The job description of an append draft that does not record what it was opened on, when the head
// has moved on and differs: it may be the member's edit or only the old one.
export function unprovenJdText(
  record: DraftRecord,
  view: { document: { version: number; jd_text: string } }
): string | null {
  const { operation, opened_jd_text, base_version, metadata, pending_request } = record;
  const sent = pending_request?.body.jd_text !== undefined || pending_request?.unsaved_jd_text;
  const unproven =
    operation === 'append' &&
    opened_jd_text === undefined &&
    !sent &&
    view.document.version > base_version! &&
    metadata.jdText !== view.document.jd_text;
  return unproven ? metadata.jdText : null;
}
