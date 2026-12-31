// The unsaved resume in the tailoring editor (rest-routes.md 10.3-10.4, resume-content.v1.md
// 2.3). A draft holds only the selection, the overrides and what the member asked to refresh.
// Profile text always comes from the base revision or the live profile, never from the draft.
// Every function returns a new state, or the given one when the edit is refused or changes nothing.
import type { ProfileData, ProfileEntry, ProfileSection } from '#lib/api/client.ts';
import { canonical } from '../history/diff.ts';

export type DisplayStyle = 'full' | 'compact';
export type Highlight = { id: string; text: string };

export type ContentEntry = {
  entry_id: string;
  entry_version: number;
  display_style: string;
  is_featured: boolean;
  overrides?: {
    display_style?: string;
    is_featured?: boolean;
    fields?: Record<string, string>;
    highlights?: Highlight[];
  };
  source?: ContentEntry['overrides'];
  data: Record<string, unknown>;
};

export type ContentSection = {
  section_id: string;
  section_version?: number;
  slug: string;
  title: string;
  entry_type: string;
  overrides?: { title?: string };
  source?: { title?: string };
  entries: ContentEntry[];
};

// A stored revision's content_json (resume-content.v1).
export type ResumeContent = {
  content_schema_version: number;
  document: { title: string; company: string; role: string };
  basics: {
    name: string;
    headline: string;
    email: string;
    phone: string;
    location: Record<string, string>;
    links: { label: string; url: string }[];
    custom: Record<string, unknown>;
    basics_version?: number;
    summary_variant_id?: string;
    summary?: string;
    overrides?: { headline?: string; summary?: string };
    source?: { headline?: string; summary?: string };
  };
  sections: ContentSection[];
};

export type Metadata = { title: string; company: string; role: string; jdText: string };

export type DraftEntry = {
  id: string;
  included: boolean;
  refresh: boolean;
  highlightIds: string[];
  displayStyle?: DisplayStyle;
  isFeatured?: boolean;
  fields: Record<string, string>;
  highlights: Record<string, string>;
};

export type DraftSection = {
  id: string;
  included: boolean;
  refreshTitle: boolean;
  title?: string;
  entries: DraftEntry[];
};

// template-data.v1.theme.schema.json: the complete theme, and the overrides a document holds.
export type Theme = {
  theme_version: 1;
  page: {
    paper: 'us-letter' | 'a4';
    margins_mm: { top: number; right: number; bottom: number; left: number };
  };
  fonts: { body: string; heading: string; size_pt: number };
  colors: { text: string; accent: string };
  layout: { company_grouping: boolean };
};

type DeepPartial<T> = { [K in keyof T]?: T[K] extends object ? DeepPartial<T[K]> : T[K] };
export type PartialTheme = DeepPartial<Omit<Theme, 'theme_version'>>;

// Every setting by its dotted name, as a refused save names it after `theme_overrides.`.
export type ThemeValues = {
  'page.paper': Theme['page']['paper'];
  'page.margins_mm.top': number;
  'page.margins_mm.right': number;
  'page.margins_mm.bottom': number;
  'page.margins_mm.left': number;
  'fonts.body': string;
  'fonts.heading': string;
  'fonts.size_pt': number;
  'colors.text': string;
  'colors.accent': string;
  'layout.company_grouping': boolean;
};
export type ThemeField = keyof ThemeValues;
export type ThemeSetting = {
  [F in ThemeField]: { field: F; value: ThemeValues[F] };
}[ThemeField];

export type Draft = {
  metadata: Metadata;
  themeOverrides: PartialTheme;
  // Undefined on a new resume, which takes the latest version.
  templateVersion?: number;
  refreshContact: boolean;
  refreshIntroduction: boolean;
  summaryVariantId?: string;
  headline?: string;
  summary?: string;
  sections: DraftSection[];
};

export type Operation = 'create' | 'copy' | 'append';

export type DraftState = {
  operation: Operation;
  documentId: string | null;
  sourceDocumentId: string | null;
  baseVersion: number | null;
  expectedVersion: number | null;
  base: ResumeContent | null;
  // The draft as opened; dirtiness is measured against it.
  saved: Draft;
  draft: Draft;
  past: Draft[];
  future: Draft[];
  draftGeneration: number;
};

// A missing value clears the override. An empty string is still an override.
export type Override =
  | { kind: 'headline' | 'summary'; value?: string }
  | { kind: 'title'; sectionId: string; value?: string }
  | { kind: 'display_style'; entryId: string; value?: DisplayStyle }
  | { kind: 'is_featured'; entryId: string; value?: boolean }
  | { kind: 'field'; entryId: string; key: string; value?: string }
  | { kind: 'highlight'; entryId: string; highlightId: string; value?: string };

export type Unit =
  | { unit: 'contact' | 'introduction' }
  | { unit: 'title'; sectionId: string }
  | { unit: 'entry'; entryId: string };

type Row = { sectionId: string; entryId?: string; highlightId?: string };

export type Edit =
  | { type: 'metadata'; changes: Partial<Metadata> }
  | { type: 'summaryVariant'; id?: string }
  | ({ type: 'override' } & Override)
  | ({ type: 'refresh' } & Unit)
  | ({ type: 'themeOverride' } & ThemeSetting)
  | { type: 'resetThemeOverride'; field: ThemeField }
  | { type: 'resetAllThemeOverrides' }
  | { type: 'templateVersion'; version: number }
  | ({ type: 'toggle'; on: boolean } & Row)
  | ({ type: 'move'; direction: 'up' | 'down' } & Row);

const HISTORY_LIMIT = 100;

export function liveSection(profile: ProfileData, id: string): ProfileSection | undefined {
  return profile.sections.find((s) => s.id === id);
}

// An entry is found wherever it now sits: a carried entry may have moved section.
export function liveEntry(
  profile: ProfileData,
  id: string
): { entry: ProfileEntry; section: ProfileSection } | undefined {
  for (const section of profile.sections) {
    const entry = section.entries.find((e) => e.id === id);
    if (entry) return { entry, section };
  }
  return undefined;
}

export function highlightsOf(data: Record<string, unknown>): Highlight[] {
  return Array.isArray(data.highlights) ? (data.highlights as Highlight[]) : [];
}

export function baseSection(state: DraftState, id: string): ContentSection | undefined {
  return state.base?.sections.find((s) => s.section_id === id);
}

export function baseEntry(state: DraftState, id: string): ContentEntry | undefined {
  return state.base?.sections.flatMap((s) => s.entries).find((e) => e.entry_id === id);
}

export function contactNeedsRefresh(state: DraftState): boolean {
  return !state.base || state.draft.refreshContact;
}

export function introductionNeedsRefresh(state: DraftState): boolean {
  const { base, draft } = state;
  if (!base || draft.refreshIntroduction) return true;
  const overrides = base.basics.overrides;
  return (
    draft.summaryVariantId !== base.basics.summary_variant_id ||
    (overrides?.headline !== undefined && draft.headline === undefined) ||
    (overrides?.summary !== undefined && draft.summary === undefined)
  );
}

export function titleNeedsRefresh(state: DraftState, section: DraftSection): boolean {
  const base = baseSection(state, section.id);
  if (!base || section.refreshTitle) return true;
  return base.overrides?.title !== undefined && section.title === undefined;
}

export function entryNeedsRefresh(state: DraftState, entry: DraftEntry): boolean {
  const base = baseEntry(state, entry.id);
  if (!base || entry.refresh) return true;
  const carried = new Set(highlightsOf(base.data).map((h) => h.id));
  if (entry.highlightIds.some((id) => !carried.has(id))) return true;
  const overrides = base.overrides;
  return (
    (overrides?.display_style !== undefined && entry.displayStyle === undefined) ||
    (overrides?.is_featured !== undefined && entry.isFeatured === undefined) ||
    Object.keys(overrides?.fields ?? {}).some((key) => !(key in entry.fields)) ||
    // A deselected highlight needs no live text, so only a selected one can be missing its override.
    (overrides?.highlights ?? []).some(
      (h) => entry.highlightIds.includes(h.id) && !(h.id in entry.highlights)
    )
  );
}

// Which highlights a save keeps. A refreshed entry is read from the profile, so one the profile
// no longer has is left off.
export function keptHighlights(
  state: DraftState,
  profile: ProfileData,
  entry: DraftEntry
): (id: string) => boolean {
  const live = liveEntry(profile, entry.id)?.entry;
  if (!live || !entryNeedsRefresh(state, entry)) return () => true;
  const ids = new Set(highlightsOf(live.data).map((h) => h.id));
  return (id) => ids.has(id);
}

export function canRefresh(state: DraftState, profile: ProfileData, unit: Unit): boolean {
  switch (unit.unit) {
    case 'contact':
      return true;
    case 'introduction': {
      const id = state.draft.summaryVariantId;
      return !id || profile.basics.summary_variants.some((v) => v.id === id);
    }
    case 'title':
      return liveSection(profile, unit.sectionId) !== undefined;
    case 'entry':
      return liveEntry(profile, unit.entryId) !== undefined;
  }
}

// Clearing an override the base revision holds pulls live text, so its source must still exist.
export function canClearOverride(
  state: DraftState,
  profile: ProfileData,
  target: Override
): boolean {
  switch (target.kind) {
    case 'headline':
    case 'summary':
      return (
        state.base?.basics.overrides?.[target.kind] === undefined ||
        canRefresh(state, profile, { unit: 'introduction' })
      );
    case 'title':
      return (
        baseSection(state, target.sectionId)?.overrides?.title === undefined ||
        canRefresh(state, profile, { unit: 'title', sectionId: target.sectionId })
      );
    default: {
      const overrides = baseEntry(state, target.entryId)?.overrides;
      const carried =
        target.kind === 'field'
          ? overrides?.fields?.[target.key]
          : target.kind === 'highlight'
            ? overrides?.highlights?.find((h) => h.id === target.highlightId)
            : overrides?.[target.kind];
      return (
        carried === undefined ||
        canRefresh(state, profile, { unit: 'entry', entryId: target.entryId })
      );
    }
  }
}

function newState(
  fields: Pick<
    DraftState,
    'operation' | 'documentId' | 'sourceDocumentId' | 'baseVersion' | 'expectedVersion' | 'base'
  >,
  draft: Draft
): DraftState {
  return { ...fields, saved: draft, draft, past: [], future: [], draftGeneration: 0 };
}

function freshEntry(entry: ProfileEntry): DraftEntry {
  return {
    id: entry.id,
    included: true,
    refresh: false,
    highlightIds: highlightsOf(entry.data).map((h) => h.id),
    fields: {},
    highlights: {}
  };
}

function freshSection(section: ProfileSection, entries: ProfileEntry[]): DraftSection {
  return {
    id: section.id,
    included: true,
    refreshTitle: false,
    entries: entries.map(freshEntry)
  };
}

export function createDraft(profile: ProfileData, metadata: Partial<Metadata> = {}): DraftState {
  return newState(
    {
      operation: 'create',
      documentId: null,
      sourceDocumentId: null,
      baseVersion: null,
      expectedVersion: null,
      base: null
    },
    {
      metadata: { title: '', company: '', role: '', jdText: '', ...metadata },
      themeOverrides: {},
      refreshContact: false,
      refreshIntroduction: false,
      // An included section prints its heading even with no entries, so an empty one starts off.
      sections: profile.sections
        .filter((s) => !s.is_hidden)
        .map((s) => ({ ...freshSection(s, s.entries), included: s.entries.length > 0 }))
    }
  );
}

function carriedEntry(entry: ContentEntry): DraftEntry {
  const overrides = entry.overrides;
  return {
    id: entry.entry_id,
    included: true,
    refresh: false,
    highlightIds: highlightsOf(entry.data).map((h) => h.id),
    ...(overrides?.display_style !== undefined && {
      displayStyle: overrides.display_style as DisplayStyle
    }),
    ...(overrides?.is_featured !== undefined && { isFeatured: overrides.is_featured }),
    fields: { ...overrides?.fields },
    highlights: Object.fromEntries((overrides?.highlights ?? []).map((h) => [h.id, h.text]))
  };
}

// `documentId` and `version` name the revision opened, and `themeOverrides` and `templateVersion`
// are that revision's own. A copy carries nothing from the source head's job description, so its
// caller leaves `jdText` out.
export function openRevision(options: {
  operation: 'append' | 'copy';
  documentId: string;
  version: number;
  content: ResumeContent;
  jdText?: string;
  themeOverrides?: PartialTheme;
  templateVersion?: number;
}): DraftState {
  const { operation, documentId, version, content, jdText = '' } = options;
  const { themeOverrides = {}, templateVersion } = options;
  const append = operation === 'append';
  const { headline, summary } = content.basics.overrides ?? {};
  const variant = content.basics.summary_variant_id;
  return newState(
    {
      operation,
      documentId: append ? documentId : null,
      sourceDocumentId: append ? null : documentId,
      baseVersion: version,
      expectedVersion: append ? version : null,
      base: content
    },
    {
      metadata: { ...content.document, jdText },
      themeOverrides,
      ...(templateVersion !== undefined && { templateVersion }),
      refreshContact: false,
      refreshIntroduction: false,
      ...(variant !== undefined && { summaryVariantId: variant }),
      ...(headline !== undefined && { headline }),
      ...(summary !== undefined && { summary }),
      sections: content.sections.map((section) => ({
        id: section.section_id,
        included: true,
        refreshTitle: false,
        ...(section.overrides?.title !== undefined && { title: section.overrides.title }),
        entries: section.entries.map(carriedEntry)
      }))
    }
  );
}

// The head version a save must match. Ahead of the base it makes the save a stale one.
export function withExpectedVersion(state: DraftState, version: number): DraftState {
  return { ...state, expectedVersion: version };
}

export function isStale(state: DraftState): boolean {
  return (
    state.baseVersion !== null &&
    state.expectedVersion !== null &&
    state.baseVersion < state.expectedVersion
  );
}

// Only what a save would send: rows toggled off do not count.
function selection(draft: Draft): string {
  return canonical({
    ...draft,
    sections: draft.sections
      .filter((s) => s.included)
      .map((s) => ({ ...s, entries: s.entries.filter((e) => e.included) }))
  });
}

export function isDirty(state: DraftState): boolean {
  return selection(state.draft) !== selection(state.saved);
}

function set<T extends object, K extends keyof T>(target: T, key: K, value: T[K] | undefined): T {
  const next = { ...target };
  if (value === undefined) delete next[key];
  else next[key] = value;
  return next;
}

function withSection(
  draft: Draft,
  id: string,
  change: (section: DraftSection) => DraftSection
): Draft {
  return { ...draft, sections: draft.sections.map((s) => (s.id === id ? change(s) : s)) };
}

function withEntry(draft: Draft, id: string, change: (entry: DraftEntry) => DraftEntry): Draft {
  return {
    ...draft,
    sections: draft.sections.map((section) => ({
      ...section,
      entries: section.entries.map((e) => (e.id === id ? change(e) : e))
    }))
  };
}

function findEntry(draft: Draft, id: string): DraftEntry | undefined {
  return draft.sections.flatMap((s) => s.entries).find((e) => e.id === id);
}

function override(draft: Draft, change: Override): Draft {
  switch (change.kind) {
    case 'headline':
    case 'summary':
      return set(draft, change.kind, change.value);
    case 'title':
      return withSection(draft, change.sectionId, (s) => set(s, 'title', change.value));
    case 'display_style':
      return withEntry(draft, change.entryId, (e) => set(e, 'displayStyle', change.value));
    case 'is_featured':
      return withEntry(draft, change.entryId, (e) => set(e, 'isFeatured', change.value));
    case 'field':
      return withEntry(draft, change.entryId, (e) => ({
        ...e,
        fields: set(e.fields, change.key, change.value)
      }));
    case 'highlight':
      return withEntry(draft, change.entryId, (e) => ({
        ...e,
        highlights: set(e.highlights, change.highlightId, change.value)
      }));
  }
}

type Tree = Record<string, unknown>;

// Sets or, with no value, removes the leaf at `path`, dropping any group left empty.
function withPath(tree: Tree, [key, ...rest]: string[], value: unknown): Tree {
  const child = rest.length ? withPath((tree[key] ?? {}) as Tree, rest, value) : value;
  const next = { ...tree };
  const emptied = rest.length > 0 && Object.keys(child as Tree).length === 0;
  if (child === undefined || emptied) delete next[key];
  else next[key] = child;
  return next;
}

function themeAt(draft: Draft, field: ThemeField, value: unknown): Draft {
  return { ...draft, themeOverrides: withPath(draft.themeOverrides, field.split('.'), value) };
}

export function setThemeOverride(draft: Draft, { field, value }: ThemeSetting): Draft {
  return themeAt(draft, field, value);
}

export function resetThemeOverride(draft: Draft, field: ThemeField): Draft {
  return themeAt(draft, field, undefined);
}

export function resetAllThemeOverrides(draft: Draft): Draft {
  return { ...draft, themeOverrides: {} };
}

export function setTemplateVersion(draft: Draft, templateVersion: number): Draft {
  return { ...draft, templateVersion };
}

function refresh(draft: Draft, profile: ProfileData, unit: Unit): Draft {
  switch (unit.unit) {
    case 'contact':
      return { ...draft, refreshContact: true };
    case 'introduction':
      return { ...draft, refreshIntroduction: true };
    case 'title':
      return withSection(draft, unit.sectionId, (s) => ({ ...s, refreshTitle: true }));
    case 'entry': {
      const live = liveEntry(profile, unit.entryId)!;
      const ids = new Set(highlightsOf(live.entry.data).map((h) => h.id));
      return withEntry(draft, unit.entryId, (e) => ({
        ...e,
        refresh: true,
        highlightIds: e.highlightIds.filter((id) => ids.has(id)),
        highlights: Object.fromEntries(Object.entries(e.highlights).filter(([id]) => ids.has(id)))
      }));
    }
  }
}

// Adds a section, or an entry under its section, that the draft does not hold yet.
function add(draft: Draft, profile: ProfileData, row: Row): Draft {
  const live = liveSection(profile, row.sectionId);
  if (!live) return draft;
  const absent = (entry: ProfileEntry) => !findEntry(draft, entry.id);
  if (row.entryId === undefined) {
    return {
      ...draft,
      sections: [...draft.sections, freshSection(live, live.entries.filter(absent))]
    };
  }
  const entry = live.entries.find((e) => e.id === row.entryId);
  if (!entry || !absent(entry)) return draft;
  return withSection(draft, row.sectionId, (s) => ({
    ...s,
    entries: [...s.entries, freshEntry(entry)]
  }));
}

function toggle(state: DraftState, profile: ProfileData, row: Row, on: boolean): Draft {
  const { draft } = state;
  const section = draft.sections.find((s) => s.id === row.sectionId);
  if (row.entryId === undefined) {
    if (!section) return on ? add(draft, profile, row) : draft;
    return withSection(draft, row.sectionId, (s) => ({ ...s, included: on }));
  }
  const entry = section?.entries.find((e) => e.id === row.entryId);
  if (!entry) return on && section ? add(draft, profile, row) : draft;
  const { highlightId } = row;
  if (highlightId === undefined) {
    return withEntry(draft, entry.id, (e) => ({ ...e, included: on }));
  }
  if (entry.highlightIds.includes(highlightId) === on) return draft;
  if (on) {
    const base = baseEntry(state, entry.id);
    const known = [
      ...highlightsOf(base?.data ?? {}),
      ...highlightsOf(liveEntry(profile, entry.id)?.entry.data ?? {})
    ];
    if (!known.some((h) => h.id === highlightId)) return draft;
  }
  return withEntry(draft, entry.id, (e) => ({
    ...e,
    highlightIds: on
      ? [...e.highlightIds, highlightId]
      : e.highlightIds.filter((id) => id !== highlightId)
  }));
}

// Trades places with the nearest shown neighbour.
function swap<T>(
  rows: T[],
  index: number,
  direction: 'up' | 'down',
  shown: (row: T) => boolean
): T[] {
  if (index < 0) return rows;
  const step = direction === 'up' ? -1 : 1;
  let other = index + step;
  while (rows[other] !== undefined && !shown(rows[other])) other += step;
  if (rows[other] === undefined) return rows;
  const next = [...rows];
  [next[index], next[other]] = [next[other], next[index]];
  return next;
}

function move(state: DraftState, profile: ProfileData, row: Row, direction: 'up' | 'down'): Draft {
  const { draft } = state;
  const { sectionId, entryId, highlightId } = row;
  const included = (item: { included: boolean }) => item.included;
  if (entryId === undefined) {
    const index = draft.sections.findIndex((s) => s.id === sectionId);
    return { ...draft, sections: swap(draft.sections, index, direction, included) };
  }
  if (highlightId === undefined) {
    return withSection(draft, sectionId, (s) => ({
      ...s,
      entries: swap(
        s.entries,
        s.entries.findIndex((e) => e.id === entryId),
        direction,
        included
      )
    }));
  }
  return withEntry(draft, entryId, (e) => ({
    ...e,
    highlightIds: swap(
      e.highlightIds,
      e.highlightIds.indexOf(highlightId),
      direction,
      keptHighlights(state, profile, e)
    )
  }));
}

function reduce(state: DraftState, edit: Edit, profile: ProfileData): Draft {
  const { draft } = state;
  switch (edit.type) {
    case 'metadata':
      return { ...draft, metadata: { ...draft.metadata, ...edit.changes } };
    case 'summaryVariant':
      return set(draft, 'summaryVariantId', edit.id);
    case 'override':
      if (edit.value === undefined && !canClearOverride(state, profile, edit)) return draft;
      return override(draft, edit);
    case 'refresh':
      return canRefresh(state, profile, edit) ? refresh(draft, profile, edit) : draft;
    case 'themeOverride':
      return setThemeOverride(draft, edit);
    case 'resetThemeOverride':
      return resetThemeOverride(draft, edit.field);
    case 'resetAllThemeOverrides':
      return resetAllThemeOverrides(draft);
    case 'templateVersion':
      // A new resume cannot name a version (rest-routes.md 11.3).
      return state.base ? setTemplateVersion(draft, edit.version) : draft;
    case 'toggle':
      return toggle(state, profile, edit, edit.on);
    case 'move':
      return move(state, profile, edit, edit.direction);
  }
}

export function applyEdit(state: DraftState, edit: Edit, profile: ProfileData): DraftState {
  const draft = reduce(state, edit, profile);
  if (canonical(draft) === canonical(state.draft)) return state;
  return {
    ...state,
    draft,
    past: [...state.past, state.draft].slice(-HISTORY_LIMIT),
    future: [],
    draftGeneration: state.draftGeneration + 1
  };
}

export function undo(state: DraftState): DraftState {
  const draft = state.past.at(-1);
  if (!draft) return state;
  return {
    ...state,
    draft,
    past: state.past.slice(0, -1),
    future: [state.draft, ...state.future],
    draftGeneration: state.draftGeneration + 1
  };
}

export function redo(state: DraftState): DraftState {
  const [draft, ...future] = state.future;
  if (!draft) return state;
  return {
    ...state,
    draft,
    past: [...state.past, state.draft],
    future,
    draftGeneration: state.draftGeneration + 1
  };
}
