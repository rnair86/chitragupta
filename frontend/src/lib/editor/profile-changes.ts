// The editor's "Profile changes" list (resume-content.v1.md 2.4). It compares what the base
// revision took from the profile, before any override, with the live profile, using the server's
// canonical equality so a version bump with identical text is not a change. The one exception is
// highlightsNotInResume below.
import type { ProfileData, ProfileEntry } from '#lib/api/client.ts';
import { canonical, pruneWithCustom } from '../history/diff.ts';
import {
  baseEntry,
  baseSection,
  contactNeedsRefresh,
  entryNeedsRefresh,
  highlightsOf,
  introductionNeedsRefresh,
  liveEntry,
  liveSection,
  titleNeedsRefresh,
  type ContentEntry,
  type DraftEntry,
  type DraftState
} from './draft-state.ts';

export type Introduction = { headline: string; summary?: string };

export type EntryChange = {
  unit: 'entry';
  sectionId: string;
  entryId: string;
  removed: boolean;
  fields: string[];
  changedHighlights: string[];
  // Live highlights the saved revision does not hold. New or left off cannot be told apart, so
  // the editor says "not in this resume", never "added".
  highlightsNotInResume: string[];
  removedHighlights: string[];
};

export type ProfileChange =
  | { unit: 'contact'; fields: string[] }
  | { unit: 'introduction'; removed: boolean; fields: ('headline' | 'summary')[] }
  | { unit: 'title'; sectionId: string; removed: boolean }
  | EntryChange;

type ContactKey = 'name' | 'email' | 'phone' | 'location' | 'links' | 'custom';

export function contactOf<T extends Record<ContactKey, unknown>>(basics: T): Pick<T, ContactKey> {
  const { name, email, phone, location, links, custom } = basics;
  return { name, email, phone, location, links, custom } as Pick<T, ContactKey>;
}

// Null when the selected variant no longer exists.
export function resolveIntroduction(
  profile: ProfileData,
  variantId: string | undefined
): Introduction | null {
  const { title, summary_variants } = profile.basics;
  if (!variantId) return { headline: title };
  const variant = summary_variants.find((v) => v.id === variantId);
  if (!variant) return null;
  return {
    headline: variant.headline || title,
    ...(variant.summary && { summary: variant.summary })
  };
}

// The keys whose values differ once both sides drop absent values.
function differing(before: Record<string, unknown>, after: Record<string, unknown>): string[] {
  const a = pruneWithCustom(before);
  const b = pruneWithCustom(after);
  return [...new Set([...Object.keys(a), ...Object.keys(b)])]
    .filter((key) => canonical(a[key]) !== canonical(b[key]))
    .sort();
}

function entryChange(
  base: ContentEntry,
  draft: DraftEntry,
  live: ProfileEntry
): Omit<EntryChange, 'unit' | 'sectionId' | 'entryId' | 'removed'> {
  const { highlights: frozen, ...data } = base.data;
  const liveData = { ...live.data };
  delete liveData.highlights;
  const sourceText = new Map(base.source?.highlights?.map((h) => [h.id, h.text]));
  const liveText = new Map(highlightsOf(live.data).map((h) => [h.id, h.text]));
  const carried = highlightsOf({ highlights: frozen });
  const selected = carried.filter((h) => draft.highlightIds.includes(h.id));
  const carriedIds = new Set(carried.map((h) => h.id));

  const fields = differing({ ...data, ...base.source?.fields }, liveData);
  if ((base.source?.display_style ?? base.display_style) !== live.display_style) {
    fields.push('display_style');
  }
  if ((base.source?.is_featured ?? base.is_featured) !== live.is_featured) {
    fields.push('is_featured');
  }
  return {
    fields,
    changedHighlights: selected
      .filter((h) => liveText.has(h.id) && liveText.get(h.id) !== (sourceText.get(h.id) ?? h.text))
      .map((h) => h.id),
    // Listed only once the entry has changed, and then again after every later change.
    highlightsNotInResume:
      live.version === base.entry_version
        ? []
        : [...liveText.keys()].filter((id) => !carriedIds.has(id)),
    removedHighlights: selected.filter((h) => !liveText.has(h.id)).map((h) => h.id)
  };
}

// Units a save will resolve from the live profile anyway are not listed, unless their source is
// gone and the save would fail.
export function detectProfileChanges(state: DraftState, profile: ProfileData): ProfileChange[] {
  const { base, draft } = state;
  const changes: ProfileChange[] = [];

  if (base && !contactNeedsRefresh(state)) {
    const fields = differing(contactOf(base.basics), contactOf(profile.basics));
    if (fields.length > 0) changes.push({ unit: 'contact', fields });
  }

  const live = resolveIntroduction(profile, draft.summaryVariantId);
  if (!live) {
    changes.push({ unit: 'introduction', removed: true, fields: [] });
  } else if (base && !introductionNeedsRefresh(state)) {
    const { headline, summary = '', source } = base.basics;
    const fields: ('headline' | 'summary')[] = [];
    if ((source?.headline ?? headline) !== live.headline) fields.push('headline');
    if ((source?.summary ?? summary) !== (live.summary ?? '')) fields.push('summary');
    if (fields.length > 0) changes.push({ unit: 'introduction', removed: false, fields });
  }

  for (const section of draft.sections.filter((s) => s.included)) {
    const sectionId = section.id;
    const current = liveSection(profile, sectionId);
    if (!current) {
      changes.push({ unit: 'title', sectionId, removed: true });
    } else if (!titleNeedsRefresh(state, section)) {
      const frozen = baseSection(state, sectionId)!;
      if ((frozen.source?.title ?? frozen.title) !== current.title) {
        changes.push({ unit: 'title', sectionId, removed: false });
      }
    }

    for (const entry of section.entries.filter((e) => e.included)) {
      const found = liveEntry(profile, entry.id);
      const header = { unit: 'entry' as const, sectionId, entryId: entry.id };
      if (!found) {
        changes.push({
          ...header,
          removed: true,
          fields: [],
          changedHighlights: [],
          highlightsNotInResume: [],
          removedHighlights: []
        });
      } else if (!entryNeedsRefresh(state, entry)) {
        const change = entryChange(baseEntry(state, entry.id)!, entry, found.entry);
        if (Object.values(change).some((list) => list.length > 0)) {
          changes.push({ ...header, removed: false, ...change });
        }
      }
    }
  }
  return changes;
}
