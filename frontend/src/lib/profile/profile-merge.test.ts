import { describe, expect, it } from 'vitest';
import type { ProfileData, ProfileEntry } from '#lib/api/client.ts';
import {
  withEntryOrder,
  withSavedEntry,
  withSavedSection,
  withSectionOrder,
  withoutEntry,
  withoutSection
} from './profile-merge.ts';

const entry = (id: string, version = 1): ProfileEntry => ({
  id,
  version,
  display_style: 'full',
  is_featured: false,
  sort_order: 0,
  updated_at: '2026-12-10T22:00:00Z',
  data: { name: id }
});

const profile = (): ProfileData =>
  ({
    basics: {} as ProfileData['basics'],
    field_definitions: [],
    sections: [
      { id: 's1', slug: 'work', title: 'Work', entries: [entry('a'), entry('b')] },
      { id: 's2', slug: 'projects', title: 'Projects', entries: [] }
    ]
  }) as unknown as ProfileData;

describe('profile merge', () => {
  it('replaces a saved entry in place without touching the original', () => {
    const before = profile();
    const after = withSavedEntry(before, 's1', entry('a', 2));
    expect(after.sections[0].entries.map((e) => [e.id, e.version])).toEqual([
      ['a', 2],
      ['b', 1]
    ]);
    expect(before.sections[0].entries[0].version).toBe(1);
  });

  it('appends a new entry to its section', () => {
    const after = withSavedEntry(profile(), 's2', entry('c'));
    expect(after.sections[1].entries.map((e) => e.id)).toEqual(['c']);
  });

  it('removes a deleted entry', () => {
    const after = withoutEntry(profile(), 'a');
    expect(after.sections[0].entries.map((e) => e.id)).toEqual(['b']);
  });
});

describe('section fallbacks', () => {
  const section = (id: string, title: string) =>
    ({ id, title, entries: [] }) as unknown as ProfileData['sections'][number];
  const profile = { sections: [section('a', 'A'), section('b', 'B')] } as unknown as ProfileData;

  it('replaces a saved section in place and appends a new one', () => {
    expect(withSavedSection(profile, section('a', 'A2')).sections.map((s) => s.title)).toEqual([
      'A2',
      'B'
    ]);
    expect(withSavedSection(profile, section('c', 'C')).sections.map((s) => s.title)).toEqual([
      'A',
      'B',
      'C'
    ]);
  });

  it('drops a deleted section', () => {
    expect(withoutSection(profile, 'a').sections.map((s) => s.id)).toEqual(['b']);
  });
});

describe('reorder fallbacks', () => {
  it('applies the saved entry order, positions and versions to one section', () => {
    const before = profile();
    const after = withEntryOrder(before, 's1', [
      { id: 'b', sort_order: 0, version: 2 },
      { id: 'a', sort_order: 1, version: 3 }
    ]);
    expect(after.sections[0].entries.map((e) => [e.id, e.sort_order, e.version])).toEqual([
      ['b', 0, 2],
      ['a', 1, 3]
    ]);
    expect(after.sections[1]).toBe(before.sections[1]);
  });

  it('applies the saved section order', () => {
    const after = withSectionOrder(profile(), [
      { id: 's2', sort_order: 0, version: 2 },
      { id: 's1', sort_order: 1, version: 2 }
    ]);
    expect(after.sections.map((s) => [s.id, s.sort_order, s.version])).toEqual([
      ['s2', 0, 2],
      ['s1', 1, 2]
    ]);
    expect(after.sections[1].entries).toHaveLength(2);
  });
});
