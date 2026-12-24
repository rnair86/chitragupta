import { describe, expect, it } from 'vitest';
import type { ProfileData, ProfileEntry } from '#lib/api/client.ts';
import { withSavedEntry, withSavedSection, withoutEntry, withoutSection } from './profile-merge.ts';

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
