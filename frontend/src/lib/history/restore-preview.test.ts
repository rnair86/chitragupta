import { describe, expect, it } from 'vitest';
import type { ProfileSnapshot } from '#lib/api/client.ts';
import { buildRestoreOnlyPreview } from './restore-preview.ts';

// Scenarios mirror the restore_only cases in backend/internal/app/profile_restore_test.go, so the
// client summary and what CHIT-56 applies are checked against the same situations.

type SectionIn = ProfileSnapshot['sections'][number];
type EntryIn = SectionIn['entries'][number];

const entry = (id: string, over: Partial<EntryIn> = {}): EntryIn => ({
  id,
  data: { name: `Org ${id}`, position: 'Engineer' },
  display_style: 'full',
  is_featured: false,
  sort_order: 0,
  ...over
});

const section = (id: string, over: Partial<SectionIn> = {}): SectionIn => ({
  id,
  slug: `slug-${id}`,
  title: `Section ${id}`,
  entry_type: 'work',
  sort_order: 0,
  is_hidden: false,
  is_custom: false,
  entries: [],
  ...over
});

const snap = (over: Partial<ProfileSnapshot> = {}): ProfileSnapshot => ({
  snapshot_schema_version: 1,
  basics: { name: 'Ada', links: [], summary_variants: [], custom: {} },
  sections: [],
  ...over
});

const labels = (items: { label: string }[]) => items.map((i) => i.label);

describe('buildRestoreOnlyPreview', () => {
  it('is a no-op for identical snapshots', () => {
    const s = snap({ sections: [section('s1', { entries: [entry('e1')] })] });
    const p = buildRestoreOnlyPreview(s, structuredClone(s));
    expect(p.isNoOp).toBe(true);
    expect(p.basicsChange).toBe(false);
    expect(p.changedEntries).toEqual([]);
    expect(p.removedEntries).toEqual([]);
    expect(p.restoredEntries).toEqual([]);
    expect(p.restoredSections).toEqual([]);
    expect(p.changedSections).toEqual([]);
    expect(p.hiddenSections).toEqual([]);
  });

  it('treats absent-value spellings as equal, never a change', () => {
    const target = snap({
      basics: { name: 'Ada', title: '', links: [], summary_variants: [], custom: {} },
      sections: [section('s1', { entries: [entry('e1', { data: { name: 'A', keywords: [] } })] })]
    });
    const current = snap({
      basics: { name: 'Ada', links: [], summary_variants: [], custom: {} },
      sections: [section('s1', { entries: [entry('e1', { data: { name: 'A' } })] })]
    });
    expect(buildRestoreOnlyPreview(target, current).isNoOp).toBe(true);
  });

  it('reports a basics change', () => {
    const p = buildRestoreOnlyPreview(
      snap({ basics: { name: 'Ada', links: [], summary_variants: [], custom: {} } }),
      snap({ basics: { name: 'Ada L.', links: [], summary_variants: [], custom: {} } })
    );
    expect(p.basicsChange).toBe(true);
    expect(p.isNoOp).toBe(false);
  });

  it('lists an entry whose content differs as changed', () => {
    const target = snap({
      sections: [
        section('s1', { entries: [entry('e1', { data: { name: 'Acme', position: 'Dev' } })] })
      ]
    });
    const current = snap({
      sections: [
        section('s1', { entries: [entry('e1', { data: { name: 'Acme', position: 'Lead' } })] })
      ]
    });
    const p = buildRestoreOnlyPreview(target, current);
    expect(labels(p.changedEntries)).toEqual(['Section s1: Acme · Dev']);
    expect(p.isNoOp).toBe(false);
  });

  it('counts a display style, featured flag, sort order or section move as a change', () => {
    const base = entry('e1');
    const cases: [string, EntryIn][] = [
      ['display_style', { ...base, display_style: 'compact' }],
      ['is_featured', { ...base, is_featured: true }],
      ['sort_order', { ...base, sort_order: 3 }]
    ];
    for (const [name, changed] of cases) {
      const p = buildRestoreOnlyPreview(
        snap({ sections: [section('s1', { entries: [base] })] }),
        snap({ sections: [section('s1', { entries: [changed] })] })
      );
      expect(p.changedEntries, name).toHaveLength(1);
    }
    const moved = buildRestoreOnlyPreview(
      snap({ sections: [section('s1', { entries: [base] }), section('s2')] }),
      snap({ sections: [section('s1'), section('s2', { entries: [base] })] })
    );
    expect(moved.changedEntries).toHaveLength(1);
    expect(moved.removedEntries).toEqual([]);
  });

  it('removes entries added since and brings back entries deleted since', () => {
    const target = snap({
      sections: [section('s1', { entries: [entry('old', { data: { name: 'Old Co' } })] })]
    });
    const current = snap({
      sections: [section('s1', { entries: [entry('new', { data: { name: 'New Co' } })] })]
    });
    const p = buildRestoreOnlyPreview(target, current);
    expect(labels(p.removedEntries)).toEqual(['Section s1: New Co']);
    expect(labels(p.restoredEntries)).toEqual(['Section s1: Old Co']);
    expect(p.changedEntries).toEqual([]);
  });

  it('hides a newer section and removes its entries', () => {
    const target = snap({ sections: [section('s1')] });
    const current = snap({
      sections: [
        section('s1'),
        section('s2', { title: 'Awards', entries: [entry('e9', { data: { name: 'Prize' } })] })
      ]
    });
    const p = buildRestoreOnlyPreview(target, current);
    expect(p.hiddenSections).toEqual([
      { id: 's2', title: 'Awards', removedEntryCount: 1, alreadyHidden: false }
    ]);
    expect(labels(p.removedEntries)).toEqual(['Awards: Prize']);
    expect(p.isNoOp).toBe(false);
  });

  it('ignores a newer section that is already hidden and empty', () => {
    const target = snap({ sections: [section('s1')] });
    const current = snap({ sections: [section('s1'), section('s2', { is_hidden: true })] });
    expect(buildRestoreOnlyPreview(target, current).isNoOp).toBe(true);
  });

  it('still removes entries of a newer section that is hidden but not empty', () => {
    const target = snap({ sections: [section('s1')] });
    const current = snap({
      sections: [section('s1'), section('s2', { is_hidden: true, entries: [entry('e9')] })]
    });
    const p = buildRestoreOnlyPreview(target, current);
    expect(p.hiddenSections).toEqual([
      { id: 's2', title: 'Section s2', removedEntryCount: 1, alreadyHidden: true }
    ]);
    expect(p.removedEntries).toHaveLength(1);
  });

  it('hides a newer section that is visible even when it is empty', () => {
    const p = buildRestoreOnlyPreview(
      snap({ sections: [section('s1')] }),
      snap({ sections: [section('s1'), section('s2')] })
    );
    expect(p.hiddenSections).toHaveLength(1);
    expect(p.hiddenSections[0].removedEntryCount).toBe(0);
    expect(p.isNoOp).toBe(false);
  });

  it('brings back a section that was deleted since, with its entries', () => {
    const target = snap({
      sections: [
        section('s1', { title: 'Projects', entries: [entry('e1', { data: { name: 'Tool' } })] })
      ]
    });
    const p = buildRestoreOnlyPreview(target, snap());
    expect(p.restoredSections).toEqual([{ id: 's1', title: 'Projects' }]);
    expect(labels(p.restoredEntries)).toEqual(['Projects: Tool']);
  });

  it('reports a section title, order or visibility change, but not slug or type', () => {
    const t = snap({ sections: [section('s1')] });
    const diffs: Partial<SectionIn>[] = [
      { title: 'Renamed' },
      { sort_order: 2 },
      { is_hidden: true }
    ];
    for (const over of diffs) {
      const p = buildRestoreOnlyPreview(t, snap({ sections: [section('s1', over)] }));
      expect(p.changedSections.map((s) => s.id)).toEqual(['s1']);
      expect(p.isNoOp).toBe(false);
    }
    const ignored = buildRestoreOnlyPreview(
      t,
      snap({ sections: [section('s1', { slug: 'other' })] })
    );
    expect(ignored.isNoOp).toBe(true);
  });

  it('is a no-op for a section list that is only returned in another order', () => {
    const a = section('a', { sort_order: 0 });
    const b = section('b', { sort_order: 1 });
    expect(
      buildRestoreOnlyPreview(snap({ sections: [a, b] }), snap({ sections: [b, a] })).isNoOp
    ).toBe(true);
  });
});
