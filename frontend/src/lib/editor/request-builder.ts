// Builds the body of a browser create, copy or append (rest-routes.md 10.3 and 10.5). Every
// expected_* value is the live profile the editor has loaded, which the server compares before it
// freezes anything.
import type { ProfileBasics, ProfileData, ProfileEntry } from '#lib/api/client.ts';
import {
  baseEntry,
  contactNeedsRefresh,
  entryNeedsRefresh,
  highlightsOf,
  introductionNeedsRefresh,
  isStale,
  liveEntry,
  liveSection,
  titleNeedsRefresh,
  type DisplayStyle,
  type DraftEntry,
  type DraftState,
  type Highlight,
  type Operation
} from './draft-state.ts';
import { contactOf, resolveIntroduction, type Introduction } from './profile-changes.ts';

export type EntryRequest = {
  entry_id: string;
  refresh: boolean;
  expected_entry?: Pick<ProfileEntry, 'display_style' | 'is_featured' | 'data'>;
  highlight_ids?: string[];
  display_style?: DisplayStyle;
  is_featured?: boolean;
  field_overrides?: Record<string, string>;
  highlight_overrides?: Highlight[];
};

export type SectionRequest = {
  section_id: string;
  refresh_title: boolean;
  expected_section_title?: string;
  title_override?: string;
  entries: EntryRequest[];
};

export type DraftContent = {
  basics: {
    refresh_contact: boolean;
    expected_contact?: Pick<
      ProfileBasics,
      'name' | 'email' | 'phone' | 'location' | 'links' | 'custom'
    >;
    summary_variant_id?: string;
    refresh_introduction: boolean;
    expected_introduction?: Introduction;
    headline_override?: string;
    summary_override?: string;
  };
  sections: SectionRequest[];
};

export type SaveBody = {
  request_key: string;
  base_version?: number;
  expected_version?: number;
  title: string;
  company: string;
  role: string;
  jd_text?: string;
  content: DraftContent;
};

export type SaveRequest = {
  operation: Operation;
  // The document the route names: the target of an append, the source of a copy.
  documentId: string | null;
  body: SaveBody;
  // A stale save cannot carry a job description, so an edit to it stays in the draft.
  unsavedJdText: boolean;
};

export type BuildResult =
  | ({ ok: true } & SaveRequest)
  // Units that need live text whose profile source is gone, as the server names them.
  | { ok: false; missing: string[] };

function hasHighlights(profile: ProfileData, entryType: string): boolean {
  return profile.field_definitions.some(
    (d) => d.entry_type === entryType && d.fields.some((f) => f.kind === 'highlights')
  );
}

// Null when the entry has to be read from the profile and is no longer there.
function entryRequest(
  state: DraftState,
  profile: ProfileData,
  entry: DraftEntry
): EntryRequest | null {
  const refresh = entryNeedsRefresh(state, entry);
  const base = baseEntry(state, entry.id);
  const out: EntryRequest = { entry_id: entry.id, refresh };
  let selected = entry.highlightIds;

  if (refresh) {
    const live = liveEntry(profile, entry.id);
    if (!live) return null;
    const { display_style, is_featured, data } = live.entry;
    out.expected_entry = { display_style, is_featured, data };
    const ids = new Set(highlightsOf(data).map((h) => h.id));
    selected = selected.filter((id) => ids.has(id));
    // A refreshed entry states its selection: omitting it would not mean "as carried".
    if (hasHighlights(profile, live.section.entry_type)) out.highlight_ids = selected;
  } else {
    const carried = highlightsOf(base!.data).map((h) => h.id);
    if (selected.join() !== carried.join()) out.highlight_ids = selected;
  }

  if (entry.displayStyle !== undefined) out.display_style = entry.displayStyle;
  if (entry.isFeatured !== undefined) out.is_featured = entry.isFeatured;
  if (Object.keys(entry.fields).length > 0) out.field_overrides = entry.fields;
  const overrides = selected
    .filter((id) => id in entry.highlights)
    .map((id) => ({ id, text: entry.highlights[id] }));
  if (overrides.length > 0) out.highlight_overrides = overrides;
  return out;
}

export function buildSaveRequest(
  state: DraftState,
  profile: ProfileData,
  requestKey: string
): BuildResult {
  const { draft, operation } = state;
  const missing: string[] = [];

  const basics: DraftContent['basics'] = {
    refresh_contact: contactNeedsRefresh(state),
    refresh_introduction: introductionNeedsRefresh(state)
  };
  if (basics.refresh_contact) basics.expected_contact = contactOf(profile.basics);
  if (draft.summaryVariantId !== undefined) basics.summary_variant_id = draft.summaryVariantId;
  if (basics.refresh_introduction) {
    const live = resolveIntroduction(profile, draft.summaryVariantId);
    if (live) basics.expected_introduction = live;
    else missing.push('content.basics.introduction');
  }
  if (draft.headline !== undefined) basics.headline_override = draft.headline;
  if (draft.summary !== undefined) basics.summary_override = draft.summary;

  const sections = draft.sections
    .filter((s) => s.included)
    .map((section, i) => {
      const out: SectionRequest = {
        section_id: section.id,
        refresh_title: titleNeedsRefresh(state, section),
        entries: []
      };
      if (out.refresh_title) {
        const live = liveSection(profile, section.id);
        if (live) out.expected_section_title = live.title;
        else missing.push(`content.sections[${i}].title`);
      }
      if (section.title !== undefined) out.title_override = section.title;
      section.entries
        .filter((e) => e.included)
        .forEach((entry, j) => {
          const request = entryRequest(state, profile, entry);
          if (request) out.entries.push(request);
          else missing.push(`content.sections[${i}].entries[${j}]`);
        });
      return out;
    });

  if (missing.length > 0) return { ok: false, missing };

  const { title, company, role, jdText } = draft.metadata;
  const stale = isStale(state);
  const jdChanged = jdText !== state.saved.metadata.jdText;
  // An append keeps the head's job description unless it is sent; create and copy start empty.
  const sendJd = operation === 'append' ? !stale && jdChanged : jdText !== '';
  const body: SaveBody = {
    request_key: requestKey,
    ...(state.baseVersion !== null && { base_version: state.baseVersion }),
    ...(state.expectedVersion !== null && { expected_version: state.expectedVersion }),
    title,
    company,
    role,
    ...(sendJd && { jd_text: jdText }),
    content: { basics, sections }
  };
  return {
    ok: true,
    operation,
    documentId: state.documentId ?? state.sourceDocumentId,
    body,
    unsavedJdText: stale && jdChanged
  };
}
