import { describe, expect, it } from 'vitest';
import {
  applyEdit,
  createDraft,
  openRevision,
  undo,
  type DraftState,
  type Edit,
  type ResumeContent
} from './draft-state.ts';
import {
  afterSave,
  describeUnit,
  draftContent,
  editDraft,
  editorRows,
  hasErrors,
  introductionValues,
  isEmptyProfile,
  isSourceConflict,
  isStaleVersion,
  titleError,
  unprovenJdText
} from './editor-view.ts';
import type { DraftRecord } from '../drafts/storage.ts';
import {
  ANALYTICS,
  BATCH,
  created,
  deleteEntry,
  liveEntry,
  MENTOR,
  overridden,
  profile,
  ROBOTICS,
  SKILL,
  SKILLS,
  WORK
} from './fixtures.ts';
import { buildSaveRequest } from './request-builder.ts';
import { diffDocumentRevisions } from '../documents/diff.ts';

// The fixture profile defines only highlights; these add the overridable fields under test.
function withFields() {
  const data = profile();
  for (const definition of data.field_definitions) {
    definition.fields.push(
      { key: 'position', kind: 'text', label: 'Position', required: true },
      { key: 'summary', kind: 'longtext', label: 'Summary', required: false }
    );
  }
  return data;
}

function open(content: ResumeContent = created()): DraftState {
  return openRevision({ operation: 'append', documentId: 'doc', version: 1, content });
}

const run = (state: DraftState, ...edits: Edit[]) =>
  edits.reduce((s, edit) => applyEdit(s, edit, profile()), state);

const section = (state: DraftState, id: string, data = profile()) =>
  editorRows(state, data).find((s) => s.id === id)!;

const entry = (state: DraftState, sectionId: string, id: string, data = profile()) =>
  section(state, sectionId, data).entries.find((e) => e.id === id)!;

describe('editorRows', () => {
  it('lists the resume rows in order, then the profile rows left off', () => {
    const rows = editorRows(open(), profile());
    const carried = created().sections.map((s) => s.section_id);
    expect(rows.slice(0, carried.length).map((s) => s.id)).toEqual(carried);
    expect(rows.slice(0, carried.length).every((s) => s.included)).toBe(true);
    expect(rows.slice(carried.length).every((s) => !s.included && s.entries.length === 0)).toBe(
      true
    );
    expect(rows[0].canMoveUp).toBe(false);
    expect(rows[carried.length - 1].canMoveDown).toBe(false);
  });

  it('shows the carried text, not newer profile text, until a refresh is needed', () => {
    const data = profile();
    liveEntry(data, ROBOTICS).data.position = 'Changed in profile';
    data.field_definitions = withFields().field_definitions;
    const position = () =>
      entry(open(), WORK, ROBOTICS, data).fields.find((f) => f.key === 'position')!;
    expect(position()).toMatchObject({ overridden: false, canReset: false });
    expect(position().value).not.toBe('Changed in profile');
  });

  it('shows overrides, and the text a reset would restore once cleared', () => {
    const state = open(overridden());
    const target = overridden()
      .sections.flatMap((s) => s.entries.map((e) => ({ section: s.section_id, e })))
      .find(({ e }) => e.overrides?.fields)!;
    const [key, value] = Object.entries(target.e.overrides!.fields!)[0];
    const data = withFields();
    const row = (from = data) =>
      entry(state, target.section, target.e.entry_id, from).fields.find((f) => f.key === key);
    expect(row()).toMatchObject({ value, overridden: true, canReset: true });

    const gone = deleteEntry(withFields(), target.e.entry_id);
    expect(entry(state, target.section, target.e.entry_id, gone).removed).toBe(true);
    expect(row(gone)).toMatchObject({ value, canReset: false });
  });

  it('puts selected highlights first in resume order and keeps the rest toggleable', () => {
    const off = run(open(), {
      type: 'toggle',
      sectionId: WORK,
      entryId: ROBOTICS,
      highlightId: BATCH,
      on: false
    });
    const rows = entry(off, WORK, ROBOTICS).highlights;
    const batch = rows.find((h) => h.id === BATCH)!;
    expect(batch).toMatchObject({ selected: false, canMoveUp: false, canMoveDown: false });
    expect(batch.value).not.toBe('');
    expect(rows.at(-1)!.selected).toBe(false);
    expect(rows[0]).toMatchObject({ selected: true, canMoveUp: false });
  });

  it('offers compact only on work and featured only on skills, without highlights', () => {
    const work = entry(open(), WORK, ROBOTICS);
    expect(work.compact).toBeDefined();
    expect(work.featured).toBeUndefined();
    const skill = entry(open(), SKILLS, SKILL);
    expect(skill.compact).toBeUndefined();
    expect(skill.featured).toBeDefined();
    expect(skill.highlights).toEqual([]);
  });

  it('records a compact choice as an override', () => {
    const state = run(open(), {
      type: 'override',
      kind: 'display_style',
      entryId: ROBOTICS,
      value: 'compact'
    });
    expect(entry(state, WORK, ROBOTICS).compact).toMatchObject({ value: true, overridden: true });
  });

  it('gives an entry left off only its heading, taken from the profile', () => {
    const data = profile();
    const state = createDraft(data);
    state.draft.sections.find((s) => s.id === WORK)!.entries.pop();
    const rows = section(state, WORK, data).entries;
    const left = rows.at(-1)!;
    expect(left).toMatchObject({ included: false, fields: [], highlights: [] });
    expect(left.heading).not.toBe('');
  });

  it('reports what a save would refuse', () => {
    expect(hasErrors(open(), editorRows(open(), profile()))).toBe(false);
    for (const edit of [
      { type: 'metadata', changes: { title: ' ' } },
      { type: 'override', kind: 'title', sectionId: WORK, value: '' },
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position', value: ' ' },
      { type: 'override', kind: 'highlight', entryId: ROBOTICS, highlightId: MENTOR, value: '' }
    ] satisfies Edit[]) {
      const data = withFields();
      const state = run(open(), edit);
      expect(hasErrors(state, editorRows(state, data)), edit.type).toBe(true);
    }
    expect(titleError('x')).toBeUndefined();
  });
});

describe('introductionValues', () => {
  it('shows the override, else what a save would freeze', () => {
    const base = created().basics;
    expect(introductionValues(open(), profile()).headline.value).toBe(base.headline);
    const state = run(open(), { type: 'override', kind: 'headline', value: '' });
    expect(introductionValues(state, profile()).headline).toMatchObject({
      value: '',
      overridden: true,
      canReset: true
    });
  });

  it('flags a selected variant the profile no longer has', () => {
    const state = run(open(), { type: 'summaryVariant', id: 'gone' });
    expect(introductionValues(state, profile()).missingVariant).toBe(true);
  });
});

describe('editDraft', () => {
  const type = (title: string): Edit => ({ type: 'metadata', changes: { title } });

  it('keeps merged typing as one undo step', () => {
    const first = editDraft(open(), type('a'), profile());
    const second = editDraft(first, type('ab'), profile(), true);
    expect(second.past).toEqual(first.past);
    expect(second.draft.metadata.title).toBe('ab');
    expect(editDraft(second, type('ab'), profile(), true)).toBe(second);
  });
});

describe('afterSave', () => {
  const saved = { documentId: 'doc', version: 2, content: created(), jdText: '' };

  it('reopens the saved revision when nothing was edited since', () => {
    const state = run(open(), { type: 'metadata', changes: { title: 'Sent' } });
    const next = afterSave(state, saved, true);
    expect(next).toMatchObject({ baseVersion: 2, expectedVersion: 2, past: [] });
    expect(next.draft).toEqual(next.saved);
    expect(next.draftGeneration).toBe(state.draftGeneration);
  });

  it('keeps newer edits on the new base', () => {
    const state = run(open(), { type: 'metadata', changes: { title: 'Newer' } });
    const next = afterSave(state, saved, false);
    expect(next.draft.metadata.title).toBe('Newer');
    expect(next.saved.metadata.title).toBe(created().document.title);
    expect(next).toMatchObject({ baseVersion: 2, expectedVersion: 2 });
  });

  it('takes the head job description after newer edits when this save did not send one', () => {
    const state = run(open(), { type: 'metadata', changes: { title: 'Newer' } });
    const next = afterSave(state, { ...saved, jdText: 'From the agent' }, false);
    expect(next.draft.metadata).toMatchObject({ title: 'Newer', jdText: 'From the agent' });
  });

  it('does not bring the old job description back through undo', () => {
    const state = run(
      open(),
      { type: 'metadata', changes: { title: 'Newer' } },
      { type: 'metadata', changes: { jdText: 'Mine' } }
    );
    const next = afterSave(state, { ...saved, jdText: 'From the agent' }, false);
    expect(next.draft.metadata.jdText).toBe('Mine');
    expect(undo(next).draft.metadata.jdText).toBe('From the agent');
  });

  it('keeps a job description put back while the one that was sent saved', () => {
    const state = run(open(), { type: 'metadata', changes: { title: 'Newer' } });
    const next = afterSave(state, { ...saved, jdText: 'Sent', jdSent: true }, false);
    expect(next.draft.metadata.jdText).toBe(state.draft.metadata.jdText);
  });
});

describe('describeUnit', () => {
  const rows = editorRows(open(), profile());
  const built = buildSaveRequest(open(), profile(), 'k');
  const body = built.ok ? built.body : null;

  it('names the unit by what was sent, or by its place when nothing was', () => {
    const work = rows.find((s) => s.id === WORK)!;
    const i = body!.content.sections.findIndex((s) => s.section_id === WORK);
    const j = body!.content.sections[i].entries.findIndex((e) => e.entry_id === ANALYTICS);
    const field = `content.sections[${i}].entries[${j}]`;
    const { heading, subtitle } = work.entries.find((e) => e.id === ANALYTICS)!;
    expect(describeUnit(field, body, rows)).toBe(`${work.name}: ${heading} · ${subtitle}`);
    expect(describeUnit(field, null, rows)).toBe(`${work.name}: ${heading} · ${subtitle}`);
    expect(describeUnit(`content.sections[${i}].title`, body, rows)).toBe(`Section "${work.name}"`);
  });

  it('names the basics units and passes other paths through', () => {
    expect(describeUnit('content.basics.contact', body, rows)).toBe('Contact details');
    expect(describeUnit('content.basics.introduction', body, rows)).toBe('Introduction');
    expect(describeUnit('title', body, rows)).toBe('title');
    expect(describeUnit('content.sections[99]', null, rows)).toBe('content.sections[99]');
  });

  it('tells the two 409s apart', () => {
    const conflict = (field: string) => ({
      code: 'conflict',
      message: 'm',
      details: [{ field, message: 'm' }]
    });
    expect(isSourceConflict(409, conflict('content.basics.contact'))).toBe(true);
    expect(isSourceConflict(409, conflict('expected_version'))).toBe(false);
    expect(isStaleVersion(409, conflict('expected_version'))).toBe(true);
  });
});

describe('profile rows that have gone', () => {
  const holderOf = (highlightId: string) => {
    for (const s of created().sections) {
      const e = s.entries.find((e) =>
        (e.data.highlights as { id: string }[] | undefined)?.some((h) => h.id === highlightId)
      );
      if (e) return { sectionId: s.section_id, entryId: e.entry_id };
    }
    throw new Error('highlight not carried');
  };

  // A save without the entry, with newer metadata typed before the revision was read back.
  function readBackWithout(state: DraftState, entryId: string) {
    const newer = run(state, { type: 'metadata', changes: { title: 'Newer' } });
    const content = created();
    for (const s of content.sections) s.entries = s.entries.filter((e) => e.entry_id !== entryId);
    return afterSave(newer, { documentId: 'doc', version: 2, content, jdText: '' }, false);
  }

  it('leaves out an unchecked entry that neither the base nor the profile has', () => {
    const { sectionId, entryId } = holderOf(BATCH);
    const off = run(open(), { type: 'toggle', sectionId, entryId, on: false });
    const gone = deleteEntry(profile(), entryId);
    const rows = section(readBackWithout(off, entryId), sectionId, gone).entries;
    expect(rows.map((e) => e.id)).not.toContain(entryId);
  });

  it('keeps a checked one so that it can be unchecked', () => {
    const { sectionId, entryId } = holderOf(BATCH);
    const gone = deleteEntry(profile(), entryId);
    const row = entry(readBackWithout(open(), entryId), sectionId, entryId, gone);
    expect(row).toMatchObject({ included: true, removed: true });
  });

  it('shows a carried highlight the refreshed request drops as off and removed', () => {
    const { sectionId, entryId } = holderOf(BATCH);
    const fresh = '01960a3e-a000-7c00-8000-000000000399';
    const data = profile();
    liveEntry(data, entryId).data.highlights = [{ id: fresh, text: 'Added later' }];
    const state = editDraft(
      open(),
      { type: 'toggle', sectionId, entryId, highlightId: fresh, on: true },
      data
    );

    const rows = entry(state, sectionId, entryId, data).highlights;
    expect(rows.find((h) => h.id === BATCH)).toMatchObject({ selected: false, removed: true });
    expect(rows.find((h) => h.id === fresh)).toMatchObject({ selected: true, removed: false });

    const built = buildSaveRequest(state, data, 'key');
    if (!built.ok) throw new Error('not built');
    const sent = built.body.content.sections
      .flatMap((s) => s.entries)
      .find((e) => e.entry_id === entryId);
    expect(sent?.highlight_ids).toEqual(rows.filter((h) => h.selected).map((h) => h.id));
  });

  it('sends a toggle alone as carried, with nothing to refresh', () => {
    const { sectionId, entryId } = holderOf(BATCH);
    const state = run(open(), { type: 'toggle', sectionId, entryId, on: false });
    const built = buildSaveRequest(state, profile(), 'key');
    if (!built.ok) throw new Error('not built');
    const { basics, sections } = built.body.content;
    expect(basics).toMatchObject({ refresh_contact: false, refresh_introduction: false });
    expect(basics.expected_contact).toBeUndefined();
    expect(basics.expected_introduction).toBeUndefined();
    for (const s of sections) {
      expect(s.refresh_title).toBe(false);
      expect(s.expected_section_title).toBeUndefined();
      for (const e of s.entries) {
        expect(e.refresh).toBe(false);
        expect(e.expected_entry).toBeUndefined();
      }
    }
    expect(sections.flatMap((s) => s.entries).map((e) => e.entry_id)).not.toContain(entryId);
  });
});

describe('moving past a highlight the save drops', () => {
  // BATCH leaves the profile, and turning a new highlight on makes the entry read the profile.
  function withDropped() {
    const carried = created().sections.flatMap((s) =>
      s.entries.map((e) => ({
        sectionId: s.section_id,
        entryId: e.entry_id,
        ids: ((e.data.highlights ?? []) as { id: string }[]).map((h) => h.id)
      }))
    );
    const { sectionId, entryId, ids } = carried.find((e) => e.ids.includes(BATCH))!;
    const fresh = '01960a3e-a000-7c00-8000-000000000399';
    const data = profile();
    const live = liveEntry(data, entryId);
    const kept = (live.data.highlights as { id: string; text: string }[]).filter(
      (h) => h.id !== BATCH
    );
    live.data.highlights = [...kept, { id: fresh, text: 'Added later' }];
    const state = editDraft(
      open(),
      { type: 'toggle', sectionId, entryId, highlightId: fresh, on: true },
      data
    );
    const sent = (s: DraftState) => {
      const built = buildSaveRequest(s, data, 'key');
      if (!built.ok) throw new Error('not built');
      return built.body.content.sections
        .flatMap((x) => x.entries)
        .find((e) => e.entry_id === entryId)!.highlight_ids!;
    };
    const rows = (s: DraftState) => entry(s, sectionId, entryId, data).highlights;
    return { sectionId, entryId, ids, fresh, data, state, sent, rows };
  }

  it.each(['up', 'down'] as const)('changes the saved order when moving %s', (direction) => {
    const { sectionId, entryId, data, state, sent } = withDropped();
    const before = sent(state);
    expect(before.length).toBeGreaterThan(1);
    const highlightId = direction === 'up' ? before[1] : before[0];
    const moved = editDraft(
      state,
      { type: 'move', sectionId, entryId, highlightId, direction },
      data
    );
    expect(sent(moved)).toEqual([before[1], before[0], ...before.slice(2)]);
  });

  it('offers a move only where the saved order can change', () => {
    const { state, sent, rows } = withDropped();
    const order = sent(state);
    const selected = rows(state).filter((h) => h.selected);
    expect(selected[0]).toMatchObject({ id: order[0], canMoveUp: false, canMoveDown: true });
    expect(selected.at(-1)).toMatchObject({ canMoveUp: true, canMoveDown: false });
  });
});

describe('isEmptyProfile', () => {
  it('needs no name, no headline and no entries', () => {
    const blank = profile();
    blank.basics.name = ' ';
    blank.basics.title = '';
    for (const section of blank.sections) section.entries = [];
    expect(isEmptyProfile(blank)).toBe(true);

    expect(isEmptyProfile({ ...blank, basics: { ...blank.basics, name: 'Maya' } })).toBe(false);
    expect(isEmptyProfile({ ...blank, basics: { ...blank.basics, title: 'Engineer' } })).toBe(
      false
    );
    expect(isEmptyProfile({ ...blank, sections: profile().sections })).toBe(false);
  });
});

describe('draftContent', () => {
  const template = { id: 't', version: 1 };
  const compare = (older: ResumeContent, newer: ResumeContent) =>
    diffDocumentRevisions(
      { content_schema_version: 1, content: older, template },
      { content_schema_version: 1, content: newer, template }
    )!;

  it.each([
    ['a plain revision', created],
    ['a revision with overrides', overridden]
  ])('reads as %s when nothing is edited, whatever the profile holds now', (_name, revision) => {
    const data = profile();
    liveEntry(data, ROBOTICS).data.position = 'Renamed since';
    const diff = compare(revision(), draftContent(open(revision()), data));
    expect(diff.groups).toEqual([]);
  });

  it('shows what the member reworded and left off', () => {
    const state = run(
      open(),
      { type: 'metadata', changes: { title: 'Retitled' } },
      {
        type: 'override',
        kind: 'highlight',
        entryId: ROBOTICS,
        highlightId: BATCH,
        value: 'My own wording'
      },
      { type: 'toggle', sectionId: SKILLS, on: false }
    );
    const content = draftContent(state, profile());

    expect(content.document.title).toBe('Retitled');
    expect(content.sections.map((s) => s.section_id)).not.toContain(SKILLS);
    const robotics = content.sections
      .flatMap((s) => s.entries)
      .find((e) => e.entry_id === ROBOTICS)!;
    expect(robotics.data.highlights).toContainEqual({ id: BATCH, text: 'My own wording' });
    expect(compare(created(), content).groups.map((g) => g.kind)).toContain('removed');
  });

  it('reads a new resume from the profile, leaving off what is gone', () => {
    const state = createDraft(profile(), { title: 'New' });
    const content = draftContent(state, deleteEntry(profile(), ROBOTICS));
    const ids = content.sections.flatMap((s) => s.entries).map((e) => e.entry_id);
    expect(ids).toContain(ANALYTICS);
    expect(ids).not.toContain(ROBOTICS);
  });
});

describe('unprovenJdText', () => {
  const view = { document: { version: 2, jd_text: 'Newer' } };
  const record = (changes: object = {}) =>
    ({
      operation: 'append',
      base_version: 1,
      metadata: { jdText: 'Older' },
      pending_request: null,
      ...changes
    }) as unknown as DraftRecord;

  it('offers the draft’s text when nothing says whether it was edited', () => {
    expect(unprovenJdText(record(), view)).toBe('Older');
  });

  it.each([
    ['records what it was opened on', { opened_jd_text: 'Older' }],
    ['is on the head', { base_version: 2 }],
    ['is not an append', { operation: 'create' }],
    ['matches the head', { metadata: { jdText: 'Newer' } }],
    ['sent it', { pending_request: { body: { jd_text: 'Older' } } }],
    ['left it out of a stale save', { pending_request: { body: {}, unsaved_jd_text: true } }]
  ])('offers nothing when the draft %s', (_, changes) => {
    expect(unprovenJdText(record(changes), view)).toBeNull();
  });
});
