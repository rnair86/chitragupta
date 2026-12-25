import { describe, expect, it } from 'vitest';
import {
  applyEdit,
  createDraft,
  openRevision,
  type DraftState,
  type Edit,
  type ResumeContent
} from './draft-state.ts';
import {
  afterSave,
  describeUnit,
  editDraft,
  editorRows,
  hasErrors,
  introductionValues,
  isSourceConflict,
  isStaleVersion,
  titleError
} from './editor-view.ts';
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
    const heading = work.entries.find((e) => e.id === ANALYTICS)!.heading;
    expect(describeUnit(field, body, rows)).toBe(`${work.name}: ${heading}`);
    expect(describeUnit(field, null, rows)).toBe(`${work.name}: ${heading}`);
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
