// Compares two resume-content.v1 revisions by putting each into the shape the profile history
// compare already reads, so word marks, id pairing and move detection behave the same in both.

import type { ProfileSnapshot } from '#lib/api/client.ts';
import {
  canonical,
  diffProfileSnapshots,
  type ChangeGroup,
  type FieldChange,
  type SnapshotDiff
} from '../history/diff.ts';

export type ComparedRevision = {
  content_schema_version: number;
  content: unknown;
  template: { id: string; version: number };
  theme?: unknown;
};

type Json = Record<string, unknown>;

const record = (value: unknown): Json =>
  value && typeof value === 'object' && !Array.isArray(value) ? (value as Json) : {};
const list = (value: unknown): Json[] => (Array.isArray(value) ? value.map(record) : []);

function readable(revision: ComparedRevision): Json | null {
  const content = record(revision.content);
  return revision.content_schema_version === 1 && content.content_schema_version === 1
    ? content
    : null;
}

// What the member worded by hand, so applying or clearing an override shows even when the text
// reads the same.
function customWording(unit: Json): { custom_wording?: string[] } {
  const { fields, ...flags } = record(unit.overrides);
  const names = [...Object.keys(flags), ...Object.keys(record(fields))]
    .map((key) => key.replaceAll('_', ' '))
    .sort();
  return names.length ? { custom_wording: names } : {};
}

// Print order is the revision's only order. Version counters and provenance are left out.
function snapshot(content: Json): ProfileSnapshot {
  const basics = record(content.basics);
  const shown = Object.fromEntries(
    Object.entries(basics).filter(
      ([key]) => !['basics_version', 'summary_variant_id', 'overrides', 'source'].includes(key)
    )
  );
  return {
    snapshot_schema_version: 1,
    basics: { ...shown, ...customWording(basics) },
    sections: list(content.sections).map((section, i) => ({
      id: section.section_id,
      slug: section.slug,
      title: section.title,
      entry_type: section.entry_type,
      ...customWording(section),
      sort_order: i,
      entries: list(section.entries).map((entry, j) => ({
        id: entry.entry_id,
        sort_order: j,
        display_style: entry.display_style,
        is_featured: entry.is_featured,
        data: { ...record(entry.data), ...customWording(entry) }
      }))
    }))
  } as unknown as ProfileSnapshot;
}

// A position number is not content here: the move note already says what moved.
function withoutSortOrder(group: ChangeGroup): ChangeGroup | null {
  const fields = group.fields.filter((field) => field.label !== 'Sort order');
  const bare = fields.length === 0 && group.notes.length === 0;
  return bare && (group.kind === 'changed' || group.kind === 'moved') ? null : { ...group, fields };
}

// The head fields a restore brings back, plus how the page is printed.
function documentGroup(
  older: ComparedRevision,
  newer: ComparedRevision,
  olderContent: Json,
  newerContent: Json
): ChangeGroup | null {
  const details = (revision: ComparedRevision, content: Json) =>
    ({
      snapshot_schema_version: 1,
      basics: {
        ...record(content.document),
        template: `${revision.template.id} v${revision.template.version}`
      },
      sections: []
    }) as unknown as ProfileSnapshot;
  const fields: FieldChange[] =
    diffProfileSnapshots(details(older, olderContent), details(newer, newerContent)).groups[0]
      ?.fields ?? [];
  const notes =
    canonical(older.theme ?? {}) === canonical(newer.theme ?? {}) ? [] : ['Theme settings differ.'];
  if (!fields.length && !notes.length) return null;
  return {
    key: 'document',
    scope: 'basics',
    heading: 'Resume details',
    kind: 'changed',
    notes,
    fields
  };
}

// Null when either side is in a format this page cannot read, so nothing partial is shown.
export function diffDocumentRevisions(
  older: ComparedRevision,
  newer: ComparedRevision
): SnapshotDiff | null {
  const a = readable(older);
  const b = readable(newer);
  if (!a || !b) return null;
  const head = documentGroup(older, newer, a, b);
  const body = diffProfileSnapshots(snapshot(a), snapshot(b))
    .groups.map((group) =>
      group.key === 'basics'
        ? { ...group, heading: 'Introduction and contact' }
        : withoutSortOrder(group)
    )
    .filter((group) => group !== null);
  const groups = head ? [head, ...body] : body;
  return { identical: groups.length === 0, groups };
}
