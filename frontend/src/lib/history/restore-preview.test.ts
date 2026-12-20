import { describe, expect, it } from 'vitest';
import type { ProfileSnapshot } from '#lib/api/client.ts';
import {
  buildRestoreAndMergePreview,
  buildRestoreOnlyPreview,
  emptyMergeChoices,
  mergeRequestBody,
  withEntryAction,
  withResolution,
  withSectionPair,
  type MergeChoices
} from './restore-preview.ts';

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

// Scenarios mirror the TestRestoreMerge* cases in backend/internal/app/profile_restore_test.go.
describe('buildRestoreAndMergePreview', () => {
  const merge = (
    t: ProfileSnapshot,
    c: ProfileSnapshot,
    choices: MergeChoices = emptyMergeChoices()
  ) => buildRestoreAndMergePreview(t, c, choices);

  // The recreated-project case: Atlas was deleted and created again under a new ID.
  const atlasOld = entry('a-old', {
    data: { name: 'Atlas', position: 'Older text' },
    sort_order: 0
  });
  const borealis = entry('b', { data: { name: 'Borealis' }, sort_order: 1 });
  const atlasNew = entry('a-new', {
    data: { name: 'Atlas', position: 'Newer text' },
    sort_order: 1
  });
  const comet = entry('c', { data: { name: 'Comet' }, sort_order: 2 });
  const recreatedTarget = snap({ sections: [section('s1', { entries: [atlasOld, borealis] })] });
  const recreatedCurrent = snap({
    sections: [section('s1', { entries: [{ ...borealis, sort_order: 0 }, atlasNew, comet] })]
  });

  it('never pairs by title: same-title entries stay separate by default', () => {
    const p = merge(recreatedTarget, recreatedCurrent);
    expect(p.choices).toEqual(emptyMergeChoices());
    expect(labels(p.restoredEntries)).toEqual(['Section s1: Atlas · Older text']);
    expect(labels(p.removedEntries)).toEqual([
      'Section s1: Atlas · Newer text',
      'Section s1: Comet'
    ]);
    expect(p.conflicts).toEqual([]);
    expect(p.unresolvedConflictCount).toBe(0);
    expect(p.entryChoices.map((c) => [c.label, c.action.kind])).toEqual([
      ['Atlas · Newer text', 'remove'],
      ['Comet', 'remove']
    ]);
    expect(p.entryChoices[0].pairOptions).toEqual([{ id: 'a-old', label: 'Atlas · Older text' }]);
  });

  it('a manual pair is a conflict until a whole side is chosen, then emits the exact payload', () => {
    let choices = withEntryAction(emptyMergeChoices(), 'a-new', {
      kind: 'pair',
      restored: 'a-old'
    });
    let p = merge(recreatedTarget, recreatedCurrent, choices);
    expect(p.conflicts).toHaveLength(1);
    expect(p.conflicts[0]).toMatchObject({
      entryId: 'a-new',
      kind: 'paired',
      restoredLabel: 'Atlas · Older text',
      currentLabel: 'Atlas · Newer text',
      choice: null
    });
    expect(p.conflicts[0].fields.map((f) => f.label)).toEqual(['Position']);
    expect(p.unresolvedConflictCount).toBe(1);
    expect(p.restoredEntries).toEqual([]);
    expect(labels(p.removedEntries)).toEqual(['Section s1: Comet']);
    expect(p.pairedEntries).toEqual([
      {
        id: 'a-new',
        label: 'Section s1: Atlas · Newer text',
        restoredLabel: 'Atlas · Older text',
        choice: null
      }
    ]);

    choices = withResolution(choices, 'a-new', 'restored');
    p = merge(recreatedTarget, recreatedCurrent, choices);
    expect(p.unresolvedConflictCount).toBe(0);
    expect(p.finalOrder).toEqual([
      {
        id: 's1',
        title: 'Section s1',
        entries: [
          { id: 'a-new', label: 'Atlas · Older text', source: 'paired' },
          { id: 'b', label: 'Borealis', source: 'restored' }
        ]
      }
    ]);
    expect(mergeRequestBody('rev-1', p)).toEqual({
      current_revision_id: 'rev-1',
      mode: 'restore_and_merge',
      merge: {
        section_pairs: [],
        entry_pairs: [{ restored_entry_id: 'a-old', current_entry_id: 'a-new' }],
        conflict_resolutions: [{ entry_id: 'a-new', keep: 'restored' }],
        keep_current_entry_ids: []
      }
    });
  });

  it('appends kept newer entries after the restored ones in current (sort_order, id) order', () => {
    const tieA = entry('t-a', { data: { name: 'Tie A' }, sort_order: 10 });
    const tieB = entry('t-b', { data: { name: 'Tie B' }, sort_order: 10 });
    const target = snap({
      sections: [
        section('s1', {
          entries: [atlasOld, { ...borealis, sort_order: 5 }]
        })
      ]
    });
    const current = snap({
      sections: [section('s1', { entries: [{ ...borealis, sort_order: 5 }, tieB, tieA] })]
    });
    let choices = withEntryAction(emptyMergeChoices(), 't-b', { kind: 'keep' });
    choices = withEntryAction(choices, 't-a', { kind: 'keep' });
    const p = merge(target, current, choices);
    expect(p.finalOrder[0].entries.map((e) => [e.id, e.source])).toEqual([
      ['a-old', 'restored'],
      ['b', 'restored'],
      ['t-a', 'kept'],
      ['t-b', 'kept']
    ]);
    expect(labels(p.keptEntries)).toEqual(['Section s1: Tie A', 'Section s1: Tie B']);
    // Borealis moves from 5 to the contiguous 1 because kept entries follow.
    expect(labels(p.changedEntries)).toEqual(['Section s1: Borealis']);
    expect(mergeRequestBody('r', p).merge?.keep_current_entry_ids).toEqual(['t-b', 't-a']);
  });

  it('pairs a newer section, moves its kept and paired entries in, and hides it', () => {
    const e1 = entry('e1', { data: { name: 'Acme', position: 'Engineer' }, sort_order: 0 });
    const e2 = entry('e2', { data: { name: 'Beta', position: 'Intern' }, sort_order: 1 });
    const target = snap({
      sections: [
        section('work', { title: 'Work', entries: [e1, e2] }),
        section('edu', { title: 'Education', entry_type: 'education' })
      ]
    });
    const current = snap({
      sections: [
        section('work', {
          title: 'Work',
          entries: [entry('delta', { data: { name: 'Delta' }, sort_order: 1 })]
        }),
        section('edu', { title: 'Education', entry_type: 'education' }),
        section('work2', {
          title: 'Recent Work',
          sort_order: 20,
          entries: [
            { ...e1, data: { name: 'Acme Corp', position: 'Principal' }, sort_order: 9 },
            entry('rep', { data: { name: 'Beta Labs' }, sort_order: 0 }),
            entry('gamma', { data: { name: 'Gamma' }, sort_order: 5 }),
            entry('drop', { data: { name: 'Dropped' }, sort_order: 6 })
          ]
        }),
        section('proj2', {
          title: 'New Projects',
          entry_type: 'project',
          sort_order: 21,
          entries: [entry('side', { data: { name: 'Side App' } })]
        })
      ]
    });

    const unpaired = merge(target, current);
    expect(unpaired.sectionChoices).toEqual([
      {
        section: { id: 'work2', title: 'Recent Work' },
        options: [{ id: 'work', title: 'Work' }],
        pairedWith: null
      }
    ]);
    // Entries of an unpaired newer section offer no choice.
    expect(unpaired.entryChoices.map((c) => c.id)).toEqual(['delta']);
    expect(unpaired.conflicts.map((c) => [c.entryId, c.kind])).toEqual([['e1', 'same']]);
    // A pair or keep naming an entry of an unpaired section is dropped, never sent.
    const early = merge(
      target,
      current,
      withEntryAction(emptyMergeChoices(), 'gamma', { kind: 'keep' })
    );
    expect(early.choices.keep).toEqual([]);

    let choices = withSectionPair(emptyMergeChoices(), 'work2', 'work');
    choices = withEntryAction(choices, 'rep', { kind: 'pair', restored: 'e2' });
    choices = withEntryAction(choices, 'gamma', { kind: 'keep' });
    choices = withEntryAction(choices, 'delta', { kind: 'keep' });
    choices = withResolution(choices, 'e1', 'current');
    choices = withResolution(choices, 'rep', 'restored');
    const p = merge(target, current, choices);
    expect(p.unresolvedConflictCount).toBe(0);
    expect(p.finalOrder[0].entries.map((e) => [e.id, e.label, e.source])).toEqual([
      ['e1', 'Acme Corp · Principal', 'restored'],
      ['rep', 'Beta · Intern', 'paired'],
      ['delta', 'Delta', 'kept'],
      ['gamma', 'Gamma', 'kept']
    ]);
    expect(p.hiddenSections).toEqual([
      {
        id: 'work2',
        title: 'Recent Work',
        removedEntryCount: 1,
        alreadyHidden: false,
        pairedWith: 'Work'
      },
      {
        id: 'proj2',
        title: 'New Projects',
        removedEntryCount: 1,
        alreadyHidden: false,
        pairedWith: null
      }
    ]);
    expect(labels(p.removedEntries)).toEqual(['Recent Work: Dropped', 'New Projects: Side App']);
    expect(labels(p.keptEntries)).toEqual(['Work: Delta', 'Work: Gamma']);
    expect(mergeRequestBody('rev', p)).toEqual({
      current_revision_id: 'rev',
      mode: 'restore_and_merge',
      merge: {
        section_pairs: [{ restored_section_id: 'work', current_section_id: 'work2' }],
        entry_pairs: [{ restored_entry_id: 'e2', current_entry_id: 'rep' }],
        conflict_resolutions: [
          { entry_id: 'e1', keep: 'current' },
          { entry_id: 'rep', keep: 'restored' }
        ],
        keep_current_entry_ids: ['gamma', 'delta']
      }
    });

    // Unpairing the section drops the choices that depended on it.
    const undone = merge(target, current, withSectionPair(choices, 'work2', null));
    expect(undone.choices.entryPairs).toEqual([]);
    expect(undone.choices.keep).toEqual(['delta']);
    expect(Object.keys(undone.choices.resolutions)).toEqual(['e1']);
  });

  it('only offers a section pair of the same entry type, one-to-one', () => {
    const target = snap({ sections: [section('w', { title: 'Work' })] });
    const current = snap({
      sections: [
        section('n1', { title: 'New A' }),
        section('n2', { title: 'New B' }),
        section('p', { entry_type: 'project' })
      ]
    });
    const p = merge(target, current, withSectionPair(emptyMergeChoices(), 'n1', 'w'));
    expect(
      p.sectionChoices.map((c) => [c.section.id, c.options.map((o) => o.id), c.pairedWith])
    ).toEqual([['n1', ['w'], 'w']]);
    // The second pair for the same restored section is dropped.
    const both = withSectionPair(withSectionPair(emptyMergeChoices(), 'n1', 'w'), 'n2', 'w');
    expect(merge(target, current, both).choices.sectionPairs).toEqual([
      { restored: 'w', current: 'n1' }
    ]);
    // A pair across entry types is dropped.
    expect(
      merge(target, current, withSectionPair(emptyMergeChoices(), 'p', 'w')).choices.sectionPairs
    ).toEqual([]);
  });

  it('only lets one newer entry pair with a restored entry', () => {
    const current = snap({
      sections: [section('s1', { entries: [borealis, atlasNew, comet] })]
    });
    let choices = withEntryAction(emptyMergeChoices(), 'a-new', {
      kind: 'pair',
      restored: 'a-old'
    });
    const p = merge(recreatedTarget, current, choices);
    const cometChoice = p.entryChoices.find((c) => c.id === 'c');
    expect(cometChoice?.pairOptions).toEqual([]);
    choices = withEntryAction(choices, 'c', { kind: 'pair', restored: 'a-old' });
    expect(merge(recreatedTarget, current, choices).choices.entryPairs).toEqual([
      { restored: 'a-old', current: 'a-new' }
    ]);
  });

  it('finds same-ID conflicts by canonical equality, including moved entries', () => {
    const base = entry('e1', { data: { name: 'A', keywords: [] } });
    const t = snap({ sections: [section('s1', { entries: [base] }), section('s2')] });
    const equalSpelling = snap({
      sections: [section('s1', { entries: [{ ...base, data: { name: 'A' } }] }), section('s2')]
    });
    expect(merge(t, equalSpelling).conflicts).toEqual([]);
    expect(merge(t, equalSpelling).isNoOp).toBe(true);

    const movedSame = snap({ sections: [section('s1'), section('s2', { entries: [base] })] });
    expect(merge(t, movedSame).conflicts).toEqual([]);
    expect(labels(merge(t, movedSame).changedEntries)).toEqual(['Section s1: A']);

    for (const over of [
      { data: { name: 'B' } },
      { display_style: 'compact' },
      { is_featured: true }
    ]) {
      const moved = snap({
        sections: [section('s1'), section('s2', { entries: [{ ...base, ...over }] })]
      });
      const p = merge(t, moved);
      expect(p.conflicts.map((c) => [c.entryId, c.kind])).toEqual([['e1', 'same']]);
      expect(p.unresolvedConflictCount).toBe(1);
    }
  });

  it('drops resolutions that name no conflict', () => {
    const p = merge(
      recreatedTarget,
      recreatedCurrent,
      withResolution(emptyMergeChoices(), 'b', 'current')
    );
    expect(p.choices.resolutions).toEqual({});
    expect(mergeRequestBody('r', p).merge?.conflict_resolutions).toEqual([]);
  });

  it('changing a newer entry action clears its earlier resolution', () => {
    let choices = withEntryAction(emptyMergeChoices(), 'a-new', {
      kind: 'pair',
      restored: 'a-old'
    });
    choices = withResolution(choices, 'a-new', 'current');
    choices = withEntryAction(choices, 'a-new', { kind: 'keep' });
    expect(choices.resolutions).toEqual({});
    expect(choices.entryPairs).toEqual([]);
    expect(choices.keep).toEqual(['a-new']);
  });

  it('is never a no-op while a conflict is unresolved, even for an identical pair', () => {
    const same = { data: { name: 'Atlas', position: 'Engineer' }, sort_order: 0 };
    const target = snap({ sections: [section('s1', { entries: [entry('old', same)] })] });
    const current = snap({ sections: [section('s1', { entries: [entry('new', same)] })] });
    const paired = withEntryAction(emptyMergeChoices(), 'new', { kind: 'pair', restored: 'old' });
    const p = merge(target, current, paired);
    expect(p.unresolvedConflictCount).toBe(1);
    expect(p.isNoOp).toBe(false);
    // Once chosen, the identical pair changes nothing.
    expect(merge(target, current, withResolution(paired, 'new', 'restored')).isNoOp).toBe(true);
  });

  it('labels a changed entry with the side its conflict keeps', () => {
    const e1 = entry('e1', { data: { name: 'Acme', position: 'Engineer' }, sort_order: 0 });
    const target = snap({
      sections: [section('s1', { title: 'Work', entries: [e1] }), section('s2')]
    });
    const current = snap({
      sections: [
        section('s1', { title: 'Work' }),
        section('s2', { entries: [{ ...e1, data: { name: 'Acme', position: 'Lead' } }] })
      ]
    });
    const choices = withResolution(emptyMergeChoices(), 'e1', 'current');
    expect(labels(merge(target, current, choices).changedEntries)).toEqual(['Work: Acme · Lead']);
    expect(labels(merge(target, current).changedEntries)).toEqual(['Work: Acme · Engineer']);
  });

  it('is a no-op when keeping current content and newer entries reproduces the latest state', () => {
    const e1 = entry('e1', { data: { name: 'Acme', position: 'Engineer' }, sort_order: 0 });
    const target = snap({ sections: [section('s1', { entries: [e1] })] });
    const current = snap({
      sections: [
        section('s1', {
          entries: [
            { ...e1, data: { name: 'Acme', position: 'Lead' } },
            entry('new', { data: { name: 'NewCo' }, sort_order: 1 })
          ]
        })
      ]
    });
    let choices = withResolution(emptyMergeChoices(), 'e1', 'current');
    choices = withEntryAction(choices, 'new', { kind: 'keep' });
    const p = merge(target, current, choices);
    expect(p.isNoOp).toBe(true);
    expect(labels(p.keptEntries)).toEqual(['Section s1: NewCo']);
    expect(p.changedEntries).toEqual([]);
    // Choosing the older content makes it a change again.
    expect(merge(target, current, withResolution(choices, 'e1', 'restored')).isNoOp).toBe(false);
  });
});
