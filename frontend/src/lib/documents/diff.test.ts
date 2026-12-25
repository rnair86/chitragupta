import { describe, expect, it } from 'vitest';
import { diffDocumentRevisions, type ComparedRevision } from './diff.ts';

type Entry = {
  entry_id: string;
  entry_version: number;
  display_style: string;
  is_featured: boolean;
  overrides?: Record<string, unknown>;
  data: Record<string, unknown>;
};

const entry = (id: string, data: Record<string, unknown>, extra: Partial<Entry> = {}): Entry => ({
  entry_id: id,
  entry_version: 1,
  display_style: 'full',
  is_featured: false,
  data,
  ...extra
});

const section = (id: string, title: string, entries: Entry[] = []) => ({
  section_id: id,
  section_version: 1,
  slug: id,
  title,
  entry_type: 'work',
  entries
});

const content = (overrides: Record<string, unknown> = {}) => ({
  content_schema_version: 1,
  document: { title: 'Data Engineer', company: 'Acme', role: 'Engineer' },
  basics: {
    name: 'Demo Person',
    headline: 'Builds pipelines',
    email: 'demo@example.com',
    basics_version: 1
  },
  sections: [
    section('work', 'Work', [
      entry('e1', {
        position: 'Engineer',
        highlights: [
          { id: 'h1', text: 'Cut batch runtime by half.' },
          { id: 'h2', text: 'Led the migration.' }
        ]
      }),
      entry('e2', { position: 'Analyst' })
    ]),
    section('skills', 'Skills')
  ],
  ...overrides
});

const revision = (
  body: unknown = content(),
  extra: Partial<ComparedRevision> = {}
): ComparedRevision => ({
  content_schema_version: 1,
  content: body,
  template: { id: 'resume-classic', version: 1 },
  theme: {},
  ...extra
});

function compare(older: ComparedRevision, newer: ComparedRevision) {
  const result = diffDocumentRevisions(older, newer);
  if (!result) throw new Error('unexpected unsupported result');
  return result;
}

const group = (older: unknown, newer: unknown, key: string) =>
  compare(revision(older), revision(newer)).groups.find((g) => g.key === key);

const text = (tokens: { text: string; kind: string }[] | null, kind: string) =>
  (tokens ?? [])
    .filter((t) => t.kind === kind)
    .map((t) => t.text)
    .join('');

const work = (entries: Entry[]) => content({ sections: [section('work', 'Work', entries)] });

describe('diffDocumentRevisions', () => {
  it('reports identical revisions, ignoring provenance versions and positions', () => {
    const newer = content();
    newer.basics.basics_version = 7;
    newer.sections[0].section_version = 4;
    newer.sections[0].entries[0].entry_version = 9;
    expect(compare(revision(), revision(newer))).toEqual({ identical: true, groups: [] });
  });

  it('marks changed words in the document details', () => {
    const changed = group(
      content(),
      content({ document: { title: 'Staff Data Engineer', company: '', role: 'Engineer' } }),
      'document'
    );
    expect(changed?.kind).toBe('changed');
    const title = changed?.fields.find((f) => f.label === 'Title');
    expect(text(title?.newer ?? null, 'added')).toContain('Staff');
    expect(changed?.fields.find((f) => f.label === 'Company')?.newer).toBeNull();
  });

  it('compares the introduction and contact details', () => {
    const newer = content();
    newer.basics.headline = 'Builds resilient pipelines';
    const basics = group(content(), newer, 'basics');
    expect(basics?.fields.map((f) => f.label)).toEqual(['Headline']);
    expect(text(basics?.fields[0].newer ?? null, 'added')).toContain('resilient');
  });

  it('reports added, removed, renamed and moved sections', () => {
    const base = content({
      sections: [section('a', 'Alpha'), section('b', 'Beta'), section('c', 'Gamma')]
    });
    const next = content({
      sections: [section('c', 'Gamma'), section('a', 'Alpha two'), section('d', 'Delta')]
    });
    expect(group(base, next, 'section:b')?.kind).toBe('removed');
    expect(group(base, next, 'section:d')?.kind).toBe('added');
    expect(group(base, next, 'section:a')?.kind).toBe('changed');
    const moved = group(base, next, 'section:c');
    expect(moved?.kind).toBe('moved');
    expect(moved?.fields).toEqual([]);
  });

  it('does not call a neighbour moved when an entry is inserted above it', () => {
    const base = work([entry('e1', { position: 'Engineer' })]);
    const next = work([entry('new', { position: 'Lead' }), entry('e1', { position: 'Engineer' })]);
    expect(compare(revision(base), revision(next)).groups.map((g) => [g.key, g.kind])).toEqual([
      ['entry:new', 'added']
    ]);
  });

  it('reports added, removed and reordered entries', () => {
    const a = entry('a', { position: 'Alpha' });
    const b = entry('b', { position: 'Beta' });
    expect(
      compare(revision(work([a, b])), revision(work([b, a]))).groups.map((g) => g.kind)
    ).toEqual(['moved']);
    expect(group(work([a, b]), work([a]), 'entry:b')?.kind).toBe('removed');
    expect(group(work([a]), work([a, b]), 'entry:b')?.kind).toBe('added');
  });

  it('compares display style, featured flag and data fields', () => {
    const changed = group(
      work([entry('a', { position: 'Alpha' })]),
      work([entry('a', { position: 'Alpha' }, { display_style: 'compact', is_featured: true })]),
      'entry:a'
    );
    expect(changed?.fields.map((f) => f.label)).toEqual(['Display style', 'Featured']);
  });

  it('pairs highlights by id', () => {
    const highlights = (items: { id: string; text: string }[]) =>
      work([entry('a', { position: 'Alpha', highlights: items })]);
    const changed = group(
      highlights([
        { id: 'h1', text: 'Cut runtime by half.' },
        { id: 'h2', text: 'Led the migration.' }
      ]),
      highlights([
        { id: 'h1', text: 'Cut runtime by 79%.' },
        { id: 'h3', text: 'Mentored two people.' }
      ]),
      'entry:a'
    );
    const rows = changed?.fields ?? [];
    expect(rows.some((f) => text(f.newer, 'added').includes('79%'))).toBe(true);
    expect(rows.some((f) => text(f.older, 'removed') === 'Led the migration.')).toBe(true);
    expect(rows.some((f) => text(f.newer, 'added') === 'Mentored two people.')).toBe(true);
  });

  it('reports a section title override that reads the same as the title', () => {
    const newer = content();
    Object.assign(newer.sections[0], { overrides: { title: 'Work' } });
    for (const [older, after] of [
      [content(), newer],
      [newer, content()]
    ]) {
      const changed = group(older, after, 'section:work');
      expect(changed?.fields.map((f) => f.label)).toEqual(['Custom wording']);
    }
  });

  it('reports custom wording that was applied or cleared', () => {
    const newer = content();
    Object.assign(newer.basics, { overrides: { headline: 'Builds pipelines' } });
    newer.sections[0].entries[0].overrides = { fields: { position: 'Engineer' } };
    const result = compare(revision(), revision(newer));
    expect(result.groups.map((g) => g.fields.map((f) => f.label))).toEqual([
      ['Custom wording'],
      ['Custom wording']
    ]);
  });

  it('reports a template or theme change that leaves the content alone', () => {
    const result = compare(
      revision(content(), { theme: { accent: '#000' } }),
      revision(content(), {
        template: { id: 'resume-classic', version: 2 },
        theme: { accent: '#111' }
      })
    );
    expect(result.identical).toBe(false);
    expect(result.groups[0].fields.map((f) => f.label)).toEqual(['Template']);
    expect(result.groups[0].notes).toEqual(['Theme settings differ.']);
  });

  it('refuses a content schema version it does not know, on either side', () => {
    const future = revision(content({ content_schema_version: 2 }), { content_schema_version: 2 });
    expect(diffDocumentRevisions(revision(), future)).toBeNull();
    expect(diffDocumentRevisions(future, revision())).toBeNull();
    expect(
      diffDocumentRevisions(revision(content({ content_schema_version: 2 })), revision())
    ).toBe(null);
    expect(diffDocumentRevisions(revision(null), revision())).toBeNull();
  });
});
