// The editor's "Profile changes" list (resume-content.v1.md 2.4). It compares what the base
// revision took from the profile, before any override, with the live profile, using the server's
// canonical equality so a version bump with identical text is not a change. The one exception is
// highlightsNotInResume below.
import type { ProfileData, ProfileEntry } from '#lib/api/client.ts';
import { canonical, pruneWithCustom } from '../history/diff.ts';
import { entryHeading, entrySubtitle } from '../profile/entry-display.ts';
import {
  baseEntry,
  baseSection,
  contactNeedsRefresh,
  entryNeedsRefresh,
  highlightsOf,
  introductionNeedsRefresh,
  keptHighlights,
  liveEntry,
  liveSection,
  titleNeedsRefresh,
  type ContentEntry,
  type DraftEntry,
  type DraftState,
  type Unit
} from './draft-state.ts';
import type { SaveBody } from './request-builder.ts';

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

// What the review shows for one unit, all of it plain text.
export type Line = {
  label: string;
  before: string;
  after: string;
  // The member's own wording is on top, and stays after a refresh.
  kept: boolean;
};

export type ReviewRow = {
  key: string;
  // Null when there is nothing to take: the source is gone, or the unit is already refreshed.
  take: Unit | null;
  label: string;
  removed: boolean;
  lines: Line[];
  notInResume: string[];
  // Highlights in this resume that a refresh would drop, with any wording of the member's.
  dropped: { text: string; edited: boolean }[];
};

export function unitKey(unit: Unit): string {
  if (unit.unit === 'title') return `title:${unit.sectionId}`;
  if (unit.unit === 'entry') return `entry:${unit.entryId}`;
  return unit.unit;
}

const CONTACT_LABELS: Record<ContactKey, string> = {
  name: 'Name',
  email: 'Email',
  phone: 'Phone',
  location: 'Location',
  links: 'Links',
  custom: 'Other details'
};

function plain(value: unknown, separator = ' '): string {
  if (value === undefined || value === null) return '';
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  if (Array.isArray(value))
    return value
      .map((v) => plain(v))
      .filter(Boolean)
      .join(', ');
  if (typeof value === 'object') {
    return Object.values(value)
      .map((v) => plain(v))
      .filter(Boolean)
      .join(separator);
  }
  return String(value);
}

const contactText = (key: string, value: unknown) =>
  plain(value, key === 'location' || key === 'custom' ? ', ' : ' ');

function line(label: string, before: string, after: string, kept = false): Line {
  return { label, before, after, kept };
}

function fieldLabel(profile: ProfileData, entryType: string, key: string): string {
  if (key === 'display_style') return 'Display style';
  if (key === 'is_featured') return 'Featured';
  const fields = profile.field_definitions.find((d) => d.entry_type === entryType)?.fields;
  return fields?.find((f) => f.key === key)?.label ?? key;
}

function sectionName(state: DraftState, profile: ProfileData, id: string): string {
  const draft = state.draft.sections.find((s) => s.id === id);
  const base = baseSection(state, id);
  return draft?.title ?? base?.title ?? liveSection(profile, id)?.title ?? 'Removed section';
}

function row(key: string, label: string, rest: Partial<ReviewRow> = {}): ReviewRow {
  return {
    key,
    take: null,
    label,
    removed: false,
    lines: [],
    notInResume: [],
    dropped: [],
    ...rest
  };
}

function entryReview(state: DraftState, profile: ProfileData, change: EntryChange): ReviewRow {
  const { entryId, sectionId } = change;
  const base = baseEntry(state, entryId);
  const draft = state.draft.sections.flatMap((s) => s.entries).find((e) => e.id === entryId)!;
  const live = liveEntry(profile, entryId);
  const data = { ...(base?.data ?? live?.entry.data), ...draft.fields };
  const name = [entryHeading(data), entrySubtitle(data)].filter(Boolean).join(' · ');
  const label = `${sectionName(state, profile, sectionId)}: ${name}`;
  const key = unitKey({ unit: 'entry', entryId });
  if (change.removed || !base || !live) return row(key, label, { removed: true });

  const entryType = baseSection(state, sectionId)?.entry_type ?? live.section.entry_type;
  const sourceText = new Map(base.source?.highlights?.map((h) => [h.id, h.text]));
  const carried = new Map(
    highlightsOf(base.data).map((h) => [h.id, sourceText.get(h.id) ?? h.text])
  );
  const liveText = new Map(highlightsOf(live.entry.data).map((h) => [h.id, h.text]));
  const lines = change.fields.map((field) => {
    const name = fieldLabel(profile, entryType, field);
    if (field === 'display_style') {
      const before = base.source?.display_style ?? base.display_style;
      return line(name, before, live.entry.display_style, draft.displayStyle !== undefined);
    }
    if (field === 'is_featured') {
      const before = base.source?.is_featured ?? base.is_featured;
      return line(
        name,
        plain(before),
        plain(live.entry.is_featured),
        draft.isFeatured !== undefined
      );
    }
    const before = base.source?.fields?.[field] ?? base.data[field];
    return line(name, plain(before), plain(live.entry.data[field]), field in draft.fields);
  });
  for (const id of change.changedHighlights) {
    lines.push(line('Highlight', carried.get(id)!, liveText.get(id)!, id in draft.highlights));
  }
  return row(key, label, {
    take: { unit: 'entry', entryId },
    lines,
    notInResume: change.highlightsNotInResume.map((id) => liveText.get(id)!),
    dropped: change.removedHighlights.map((id) => ({
      text: draft.highlights[id] ?? carried.get(id)!,
      edited: id in draft.highlights
    }))
  });
}

export function reviewRows(state: DraftState, profile: ProfileData): ReviewRow[] {
  const { base, draft } = state;
  return detectProfileChanges(state, profile).map((change) => {
    if (change.unit === 'contact') {
      return row('contact', 'Contact details', {
        take: { unit: 'contact' },
        lines: (change.fields as ContactKey[]).map((key) =>
          line(
            CONTACT_LABELS[key],
            contactText(key, base!.basics[key]),
            contactText(key, profile.basics[key])
          )
        )
      });
    }
    if (change.unit === 'introduction') {
      if (change.removed) return row('introduction', 'Introduction', { removed: true });
      const live = resolveIntroduction(profile, draft.summaryVariantId)!;
      const { source } = base!.basics;
      return row('introduction', 'Introduction', {
        take: { unit: 'introduction' },
        lines: change.fields.map((key) =>
          line(
            key === 'headline' ? 'Headline' : 'Summary',
            source?.[key] ?? base!.basics[key] ?? '',
            live[key] ?? '',
            draft[key] !== undefined
          )
        )
      });
    }
    if (change.unit === 'title') {
      const { sectionId } = change;
      const key = unitKey({ unit: 'title', sectionId });
      const label = `Section "${sectionName(state, profile, sectionId)}"`;
      if (change.removed) return row(key, label, { removed: true });
      const frozen = baseSection(state, sectionId)!;
      const overridden = draft.sections.find((s) => s.id === sectionId)!.title !== undefined;
      return row(key, label, {
        take: { unit: 'title', sectionId },
        lines: [
          line(
            'Section title',
            frozen.source?.title ?? frozen.title,
            liveSection(profile, sectionId)!.title,
            overridden
          )
        ]
      });
    }
    return entryReview(state, profile, change);
  });
}

// The units a refused save named, comparing what the editor had loaded (the request's expected_*
// values) with the profile read since.
export function conflictRows(
  body: Pick<SaveBody, 'content'>,
  profile: ProfileData,
  fields: string[],
  label: (field: string) => string
): ReviewRow[] {
  const { basics, sections } = body.content;
  return fields.map((field) => {
    if (field === 'content.basics.contact') {
      const expected = basics.expected_contact!;
      return row('contact', label(field), {
        lines: differing(expected, contactOf(profile.basics)).map((key) =>
          line(
            CONTACT_LABELS[key as ContactKey],
            contactText(key, expected[key as ContactKey]),
            contactText(key, profile.basics[key as ContactKey])
          )
        )
      });
    }
    if (field === 'content.basics.introduction') {
      const live = resolveIntroduction(profile, basics.summary_variant_id);
      if (!live) return row('introduction', label(field), { removed: true });
      const expected = basics.expected_introduction!;
      return row('introduction', label(field), {
        lines: differing(expected, live).map((key) =>
          line(
            key === 'headline' ? 'Headline' : 'Summary',
            expected[key as 'headline' | 'summary'] ?? '',
            live[key as 'headline' | 'summary'] ?? ''
          )
        )
      });
    }
    const match = /^content\.sections\[(\d+)\](?:\.entries\[(\d+)\])?/.exec(field);
    const section = match ? sections[Number(match[1])] : undefined;
    if (!section) return row(field, label(field));
    if (match![2] === undefined) {
      const key = unitKey({ unit: 'title', sectionId: section.section_id });
      const live = liveSection(profile, section.section_id);
      if (!live) return row(key, label(field), { removed: true });
      return row(key, label(field), {
        lines: [line('Section title', section.expected_section_title!, live.title)]
      });
    }
    const sent = section.entries[Number(match![2])];
    const key = unitKey({ unit: 'entry', entryId: sent.entry_id });
    const live = liveEntry(profile, sent.entry_id);
    if (!live) return row(key, label(field), { removed: true });
    const expected = sent.expected_entry!;
    const { highlights: before, ...was } = expected.data;
    const { highlights: after, ...now } = live.entry.data;
    const lines = differing(
      { ...was, display_style: expected.display_style, is_featured: expected.is_featured },
      { ...now, display_style: live.entry.display_style, is_featured: live.entry.is_featured }
    ).map((name) => {
      const read = (data: Record<string, unknown>, flags: typeof expected) =>
        plain(name === 'display_style' || name === 'is_featured' ? flags[name] : data[name]);
      return line(
        fieldLabel(profile, live.section.entry_type, name),
        read(was, expected),
        read(now, live.entry)
      );
    });
    const old = new Map(highlightsOf({ highlights: before }).map((h) => [h.id, h.text]));
    const current = new Map(highlightsOf({ highlights: after }).map((h) => [h.id, h.text]));
    for (const id of new Set([...old.keys(), ...current.keys()])) {
      if (old.get(id) !== current.get(id)) {
        lines.push(line('Highlight', old.get(id) ?? '', current.get(id) ?? ''));
      }
    }
    return row(key, label(field), { lines });
  });
}

// A highlight a refused save had sent that the profile no longer holds.
export type Drop = {
  sectionId: string;
  entryId: string;
  highlightId: string;
  text: string;
  edited: boolean;
  label: string;
};

export function droppedUnderSave(
  body: Pick<SaveBody, 'content'>,
  profile: ProfileData,
  label: (field: string) => string
): Drop[] {
  return body.content.sections.flatMap((section, i) =>
    section.entries.flatMap((entry, j) => {
      const live = liveEntry(profile, entry.entry_id);
      if (!entry.expected_entry || !live) return [];
      const kept = new Set(highlightsOf(live.entry.data).map((h) => h.id));
      const sent = new Map(highlightsOf(entry.expected_entry.data).map((h) => [h.id, h.text]));
      const own = new Map(entry.highlight_overrides?.map((h) => [h.id, h.text]));
      return (entry.highlight_ids ?? [])
        .filter((id) => !kept.has(id))
        .map((id) => ({
          sectionId: section.section_id,
          entryId: entry.entry_id,
          highlightId: id,
          text: own.get(id) ?? sent.get(id)!,
          edited: own.has(id),
          label: label(`content.sections[${i}].entries[${j}]`)
        }));
    })
  );
}

// Those a save would still leave off without being asked. The draft still selects them.
export function unresolvedDrops(state: DraftState, profile: ProfileData, drops: Drop[]): Drop[] {
  const entries = state.draft.sections
    .filter((s) => s.included)
    .flatMap((s) => s.entries.filter((e) => e.included));
  return drops.filter((drop) => {
    const entry = entries.find((e) => e.id === drop.entryId);
    return (
      entry !== undefined &&
      entry.highlightIds.includes(drop.highlightId) &&
      !keptHighlights(state, profile, entry)(drop.highlightId)
    );
  });
}
