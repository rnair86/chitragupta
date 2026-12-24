import { describe, expect, it } from 'vitest';
import type { EntryTypeDefinition, ProfileEntry } from '#lib/api/client.ts';
import {
  addHighlight,
  displayFlag,
  draftFromEntry,
  enumLabel,
  entryFieldMessage,
  fieldHint,
  formatDateRange,
  layoutFields,
  moveHighlight,
  pruneBlankHighlights,
  removeHighlight,
  serializeEntryBody,
  toDisplayFlags,
  toEntryData,
  validateEntryDraft
} from './definition-form.ts';

const work: EntryTypeDefinition = {
  entry_type: 'work',
  fields: [
    { key: 'name', label: 'Company', kind: 'text', required: true },
    { key: 'position', label: 'Position', kind: 'text', required: true },
    {
      key: 'employment_type',
      label: 'Employment Type',
      kind: 'enum',
      required: false,
      enum_values: ['full_time', 'part_time', 'career_break']
    },
    { key: 'url', label: 'URL', kind: 'url', required: false },
    { key: 'startDate', label: 'Start Date', kind: 'date', required: true },
    { key: 'endDate', label: 'End Date', kind: 'date', required: false },
    { key: 'summary', label: 'Summary', kind: 'longtext', required: false },
    { key: 'keywords', label: 'Keywords', kind: 'list', required: false },
    { key: 'highlights', label: 'Highlights', kind: 'highlights', required: false }
  ]
};

const saved: ProfileEntry = {
  id: '01960a3e-9000-7b00-8000-000000000201',
  version: 4,
  display_style: 'full',
  is_featured: false,
  sort_order: 0,
  updated_at: '2026-12-10T22:00:00Z',
  data: {
    name: 'Example Robotics',
    position: 'Data Engineer',
    employment_type: 'full_time',
    startDate: '2022-03',
    keywords: ['Go', 'SQLite'],
    highlights: [
      { id: 'h1', text: 'Cut batch time.' },
      { id: 'h2', text: 'Mentored two engineers.' }
    ],
    custom: { team_size: 4 }
  }
};

describe('definition form state', () => {
  it('starts a new entry with every field empty and no highlights', () => {
    const draft = draftFromEntry(work);
    expect(draft.values).toEqual({
      name: '',
      position: '',
      employment_type: '',
      url: '',
      startDate: '',
      endDate: '',
      summary: '',
      keywords: ''
    });
    expect(draft.highlights).toEqual([]);
  });

  it('round-trips a saved entry, keeping highlight IDs and custom', () => {
    const draft = draftFromEntry(work, saved);
    expect(draft.values.keywords).toBe('Go\nSQLite');
    expect(draft.highlights.map((h) => h.id)).toEqual(['h1', 'h2']);
    expect(toEntryData(work, draft, saved)).toEqual(saved.data);
  });

  it('gives each highlight row a distinct key, including new rows', () => {
    const draft = draftFromEntry(work, saved);
    addHighlight(draft);
    addHighlight(draft);
    const keys = draft.highlights.map((h) => h.key);
    expect(new Set(keys).size).toBe(4);
    expect(draft.highlights[2].id).toBe('');
  });

  it('leaves empty values out, splits list lines and folds highlight newlines', () => {
    const draft = draftFromEntry(work);
    draft.values.name = 'Acme';
    draft.values.position = 'Engineer';
    draft.values.startDate = '2020';
    draft.values.keywords = ' Go \n\n Rust ';
    addHighlight(draft);
    draft.highlights[0].text = 'Line one\nline two';
    addHighlight(draft);
    expect(toEntryData(work, draft)).toEqual({
      name: 'Acme',
      position: 'Engineer',
      startDate: '2020',
      keywords: ['Go', 'Rust'],
      highlights: [{ text: 'Line one line two' }]
    });
  });

  it('sends kept highlights with their IDs and new ones without', () => {
    const draft = draftFromEntry(work, saved);
    moveHighlight(draft, 1, -1);
    addHighlight(draft);
    draft.highlights[2].text = 'Moved jobs to Go.';
    removeHighlight(draft, 1);
    expect(toEntryData(work, draft, saved).highlights).toEqual([
      { id: 'h2', text: 'Mentored two engineers.' },
      { text: 'Moved jobs to Go.' }
    ]);
  });

  it('ignores moves past either end', () => {
    const draft = draftFromEntry(work, saved);
    expect(moveHighlight(draft, 0, -1)).toBe(false);
    expect(moveHighlight(draft, 1, 1)).toBe(false);
    expect(draft.highlights.map((h) => h.id)).toEqual(['h1', 'h2']);
    expect(moveHighlight(draft, 0, 1)).toBe(true);
    expect(draft.highlights.map((h) => h.id)).toEqual(['h2', 'h1']);
  });

  it('flags missing required fields and malformed dates before sending', () => {
    const draft = draftFromEntry(work);
    draft.values.name = 'Acme';
    draft.values.startDate = '2023-2';
    draft.values.endDate = '2023-02-30';
    expect(validateEntryDraft(work, draft)).toEqual([
      { field: 'data.position', message: 'Position is required.' },
      {
        field: 'data.startDate',
        message: 'Start Date must be a date written YYYY, YYYY-MM or YYYY-MM-DD.'
      },
      { field: 'data.endDate', message: 'End Date must be a real calendar date.' }
    ]);
  });

  it('accepts leap days and partial dates', () => {
    const draft = draftFromEntry(work);
    Object.assign(draft.values, { name: 'A', position: 'B', startDate: '2024-02-29' });
    draft.values.endDate = '2025';
    expect(validateEntryDraft(work, draft)).toEqual([]);
  });

  it('shows contract enum values in plain words', () => {
    expect(enumLabel('full_time')).toBe('Full-time');
    expect(enumLabel('part_time')).toBe('Part-time');
    expect(enumLabel('career_break')).toBe('Career break');
    expect(enumLabel('coming_soon')).toBe('Coming soon');
    expect(enumLabel('active')).toBe('Active');
  });

  it('words server details with the field label and highlight position', () => {
    expect(entryFieldMessage(work, { field: 'data.startDate', message: 'must be a date' })).toBe(
      'Start Date must be a date.'
    );
    expect(
      entryFieldMessage(work, { field: 'data.highlights.text', index: 1, message: 'is required' })
    ).toBe('Highlight 2 is required.');
    expect(entryFieldMessage(work, { field: 'data.salary', message: 'is not a field' })).toBe(
      'This field is not a field.'
    );
  });

  it('hints only where the label and placeholder are not enough', () => {
    expect(fieldHint('work', work.fields[5])).toBe('Leave empty for a current role.');
    expect(fieldHint('work', work.fields[4])).toBeUndefined();
    expect(fieldHint('work', work.fields[7])).toBe('One per line.');
    expect(fieldHint('work', work.fields[0])).toBeUndefined();
  });

  it('lays out text in pairs, dates and choices in a row of three, long fields full width', () => {
    expect(layoutFields(work).map((f) => `${f.field.key}:${f.span}`)).toEqual([
      'name:half',
      'position:half',
      'url:full',
      'startDate:third',
      'endDate:third',
      'employment_type:third',
      'summary:full',
      'keywords:full'
    ]);
  });

  it('pairs short fields on phones and gives an odd one out the full row', () => {
    expect(layoutFields(work).map((f) => `${f.field.key}:${f.narrowSpan}`)).toEqual([
      'name:full',
      'position:full',
      'url:full',
      'startDate:half',
      'endDate:half',
      'employment_type:full',
      'summary:full',
      'keywords:full'
    ]);
  });

  it('widens a lone text field and splits two short fields in half', () => {
    const def: EntryTypeDefinition = {
      entry_type: 'project',
      fields: [
        { key: 'name', label: 'Name', kind: 'text', required: true },
        { key: 'startDate', label: 'Start Date', kind: 'date', required: false },
        { key: 'endDate', label: 'End Date', kind: 'date', required: false },
        { key: 'highlights', label: 'Highlights', kind: 'highlights', required: false }
      ]
    };
    expect(layoutFields(def).map((f) => `${f.field.key}:${f.span}`)).toEqual([
      'name:full',
      'startDate:half',
      'endDate:half'
    ]);
  });

  it('formats a date range, showing Present for a current role', () => {
    expect(formatDateRange('work', { startDate: '2022-03' })).toBe('2022-03 – Present');
    expect(formatDateRange('work', { startDate: '2019-06', endDate: '2022-02' })).toBe(
      '2019-06 – 2022-02'
    );
    expect(formatDateRange('project', { startDate: '2024' })).toBe('2024');
    expect(formatDateRange('award', { date: '2021-05' })).toBe('2021-05');
    expect(formatDateRange('skill', { name: 'Go' })).toBe('');
    // An optional start: a graduation date alone still shows.
    expect(formatDateRange('education', { endDate: '2024-05' })).toBe('2024-05');
  });

  it('drops blank highlight rows so server indexes match the rows on screen', () => {
    const draft = draftFromEntry(work, saved);
    addHighlight(draft);
    draft.highlights[0].text = '  \n ';
    pruneBlankHighlights(draft);
    expect(draft.highlights.map((h) => h.id)).toEqual(['h2']);
  });

  it('serializes integers beyond the safe range so the server reads them as the same number', () => {
    const body = serializeEntryBody({
      expected_version: 2,
      data: { name: 'A', custom: { big: 1e20, small: 42, ratio: 0.1, neg: -1e18, list: [2 ** 60] } }
    });
    expect(body).toBe(
      '{"expected_version":2,"data":{"name":"A","custom":{"big":1e+20,"small":42,"ratio":0.1,"neg":-1e+18,"list":[1.152921504606847e+18]}}}'
    );
    expect(JSON.parse(body).data.custom.big).toBe(1e20);
  });

  it('serializes strings, nulls and nesting like JSON.stringify', () => {
    const value = { a: 'quote " and \\ and \u2028', b: null, c: [true, false, { d: [] }] };
    expect(serializeEntryBody(value)).toBe(JSON.stringify(value));
  });
});

describe('display flags', () => {
  const of = (entry_type: EntryTypeDefinition['entry_type']): EntryTypeDefinition => ({
    entry_type,
    fields: [{ key: 'name', label: 'Name', kind: 'text', required: true }]
  });

  it('offers compact on work and volunteer, featured on skill, and nothing elsewhere', () => {
    expect(displayFlag('work')).toBe('compact');
    expect(displayFlag('volunteer')).toBe('compact');
    expect(displayFlag('skill')).toBe('featured');
    for (const type of ['education', 'project', 'language', 'interest', 'custom']) {
      expect(displayFlag(type)).toBeUndefined();
    }
  });

  it('starts from the saved flag and is off for a new entry', () => {
    expect(draftFromEntry(work).flagged).toBe(false);
    expect(draftFromEntry(work, saved).flagged).toBe(false);
    expect(draftFromEntry(work, { ...saved, display_style: 'compact' }).flagged).toBe(true);
    expect(draftFromEntry(of('skill'), { ...saved, is_featured: true }).flagged).toBe(true);
  });

  it('sends display_style for work and volunteer only, keeping every highlight', () => {
    const draft = draftFromEntry(work, saved);
    expect(toDisplayFlags('work', draft)).toEqual({ display_style: 'full' });
    draft.flagged = true;
    expect(toDisplayFlags('work', draft)).toEqual({ display_style: 'compact' });
    expect(toDisplayFlags('volunteer', draft)).toEqual({ display_style: 'compact' });
    expect(toEntryData(work, draft, saved)).toEqual(saved.data);
  });

  it('sends is_featured for skills and no flag for other types', () => {
    const draft = draftFromEntry(of('skill'));
    expect(toDisplayFlags('skill', draft)).toEqual({ is_featured: false });
    draft.flagged = true;
    expect(toDisplayFlags('skill', draft)).toEqual({ is_featured: true });
    expect(toDisplayFlags('education', draft)).toEqual({});
  });
});
