import { describe, expect, it } from 'vitest';
import { applyEdit, createDraft, openRevision, undo, type Edit } from './draft-state.ts';
import { editAll } from './editor-view.ts';
import {
  conflictRows,
  detectProfileChanges,
  droppedUnderSave,
  unresolvedDrops,
  resolveIntroduction,
  reviewRows
} from './profile-changes.ts';
import { buildSaveRequest } from './request-builder.ts';
import {
  ANALYTICS,
  BATCH,
  DEFAULT_VARIANT,
  MENTOR,
  PLATFORM_VARIANT,
  ROBOTICS,
  SKILLS,
  STREAMING,
  WORK,
  created,
  deleteEntry,
  liveEntry,
  overridden,
  profile
} from './fixtures.ts';

const open = (content = created()) =>
  openRevision({ operation: 'append', documentId: 'doc-1', version: 1, content });

// The create fixture's work title and headline match the profile fixture.
const unchanged = () => detectProfileChanges(open(), profile());

describe('resolveIntroduction', () => {
  it('takes the variant headline, else basics.title', () => {
    const live = profile();

    expect(resolveIntroduction(live, PLATFORM_VARIANT)?.headline).toBe('Platform Data Engineer');
    expect(resolveIntroduction(live, DEFAULT_VARIANT)).toEqual({
      headline: 'Data Engineer',
      summary: 'Builds reliable data pipelines for small teams.'
    });
    expect(resolveIntroduction(live, undefined)).toEqual({ headline: 'Data Engineer' });
    expect(resolveIntroduction(live, 'gone')).toBeNull();
  });
});

describe('detectProfileChanges', () => {
  it('lists a highlight left off the revision only once the entry version moves', () => {
    expect(unchanged()).toEqual([]);

    const live = profile();
    liveEntry(live, ROBOTICS).version += 1;
    expect(detectProfileChanges(open(), live)).toEqual([
      {
        unit: 'entry',
        sectionId: WORK,
        entryId: ROBOTICS,
        removed: false,
        fields: [],
        changedHighlights: [],
        highlightsNotInResume: [MENTOR],
        removedHighlights: []
      }
    ]);
  });

  it('lists a new highlight and a left-off one alike, again after later edits', () => {
    const fresh = '01960a3e-a000-7c00-8000-000000000399';
    const live = profile();
    const entry = liveEntry(live, ROBOTICS);
    (entry.data.highlights as object[]).push({ id: fresh, text: 'Written since the save' });
    entry.version += 1;
    const listed = [{ entryId: ROBOTICS, highlightsNotInResume: [MENTOR, fresh] }];
    expect(detectProfileChanges(open(), live)).toMatchObject(listed);

    entry.version += 1;
    expect(detectProfileChanges(open(), live)).toMatchObject(listed);
  });

  it('reports profile text that changed under an override', () => {
    const live = profile();
    live.basics.title = 'Ignored while the variant has a headline';
    live.sections[0].title = 'Employment';
    liveEntry(live, ROBOTICS).data.position = 'Data Engineer II';
    live.basics.summary_variants[1].headline = 'New headline';

    expect(detectProfileChanges(open(overridden()), live)).toMatchObject([
      { unit: 'introduction', fields: ['headline'] },
      { unit: 'title', sectionId: WORK, removed: false },
      { unit: 'entry', entryId: ROBOTICS, fields: ['position'] }
    ]);
  });

  it('stays quiet when an overridden entry only had its version bumped', () => {
    const content = overridden();
    // The entry carries every live highlight, so none can look newly added.
    content.sections[0].entries[0].data.highlights = [
      ...(content.sections[0].entries[0].data.highlights as object[]),
      { id: MENTOR, text: 'Mentored two junior engineers.' }
    ];
    const live = profile();
    liveEntry(live, ROBOTICS).version += 5;
    liveEntry(live, ANALYTICS).version += 1;
    content.sections[0].entries[1].data.highlights = liveEntry(live, ANALYTICS).data.highlights;
    live.sections[0].version += 1;
    live.basics.version += 1;

    expect(detectProfileChanges(open(content), live)).toEqual([]);
  });

  it('treats an absent field and an empty one as the same', () => {
    const content = overridden();
    content.sections[0].entries[0].source!.fields!.url = '';
    content.sections[0].entries[0].data.url = 'https://example.com';
    content.sections[0].entries[0].overrides!.fields!.url = 'https://example.com';
    const live = profile();
    liveEntry(live, ROBOTICS).data.url = undefined;
    live.basics.custom = { monogram: 'JE' };

    expect(detectProfileChanges(open(content), live)).toEqual([]);
  });

  it('reports changed contact details', () => {
    const live = profile();
    live.basics.email = 'new@example.com';
    live.basics.links = [];

    expect(detectProfileChanges(open(), live)).toEqual([
      { unit: 'contact', fields: ['email', 'links'] }
    ]);
  });

  it('follows an inherited headline to basics.title', () => {
    const content = created();
    content.basics.summary_variant_id = undefined;
    content.basics.summary = undefined;
    content.basics.headline = 'Data Engineer';
    const live = profile();
    expect(detectProfileChanges(open(content), live)).toEqual([]);

    live.basics.title = 'Staff Engineer';
    expect(detectProfileChanges(open(content), live)).toEqual([
      { unit: 'introduction', removed: false, fields: ['headline'] }
    ]);
  });

  it('reports a changed summary under an overridden one', () => {
    const content = overridden();
    content.basics.overrides = { summary: 'Mine' };
    content.basics.source = {
      summary: 'Designs streaming data platforms that product teams can trust.'
    };
    content.basics.headline = 'Platform Data Engineer';
    content.basics.summary = 'Mine';
    const live = profile();
    live.basics.summary_variants[1].summary = 'Different';

    expect(detectProfileChanges(open(content), live)).toContainEqual({
      unit: 'introduction',
      removed: false,
      fields: ['summary']
    });
  });

  it('marks deleted sources as removed', () => {
    const live = deleteEntry(profile(), ANALYTICS);
    live.sections = live.sections.filter((s) => s.id !== SKILLS);
    live.basics.summary_variants = [];

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { unit: 'introduction', removed: true },
      { unit: 'entry', entryId: ANALYTICS, removed: true },
      { unit: 'title', sectionId: SKILLS, removed: true },
      { unit: 'entry', removed: true }
    ]);
  });

  it('reports highlights edited or deleted in the live entry', () => {
    const live = profile();
    liveEntry(live, ROBOTICS).data.highlights = [{ id: STREAMING, text: 'Reworded' }];

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { entryId: ROBOTICS, changedHighlights: [STREAMING], removedHighlights: [BATCH] }
    ]);
  });

  it('reports display style and featured changes', () => {
    const live = profile();
    liveEntry(live, ROBOTICS).display_style = 'compact';
    liveEntry(live, '01960a3e-9000-7b00-8000-000000000205').is_featured = false;

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { entryId: ROBOTICS, fields: ['display_style'] },
      { fields: ['is_featured'] }
    ]);
  });

  it('skips units that a save resolves live anyway, and rows toggled off', () => {
    const live = profile();
    live.basics.email = 'new@example.com';
    live.sections[0].title = 'Employment';
    live.basics.summary_variants[1].summary = 'Different';
    liveEntry(live, ROBOTICS).data.position = 'Changed';
    liveEntry(live, ANALYTICS).data.position = 'Changed';
    const edits: Edit[] = [
      { type: 'refresh', unit: 'contact' },
      { type: 'refresh', unit: 'introduction' },
      { type: 'refresh', unit: 'title', sectionId: WORK },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS },
      { type: 'toggle', sectionId: WORK, entryId: ANALYTICS, on: false }
    ];
    const state = edits.reduce((s, e) => applyEdit(s, e, live), open());

    expect(detectProfileChanges(state, live)).toEqual([]);
  });

  it('has nothing to compare for a new resume until a source disappears', () => {
    const state = createDraft(profile());
    expect(detectProfileChanges(state, profile())).toEqual([]);

    expect(detectProfileChanges(state, deleteEntry(profile(), ROBOTICS))).toMatchObject([
      { unit: 'entry', entryId: ROBOTICS, removed: true }
    ]);
  });
});

describe('reviewRows', () => {
  const edited = (live = profile()) => {
    liveEntry(live, ROBOTICS).data.position = 'Principal Engineer';
    liveEntry(live, ROBOTICS).version += 1;
    return live;
  };

  it('shows before and after, and keeps wording of its own through a take', () => {
    const live = edited();
    const state = applyEdit(
      open(),
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position', value: 'Mine' },
      live
    );
    const [change] = reviewRows(state, live);
    expect(change).toMatchObject({
      take: { unit: 'entry', entryId: ROBOTICS },
      removed: false,
      lines: [{ after: 'Principal Engineer', kept: true }]
    });

    const taken = applyEdit(state, { type: 'refresh', unit: 'entry', entryId: ROBOTICS }, live);
    expect(reviewRows(taken, live)).toEqual([]);
    const built = buildSaveRequest(taken, live, 'key');
    if (!built.ok) throw new Error('not built');
    const sent = built.body.content.sections
      .flatMap((s) => s.entries)
      .find((e) => e.entry_id === ROBOTICS);
    expect(sent).toMatchObject({
      refresh: true,
      field_overrides: { position: 'Mine' },
      expected_entry: { data: { position: 'Principal Engineer' } }
    });
  });

  it('names a deleted highlight and the wording a take would drop', () => {
    const live = profile();
    const entry = liveEntry(live, ROBOTICS);
    entry.data.highlights = (entry.data.highlights as { id: string }[]).filter(
      (h) => h.id !== BATCH
    );
    entry.version += 1;
    const state = applyEdit(
      open(),
      { type: 'override', kind: 'highlight', entryId: ROBOTICS, highlightId: BATCH, value: 'Mine' },
      live
    );

    expect(reviewRows(state, live)[0].dropped).toEqual([{ text: 'Mine', edited: true }]);
    const taken = applyEdit(state, { type: 'refresh', unit: 'entry', entryId: ROBOTICS }, live);
    const draft = taken.draft.sections.flatMap((s) => s.entries).find((e) => e.id === ROBOTICS)!;
    expect(draft.highlightIds).not.toContain(BATCH);
    expect(draft.highlights).toEqual({});
  });

  it('offers nothing to take from a deleted entry, which still saves as carried', () => {
    const live = deleteEntry(profile(), ROBOTICS);
    expect(reviewRows(open(), live)).toMatchObject([{ take: null, removed: true }]);
    expect(buildSaveRequest(open(), live, 'key')).toMatchObject({ ok: true });
  });
});

describe('highlights deleted under a save', () => {
  const without = (live = profile()) => {
    const entry = liveEntry(live, ROBOTICS);
    entry.data.highlights = (entry.data.highlights as { id: string }[]).filter(
      (h) => h.id !== BATCH
    );
    return live;
  };
  // A taken entry with an edited highlight, sent before the profile lost it.
  const refused = () => {
    const before = profile();
    const state = [
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS },
      { type: 'override', kind: 'highlight', entryId: ROBOTICS, highlightId: BATCH, value: 'Mine' }
    ].reduce((next, edit) => applyEdit(next, edit as Edit, before), open());
    const built = buildSaveRequest(state, before, 'key');
    if (!built.ok) throw new Error('not built');
    return { state, drops: droppedUnderSave(built.body, without(), (f) => f) };
  };

  it('waits on the draft that still selects them, which is left as it was', () => {
    const { state, drops } = refused();
    expect(drops).toMatchObject([{ highlightId: BATCH, text: 'Mine', edited: true }]);
    expect(unresolvedDrops(state, without(), drops)).toEqual(drops);
    const entry = state.draft.sections.flatMap((s) => s.entries).find((e) => e.id === ROBOTICS)!;
    expect(entry.highlights).toEqual({ [BATCH]: 'Mine' });
  });

  it.each<[string, Edit]>([
    [
      'dropped',
      { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: BATCH, on: false }
    ],
    ['left out with its entry', { type: 'toggle', sectionId: WORK, entryId: ROBOTICS, on: false }]
  ])('stops waiting once it is %s, and waits again after undo', (_name, edit) => {
    const { state, drops } = refused();
    const answered = applyEdit(state, edit, without());
    expect(unresolvedDrops(answered, without(), drops)).toEqual([]);
    expect(unresolvedDrops(undo(answered), without(), drops)).toEqual(drops);
  });

  it('stops waiting if the profile has the highlight again', () => {
    const { state, drops } = refused();
    expect(unresolvedDrops(state, profile(), drops)).toEqual([]);
  });
});

describe('taking all changes', () => {
  it('is one undo step for every unit', () => {
    const live = profile();
    live.basics.phone = '+1 555 0199';
    live.sections.find((s) => s.id === WORK)!.title = 'Career';
    liveEntry(live, ROBOTICS).data.position = 'Principal Engineer';
    const before = open();
    const units = reviewRows(before, live).flatMap((r) => r.take ?? []);
    expect(units.map((u) => u.unit)).toEqual(['contact', 'title', 'entry']);

    const taken = editAll(
      before,
      units.map((unit) => ({ type: 'refresh', ...unit })),
      live
    );
    expect(reviewRows(taken, live)).toEqual([]);
    expect(undo(taken).draft).toEqual(before.draft);
    expect(undo(taken).past).toEqual([]);
  });
});

describe('conflictRows', () => {
  it('compares what the refused request expected with the profile read since', () => {
    const before = profile();
    const state = applyEdit(
      createDraft(before),
      { type: 'metadata', changes: { title: 'T' } },
      before
    );
    const built = buildSaveRequest(state, before, 'key');
    if (!built.ok) throw new Error('not built');
    const live = profile();
    live.basics.phone = '+1 555 0199';
    liveEntry(live, ROBOTICS).data.position = 'Principal Engineer';
    const at = built.body.content.sections.findIndex((s) => s.section_id === WORK);
    const j = built.body.content.sections[at].entries.findIndex((e) => e.entry_id === ROBOTICS);
    const field = `content.sections[${at}].entries[${j}]`;

    const rows = conflictRows(built.body, live, ['content.basics.contact', field], (f) => f);
    expect(rows).toMatchObject([
      { key: 'contact', lines: [{ label: 'Phone', after: '+1 555 0199' }] },
      { key: `entry:${ROBOTICS}`, lines: [{ after: 'Principal Engineer' }] }
    ]);

    expect(conflictRows(built.body, deleteEntry(live, ROBOTICS), [field], (f) => f)).toMatchObject([
      { removed: true }
    ]);
  });
});

it('reports a refused Introduction and section title, and removed sources of each', () => {
  const before = profile();
  const state = applyEdit(
    createDraft(before),
    { type: 'summaryVariant', id: DEFAULT_VARIANT },
    before
  );
  const built = buildSaveRequest(state, before, 'key');
  if (!built.ok) throw new Error('not built');
  const at = built.body.content.sections.findIndex((s) => s.section_id === WORK);
  const fields = ['content.basics.introduction', `content.sections[${at}].title`];
  const live = profile();
  live.basics.summary_variants.find((v) => v.id === DEFAULT_VARIANT)!.summary = 'Rewritten.';
  live.sections.find((s) => s.id === WORK)!.title = 'Career';

  expect(conflictRows(built.body, live, fields, (f) => f)).toMatchObject([
    { key: 'introduction', lines: [{ label: 'Summary', after: 'Rewritten.' }] },
    { key: `title:${WORK}`, lines: [{ after: 'Career' }] }
  ]);

  live.basics.summary_variants = [];
  live.sections = live.sections.filter((s) => s.id !== WORK);
  expect(conflictRows(built.body, live, fields, (f) => f)).toMatchObject([
    { removed: true },
    { removed: true }
  ]);
});

it('lists a changed Introduction, title and display style for review', () => {
  const live = profile();
  live.sections.find((s) => s.id === WORK)!.title = 'Career';
  for (const variant of live.basics.summary_variants) variant.headline = 'Staff Engineer';
  liveEntry(live, ROBOTICS).display_style = 'compact';

  const rows = reviewRows(open(), live);
  expect(rows.map((r) => r.take?.unit)).toEqual(['introduction', 'title', 'entry']);
  expect(rows[2].lines).toMatchObject([{ label: 'Display style', after: 'compact' }]);
});
