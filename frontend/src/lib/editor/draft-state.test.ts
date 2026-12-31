import { describe, expect, it } from 'vitest';
import {
  applyEdit,
  canClearOverride,
  canRefresh,
  createDraft,
  entryNeedsRefresh,
  contactNeedsRefresh,
  introductionNeedsRefresh,
  isDirty,
  isStale,
  openRevision,
  redo,
  titleNeedsRefresh,
  undo,
  withExpectedVersion,
  type DraftState,
  type Edit
} from './draft-state.ts';
import {
  ANALYTICS,
  BATCH,
  DEFAULT_VARIANT,
  DEGREE,
  EDUCATION,
  MENTOR,
  PLATFORM_VARIANT,
  ROBOTICS,
  SKILL,
  SKILLS,
  STREAMING,
  WORK,
  created,
  deleteEntry,
  liveEntry,
  overridden,
  profile
} from './fixtures.ts';

const open = (content = created(), operation: 'append' | 'copy' = 'append') =>
  openRevision({ operation, documentId: 'doc-1', version: 1, content, jdText: 'Old JD' });

const run = (state: DraftState, edits: Edit[], live = profile()) =>
  edits.reduce((next, edit) => applyEdit(next, edit, live), state);

const section = (state: DraftState, id: string) => state.draft.sections.find((s) => s.id === id)!;
const entry = (state: DraftState, id: string) =>
  state.draft.sections.flatMap((s) => s.entries).find((e) => e.id === id)!;
const included = (state: DraftState, sectionId: string) =>
  section(state, sectionId)
    .entries.filter((e) => e.included)
    .map((e) => e.id);

describe('createDraft', () => {
  it('selects every visible section, entry and highlight of the live profile', () => {
    const live = profile();
    live.sections[1].is_hidden = true;
    const state = createDraft(live, { title: 'New' });

    expect(state.operation).toBe('create');
    expect(state.baseVersion).toBeNull();
    expect(state.draft.sections.map((s) => s.id)).toEqual([WORK, SKILLS]);
    expect(entry(state, ROBOTICS).highlightIds).toEqual([BATCH, MENTOR, STREAMING]);
    expect(state.draft.metadata).toEqual({ title: 'New', company: '', role: '', jdText: '' });
    expect(state.draftGeneration).toBe(0);
    expect(isDirty(state)).toBe(false);
  });

  it('leaves a section with no entries off, so no bare heading is printed by default', () => {
    const live = profile();
    live.sections[0].entries = [];
    const state = createDraft(live);

    expect(section(state, WORK).included).toBe(false);
    expect(section(state, SKILLS).included).toBe(true);
  });

  it('needs every unit resolved from the live profile', () => {
    const state = createDraft(profile());

    expect(contactNeedsRefresh(state)).toBe(true);
    expect(introductionNeedsRefresh(state)).toBe(true);
    expect(titleNeedsRefresh(state, section(state, WORK))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(true);
  });
});

describe('openRevision', () => {
  it('carries the frozen selection, overrides and versions', () => {
    const state = open(overridden());

    expect(state).toMatchObject({
      operation: 'append',
      documentId: 'doc-1',
      sourceDocumentId: null,
      baseVersion: 1,
      expectedVersion: 1
    });
    expect(state.draft.headline).toBe('Principal Data Engineer');
    expect(state.draft.summaryVariantId).toBe(PLATFORM_VARIANT);
    expect(section(state, WORK).title).toBe('Experience');
    expect(entry(state, ROBOTICS)).toMatchObject({
      highlightIds: [STREAMING, BATCH],
      fields: { position: 'Staff Data Engineer' },
      highlights: { [BATCH]: 'Cut nightly batch runtime by 79% (4 hours to 50 minutes).' }
    });
    expect(entry(state, ANALYTICS).displayStyle).toBe('compact');
    expect(state.draft.metadata.title).toBe('Acme Corp - Principal Data Engineer');
    expect(state.draft.metadata.jdText).toBe('Old JD');
  });

  it('keeps the source document of a copy apart from the target', () => {
    const state = open(created(), 'copy');

    expect(state.documentId).toBeNull();
    expect(state.sourceDocumentId).toBe('doc-1');
    expect(state.expectedVersion).toBeNull();
  });

  it('needs no refresh until something asks for one', () => {
    const state = open();

    expect(contactNeedsRefresh(state)).toBe(false);
    expect(introductionNeedsRefresh(state)).toBe(false);
    expect(titleNeedsRefresh(state, section(state, WORK))).toBe(false);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(false);
  });
});

describe('toggles', () => {
  it('keeps a toggled-off entry, with its edits, for toggling back on', () => {
    const before = open(overridden());
    const off = run(before, [{ type: 'toggle', sectionId: WORK, entryId: ROBOTICS, on: false }]);

    expect(included(off, WORK)).toEqual([ANALYTICS]);
    expect(isDirty(off)).toBe(true);

    const on = run(off, [{ type: 'toggle', sectionId: WORK, entryId: ROBOTICS, on: true }]);
    expect(included(on, WORK)).toEqual([ROBOTICS, ANALYTICS]);
    expect(entry(on, ROBOTICS).fields).toEqual({ position: 'Staff Data Engineer' });
    expect(entryNeedsRefresh(on, entry(on, ROBOTICS))).toBe(false);
    expect(isDirty(on)).toBe(false);
  });

  it('adds a section and its entries from the live profile as new units', () => {
    const state = run(open(), [{ type: 'toggle', sectionId: EDUCATION, on: true }]);

    expect(included(state, EDUCATION)).toEqual([DEGREE]);
    expect(titleNeedsRefresh(state, section(state, EDUCATION))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, DEGREE))).toBe(true);

    const off = run(state, [{ type: 'toggle', sectionId: EDUCATION, on: false }]);
    expect(section(off, EDUCATION).included).toBe(false);
    expect(isDirty(off)).toBe(false);
  });

  it('adds an entry only to the section that holds it in the live profile', () => {
    const state = run(open(), [
      { type: 'toggle', sectionId: EDUCATION, on: true },
      { type: 'toggle', sectionId: EDUCATION, entryId: DEGREE, on: false }
    ]);
    const wrong = run(state, [{ type: 'toggle', sectionId: WORK, entryId: DEGREE, on: true }]);

    expect(wrong).toBe(state);
  });

  it('marks an entry for refresh when a highlight the base does not carry is added', () => {
    const added = run(open(), [
      { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: MENTOR, on: true }
    ]);

    expect(entry(added, ROBOTICS).highlightIds).toEqual([STREAMING, BATCH, MENTOR]);
    expect(entryNeedsRefresh(added, entry(added, ROBOTICS))).toBe(true);

    const removed = run(added, [
      { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: MENTOR, on: false }
    ]);
    expect(entryNeedsRefresh(removed, entry(removed, ROBOTICS))).toBe(false);
    expect(isDirty(removed)).toBe(false);
  });

  it('refuses a highlight the live entry does not have', () => {
    const state = open();

    expect(
      run(state, [
        { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: 'gone', on: true }
      ])
    ).toBe(state);
  });

  it('deselects an overridden highlight of a deleted entry without a refresh', () => {
    const state = run(
      open(overridden()),
      [{ type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: BATCH, on: false }],
      deleteEntry(profile(), ROBOTICS)
    );

    expect(entry(state, ROBOTICS).highlightIds).not.toContain(BATCH);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(false);
  });

  it('keeps the override of a highlight that is deselected and selected again', () => {
    const row = { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: BATCH } as const;
    const state = run(open(overridden()), [
      { ...row, on: false },
      { ...row, on: true }
    ]);

    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(false);
  });
});

describe('reordering', () => {
  it('moves sections, entries and highlights up and down', () => {
    const state = run(open(), [
      { type: 'move', sectionId: SKILLS, direction: 'up' },
      { type: 'move', sectionId: WORK, entryId: ANALYTICS, direction: 'up' },
      {
        type: 'move',
        sectionId: WORK,
        entryId: ROBOTICS,
        highlightId: STREAMING,
        direction: 'down'
      }
    ]);

    expect(state.draft.sections.map((s) => s.id)).toEqual([SKILLS, WORK]);
    expect(included(state, WORK)).toEqual([ANALYTICS, ROBOTICS]);
    expect(entry(state, ROBOTICS).highlightIds).toEqual([BATCH, STREAMING]);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(false);
  });

  it('skips rows that are toggled off', () => {
    const state = run(open(), [
      { type: 'toggle', sectionId: EDUCATION, on: true },
      { type: 'toggle', sectionId: SKILLS, on: false },
      { type: 'move', sectionId: EDUCATION, direction: 'up' }
    ]);

    expect(state.draft.sections.map((s) => s.id)).toEqual([EDUCATION, SKILLS, WORK]);
  });

  it('does nothing past either end or for an unknown row', () => {
    const state = open();

    expect(
      run(state, [
        { type: 'move', sectionId: WORK, direction: 'up' },
        { type: 'move', sectionId: WORK, entryId: ANALYTICS, direction: 'down' },
        { type: 'move', sectionId: 'nope', direction: 'up' },
        {
          type: 'move',
          sectionId: WORK,
          entryId: ROBOTICS,
          highlightId: 'nope',
          direction: 'up'
        }
      ])
    ).toBe(state);
  });
});

describe('metadata and overrides', () => {
  it('edits metadata', () => {
    const state = run(open(), [{ type: 'metadata', changes: { company: 'Other', jdText: 'JD' } }]);

    expect(state.draft.metadata).toMatchObject({ company: 'Other', jdText: 'JD' });
    expect(isDirty(state)).toBe(true);
  });

  it('sets every kind of override without asking for a refresh', () => {
    const state = run(open(), [
      { type: 'override', kind: 'headline', value: '' },
      { type: 'override', kind: 'summary', value: 'Mine' },
      { type: 'override', kind: 'title', sectionId: WORK, value: 'Experience' },
      { type: 'override', kind: 'display_style', entryId: ANALYTICS, value: 'compact' },
      { type: 'override', kind: 'is_featured', entryId: SKILL, value: false },
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position', value: 'Lead' },
      { type: 'override', kind: 'highlight', entryId: ROBOTICS, highlightId: BATCH, value: 'B' }
    ]);

    expect(state.draft).toMatchObject({ headline: '', summary: 'Mine' });
    expect(section(state, WORK).title).toBe('Experience');
    expect(entry(state, ANALYTICS).displayStyle).toBe('compact');
    expect(entry(state, SKILL).isFeatured).toBe(false);
    expect(entry(state, ROBOTICS).fields).toEqual({ position: 'Lead' });
    expect(entry(state, ROBOTICS).highlights).toEqual({ [BATCH]: 'B' });
    expect(introductionNeedsRefresh(state)).toBe(false);
    expect(titleNeedsRefresh(state, section(state, WORK))).toBe(false);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(false);
  });

  it('clears an override and marks its unit for refresh', () => {
    const state = run(open(overridden()), [
      { type: 'override', kind: 'headline' },
      { type: 'override', kind: 'title', sectionId: WORK },
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' },
      { type: 'override', kind: 'display_style', entryId: ANALYTICS }
    ]);

    expect(state.draft.headline).toBeUndefined();
    expect(entry(state, ROBOTICS).fields).toEqual({});
    expect(introductionNeedsRefresh(state)).toBe(true);
    expect(titleNeedsRefresh(state, section(state, WORK))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ANALYTICS))).toBe(true);
  });

  it('refreshes for a cleared summary, highlight or featured override', () => {
    const content = overridden();
    content.basics.overrides = { summary: 'S' };
    content.sections[0].entries[0].overrides = { highlights: [{ id: BATCH, text: 'x' }] };
    content.sections[0].entries[1].overrides = { is_featured: true };
    const state = run(open(content), [
      { type: 'override', kind: 'summary' },
      { type: 'override', kind: 'highlight', entryId: ROBOTICS, highlightId: BATCH },
      { type: 'override', kind: 'is_featured', entryId: ANALYTICS }
    ]);

    expect(introductionNeedsRefresh(state)).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ANALYTICS))).toBe(true);
  });

  it('refuses to clear an override on a deleted entry but lets the text change', () => {
    const state = open(overridden());
    const live = deleteEntry(profile(), ROBOTICS);
    const clear: Edit = { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' };

    expect(
      canClearOverride(state, live, { kind: 'field', entryId: ROBOTICS, key: 'position' })
    ).toBe(false);
    expect(applyEdit(state, clear, live)).toBe(state);

    const edited = applyEdit(state, { ...clear, value: 'Principal' }, live);
    expect(entry(edited, ROBOTICS).fields).toEqual({ position: 'Principal' });
  });

  it('refuses to clear overrides of a deleted section or summary variant', () => {
    const content = overridden();
    content.basics.overrides = { headline: 'H', summary: 'S' };
    const state = open(content);
    const live = profile();
    live.sections = live.sections.filter((s) => s.id !== WORK);
    live.basics.summary_variants = [];

    expect(canClearOverride(state, live, { kind: 'title', sectionId: WORK })).toBe(false);
    expect(canClearOverride(state, live, { kind: 'headline' })).toBe(false);
    expect(canClearOverride(state, live, { kind: 'summary' })).toBe(false);
  });

  it('lets an override the base never had be removed from a deleted entry', () => {
    const live = deleteEntry(profile(), ROBOTICS);
    const state = run(
      open(),
      [
        { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position', value: 'Lead' },
        { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' }
      ],
      live
    );

    expect(entry(state, ROBOTICS).fields).toEqual({});
    expect(isDirty(state)).toBe(false);
  });
});

describe('summary variant', () => {
  it('refreshes the Introduction when it differs from the base', () => {
    const state = run(open(), [{ type: 'summaryVariant', id: DEFAULT_VARIANT }]);
    expect(introductionNeedsRefresh(state)).toBe(true);

    const back = run(state, [{ type: 'summaryVariant', id: PLATFORM_VARIANT }]);
    expect(introductionNeedsRefresh(back)).toBe(false);

    const none = run(state, [{ type: 'summaryVariant' }]);
    expect(none.draft.summaryVariantId).toBeUndefined();
    expect(introductionNeedsRefresh(none)).toBe(true);
  });
});

describe('whole-unit refresh', () => {
  it('marks the unit and keeps active overrides', () => {
    const state = run(open(overridden()), [
      { type: 'refresh', unit: 'contact' },
      { type: 'refresh', unit: 'introduction' },
      { type: 'refresh', unit: 'title', sectionId: WORK },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS }
    ]);

    expect(contactNeedsRefresh(state)).toBe(true);
    expect(introductionNeedsRefresh(state)).toBe(true);
    expect(titleNeedsRefresh(state, section(state, WORK))).toBe(true);
    expect(entryNeedsRefresh(state, entry(state, ROBOTICS))).toBe(true);
    expect(entry(state, ROBOTICS).fields).toEqual({ position: 'Staff Data Engineer' });
    expect(state.draft.headline).toBe('Principal Data Engineer');
  });

  it('drops highlights deleted from the live entry, with their overrides', () => {
    const live = profile();
    const data = liveEntry(live, ROBOTICS).data;
    data.highlights = [{ id: STREAMING, text: 'Kept' }];
    const state = run(
      open(overridden()),
      [{ type: 'refresh', unit: 'entry', entryId: ROBOTICS }],
      live
    );

    expect(entry(state, ROBOTICS).highlightIds).toEqual([STREAMING]);
    expect(entry(state, ROBOTICS).highlights).toEqual({});
  });

  it('refuses a deleted source', () => {
    const live = deleteEntry(profile(), ROBOTICS);
    live.sections = live.sections.filter((s) => s.id !== SKILLS);
    live.basics.summary_variants = [];
    const state = open();

    expect(canRefresh(state, live, { unit: 'entry', entryId: ROBOTICS })).toBe(false);
    expect(canRefresh(state, live, { unit: 'title', sectionId: SKILLS })).toBe(false);
    expect(canRefresh(state, live, { unit: 'introduction' })).toBe(false);
    expect(canRefresh(state, live, { unit: 'contact' })).toBe(true);
    expect(run(state, [{ type: 'refresh', unit: 'entry', entryId: ROBOTICS }], live)).toBe(state);
  });
});

describe('history', () => {
  it('undoes and redoes edits, counting each one in draft_generation', () => {
    const start = open();
    const edited = run(start, [
      { type: 'metadata', changes: { title: 'A' } },
      { type: 'move', sectionId: SKILLS, direction: 'up' }
    ]);
    expect(edited.draftGeneration).toBe(2);

    const undone = undo(undo(edited));
    expect(undone.draft).toEqual(start.draft);
    expect(undone.draftGeneration).toBe(4);
    expect(isDirty(undone)).toBe(false);

    const redone = redo(redo(undone));
    expect(redone.draft).toEqual(edited.draft);
    expect(redone.draftGeneration).toBe(6);
  });

  it('drops the redo stack on a new edit and ignores empty stacks', () => {
    const start = open();
    expect(undo(start)).toBe(start);
    expect(redo(start)).toBe(start);

    const state = run(undo(run(start, [{ type: 'metadata', changes: { title: 'A' } }])), [
      { type: 'metadata', changes: { title: 'B' } }
    ]);
    expect(redo(state)).toBe(state);
  });

  it('records nothing for an edit that changes nothing', () => {
    const state = open();

    expect(run(state, [{ type: 'metadata', changes: { company: 'Acme Corp' } }])).toBe(state);
    expect(run(state, [{ type: 'refresh', unit: 'entry', entryId: 'nope' }])).toBe(state);
    expect(run(state, [{ type: 'override', kind: 'title', sectionId: 'nope', value: 'T' }])).toBe(
      state
    );
  });

  it('keeps the latest 100 steps', () => {
    let state = open();
    for (let i = 0; i < 105; i++) {
      state = run(state, [{ type: 'metadata', changes: { title: `T${i}` } }]);
    }

    expect(state.past).toHaveLength(100);
  });

  it('never changes the state it was given', () => {
    const state = open(overridden());
    const before = structuredClone(state);
    run(state, [
      { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: BATCH, on: false },
      { type: 'move', sectionId: WORK, entryId: ANALYTICS, direction: 'up' },
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS }
    ]);

    expect(state).toEqual(before);
  });
});

describe('stale saves', () => {
  it('is stale once the head moved past the base', () => {
    const state = open();

    expect(isStale(state)).toBe(false);
    expect(isStale(withExpectedVersion(state, 3))).toBe(true);
    expect(isStale(createDraft(profile()))).toBe(false);
  });
});

describe('theme and template version', () => {
  const opened = () =>
    openRevision({
      operation: 'append',
      documentId: 'doc-1',
      version: 1,
      content: created(),
      themeOverrides: { colors: { accent: '#1e3a5f' } },
      templateVersion: 1
    });
  const edit = (state: DraftState, ...edits: Edit[]) =>
    edits.reduce((next, e) => applyEdit(next, e, profile()), state);

  it('starts a new resume with no overrides and no template version', () => {
    const { draft } = createDraft(profile());

    expect(draft.themeOverrides).toEqual({});
    expect(draft).not.toHaveProperty('templateVersion');
  });

  it('opens a revision with its overrides and template version', () => {
    expect(opened().draft).toMatchObject({
      themeOverrides: { colors: { accent: '#1e3a5f' } },
      templateVersion: 1
    });
    expect(isDirty(opened())).toBe(false);
  });

  it('sets a nested setting beside the others, as one undo step', () => {
    const state = edit(opened(), {
      type: 'themeOverride',
      field: 'page.margins_mm.top',
      value: 14
    });

    expect(state.draft.themeOverrides).toEqual({
      colors: { accent: '#1e3a5f' },
      page: { margins_mm: { top: 14 } }
    });
    expect(isDirty(state)).toBe(true);
    expect(undo(state).draft).toEqual(state.saved);
    expect(isDirty(undo(state))).toBe(false);
    expect(redo(undo(state)).draft).toEqual(state.draft);
  });

  it('prunes the groups a reset leaves empty', () => {
    const set = edit(opened(), { type: 'themeOverride', field: 'page.margins_mm.top', value: 14 });

    const state = edit(set, { type: 'resetThemeOverride', field: 'page.margins_mm.top' });

    expect(state.draft.themeOverrides).toEqual({ colors: { accent: '#1e3a5f' } });
    expect(isDirty(state)).toBe(false);
  });

  it('adds no undo step for resetting what is not overridden', () => {
    const state = opened();

    expect(edit(state, { type: 'resetThemeOverride', field: 'fonts.body' })).toBe(state);
  });

  it('clears every override, which can be undone', () => {
    const state = edit(opened(), { type: 'resetAllThemeOverrides' });

    expect(state.draft.themeOverrides).toEqual({});
    expect(isDirty(state)).toBe(true);
    expect(undo(state).draft.themeOverrides).toEqual({ colors: { accent: '#1e3a5f' } });
  });

  it('takes a newer template version as a change', () => {
    const state = edit(opened(), { type: 'templateVersion', version: 2 });

    expect(state.draft.templateVersion).toBe(2);
    expect(isDirty(state)).toBe(true);
    expect(undo(state).draft.templateVersion).toBe(1);
  });

  it('refuses a template version on a new resume', () => {
    const state = createDraft(profile());

    expect(edit(state, { type: 'templateVersion', version: 2 })).toBe(state);
  });
});
