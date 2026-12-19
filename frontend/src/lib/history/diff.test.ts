import { describe, expect, it } from 'vitest';
import type { ProfileSnapshot } from '#lib/api/client.ts';
import { diffProfileSnapshots, normalizeSnapshot, type FieldChange, type Token } from './diff.ts';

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
  basics: { links: [], summary_variants: [], custom: {} },
  sections: [],
  ...over
});

const text = (tokens: Token[] | null) => tokens?.map((t) => t.text).join('') ?? null;
const marked = (tokens: Token[] | null, kind: Token['kind']) =>
  tokens?.filter((t) => t.kind === kind).map((t) => t.text.trim()) ?? [];
const find = (fields: FieldChange[], label: string) => fields.find((f) => f.label === label);

describe('diffProfileSnapshots', () => {
  it('reports identical snapshots with no groups', () => {
    const s = snap({ sections: [section('s1', { entries: [entry('e1')] })] });
    const d = diffProfileSnapshots(s, structuredClone(s));
    expect(d).toEqual({ identical: true, groups: [] });
  });

  it('marks added and removed words and keeps the old text whole', () => {
    const old = entry('e1', {
      data: {
        highlights: [{ id: 'h1', text: 'Cut nightly batch time from 4 hours to 50 minutes.' }]
      }
    });
    const next = entry('e1', {
      data: {
        highlights: [{ id: 'h1', text: 'Cut nightly batch time from 4 hours to 20 minutes.' }]
      }
    });
    const d = diffProfileSnapshots(
      snap({ sections: [section('s1', { entries: [old] })] }),
      snap({ sections: [section('s1', { entries: [next] })] })
    );
    const field = find(d.groups[0].fields, 'Highlight');
    expect(text(field?.older ?? null)).toBe('Cut nightly batch time from 4 hours to 50 minutes.');
    expect(text(field?.newer ?? null)).toBe('Cut nightly batch time from 4 hours to 20 minutes.');
    expect(marked(field?.older ?? null, 'removed')).toEqual(['50']);
    expect(marked(field?.newer ?? null, 'added')).toEqual(['20']);
  });

  it('keeps markup as plain text', () => {
    const d = diffProfileSnapshots(
      snap({
        basics: {
          name: '<img src=x onerror=alert(1)>',
          links: [],
          summary_variants: [],
          custom: {}
        }
      }),
      snap({
        basics: { name: '<script>alert(2)</script>', links: [], summary_variants: [], custom: {} }
      })
    );
    const field = find(d.groups[0].fields, 'Name');
    expect(text(field?.older ?? null)).toBe('<img src=x onerror=alert(1)>');
    expect(text(field?.newer ?? null)).toBe('<script>alert(2)</script>');
  });

  it('treats absent, null, empty string and empty containers as the same', () => {
    const a = snap({
      basics: { name: 'Jo', phone: '', location: {}, links: [], summary_variants: [], custom: {} },
      sections: [
        section('s1', { entries: [entry('e1', { data: { name: 'A', url: '', keywords: [] } })] })
      ]
    });
    const b = snap({
      basics: { name: 'Jo', links: [], summary_variants: [], custom: {} },
      sections: [
        section('s1', { entries: [entry('e1', { data: { name: 'A', location: { city: '' } } })] })
      ]
    });
    expect(diffProfileSnapshots(a, b).identical).toBe(true);
  });

  it('ignores key order and numeric formatting inside custom', () => {
    const a = snap({
      basics: { links: [], summary_variants: [], custom: { n: 1.0, z: 1, a: { y: 2, x: 3 } } }
    });
    const b = snap({
      basics: {
        links: [],
        summary_variants: [],
        custom: JSON.parse('{"a":{"x":3,"y":2.0},"n":1,"z":1e0}') as Record<string, unknown>
      }
    });
    expect(diffProfileSnapshots(a, b).identical).toBe(true);
  });

  it('reports a real change inside custom, including empty-string values', () => {
    const a = snap({ basics: { links: [], summary_variants: [], custom: { n: 1 } } });
    const b = snap({ basics: { links: [], summary_variants: [], custom: { n: 2, note: '' } } });
    const fields = diffProfileSnapshots(a, b).groups[0].fields;
    expect(fields.map((f) => f.label)).toEqual(['Custom › N', 'Custom › Note']);
    expect(find(fields, 'Custom › Note')?.older).toBeNull();
    expect(text(find(fields, 'Custom › Note')?.newer ?? null)).toBe('');
  });

  it('diffs basics fields, location, links by position and summary variants by id', () => {
    const a = snap({
      basics: {
        name: 'Jordan',
        title: 'Data Engineer',
        location: { city: 'Springfield', countryCode: 'US' },
        links: [{ label: 'Site', url: 'https://a.example' }],
        summary_variants: [
          { id: 'v1', name: 'Default', summary: 'Builds pipelines.' },
          { id: 'v2', name: 'Gone', summary: 'Old.' }
        ],
        custom: {}
      }
    });
    const b = snap({
      basics: {
        name: 'Jordan',
        title: 'Staff Engineer',
        location: { city: 'Shelbyville', countryCode: 'US' },
        links: [
          { label: 'Site', url: 'https://b.example' },
          { label: 'Blog', url: 'https://blog.example' }
        ],
        summary_variants: [
          { id: 'v1', name: 'Default', summary: 'Builds reliable pipelines.' },
          { id: 'v3', name: 'New', summary: 'Fresh.' }
        ],
        custom: {}
      }
    });
    const group = diffProfileSnapshots(a, b).groups[0];
    const labels = group.fields.map((f) => f.label);
    expect(labels).toEqual(
      expect.arrayContaining([
        'Title',
        'Location › City',
        'Link 1 › Url',
        'Link 2 › Label',
        'Link 2 › Url',
        'Summary variant › Summary',
        'Summary variant › Name',
        'Summary variant › Summary'
      ])
    );
    expect(labels).not.toContain('Name');
    expect(find(group.fields, 'Link 2 › Url')?.older).toBeNull();
    const removed = group.fields.filter(
      (f) => f.label === 'Summary variant › Name' && f.newer === null
    );
    expect(text(removed[0]?.older ?? null)).toBe('Gone');
  });

  it('reports section title and hidden toggles without touching its entries', () => {
    const a = snap({ sections: [section('s1', { title: 'Work', entries: [entry('e1')] })] });
    const b = snap({
      sections: [section('s1', { title: 'Experience', is_hidden: true, entries: [entry('e1')] })]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.groups).toHaveLength(1);
    expect(d.groups[0]).toMatchObject({ scope: 'section', kind: 'changed' });
    expect(d.groups[0].fields.map((f) => f.label)).toEqual(['Title', 'Hidden']);
    const hidden = find(d.groups[0].fields, 'Hidden');
    expect([text(hidden?.older ?? null), text(hidden?.newer ?? null)]).toEqual(['false', 'true']);
  });

  it('reports added and removed sections and entries', () => {
    const a = snap({ sections: [section('s1', { entries: [entry('e1')] }), section('s2')] });
    const b = snap({
      sections: [section('s1', { entries: [entry('e2')] }), section('s3', { sort_order: 1 })]
    });
    const kinds = diffProfileSnapshots(a, b).groups.map((g) => `${g.scope}:${g.kind}`);
    expect(kinds).toEqual(
      expect.arrayContaining(['section:added', 'section:removed', 'entry:added', 'entry:removed'])
    );
    expect(kinds).toHaveLength(4);
  });

  it('reports display_style and is_featured changes', () => {
    const a = snap({ sections: [section('s1', { entries: [entry('e1')] })] });
    const b = snap({
      sections: [
        section('s1', { entries: [entry('e1', { display_style: 'compact', is_featured: true })] })
      ]
    });
    const g = diffProfileSnapshots(a, b).groups[0];
    expect(g.kind).toBe('changed');
    expect(g.fields.map((f) => f.label)).toEqual(['Display style', 'Featured']);
  });

  it('diffs highlights by id: edit, add, remove and a moved highlight', () => {
    const hs = (...pairs: [string, string][]) => pairs.map(([id, t]) => ({ id, text: t }));
    const a = snap({
      sections: [
        section('s1', {
          entries: [
            entry('e1', { data: { highlights: hs(['h1', 'One'], ['h2', 'Two'], ['h3', 'Three']) } })
          ]
        })
      ]
    });
    const b = snap({
      sections: [
        section('s1', {
          entries: [
            entry('e1', {
              data: { highlights: hs(['h3', 'Three'], ['h1', 'One edited'], ['h4', 'Four']) }
            })
          ]
        })
      ]
    });
    const fields = diffProfileSnapshots(a, b).groups[0].fields;
    expect(fields.map((f) => `${f.label}|${text(f.older)}|${text(f.newer)}`)).toEqual([
      'Highlight|One|One edited',
      'Highlight|Two|null',
      'Highlight order|Position 3|Position 1',
      'Highlight|null|Four'
    ]);
  });

  it('does not flag a reorder when only sort_order numbers shift', () => {
    const a = snap({
      sections: [
        section('s1', { entries: [entry('e1', { sort_order: 0 }), entry('e2', { sort_order: 1 })] })
      ]
    });
    const b = snap({
      sections: [
        section('s1', { entries: [entry('e1', { sort_order: 5 }), entry('e2', { sort_order: 9 })] })
      ]
    });
    expect(diffProfileSnapshots(a, b).identical).toBe(true);
  });

  it('flags only the entry that moved within a section', () => {
    const a = snap({
      sections: [
        section('s1', {
          entries: [
            entry('e1', { sort_order: 0 }),
            entry('e2', { sort_order: 1 }),
            entry('e3', { sort_order: 2 })
          ]
        })
      ]
    });
    const b = snap({
      sections: [
        section('s1', {
          entries: [
            entry('e2', { sort_order: 0 }),
            entry('e3', { sort_order: 1 }),
            entry('e1', { sort_order: 2 })
          ]
        })
      ]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.groups).toHaveLength(1);
    expect(d.groups[0]).toMatchObject({ key: 'entry:e1', kind: 'moved' });
    expect(d.groups[0].notes[0]).toMatch(/position 1 to 3/);
  });

  it('flags an entry moved to another section, separately from field edits', () => {
    const a = snap({
      sections: [
        section('s1', { title: 'Work', sort_order: 0, entries: [entry('e1')] }),
        section('s2', { title: 'Projects', sort_order: 1 })
      ]
    });
    const b = snap({
      sections: [
        section('s1', { title: 'Work', sort_order: 0 }),
        section('s2', { title: 'Projects', sort_order: 1, entries: [entry('e1')] })
      ]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.groups).toHaveLength(1);
    expect(d.groups[0]).toMatchObject({ kind: 'moved', notes: ['Moved from Work to Projects'] });
    expect(d.groups[0].fields).toEqual([]);

    const edited = structuredClone(b);
    edited.sections[1].entries[0].data = { name: 'Renamed', position: 'Engineer' };
    const g = diffProfileSnapshots(a, edited).groups[0];
    expect(g.kind).toBe('changed');
    expect(g.notes).toEqual(['Moved from Work to Projects']);
    expect(g.fields.map((f) => f.label)).toEqual(['Name']);
  });

  it('flags a reordered section', () => {
    const a = snap({
      sections: [
        section('s1', { sort_order: 0 }),
        section('s2', { sort_order: 1 }),
        section('s3', { sort_order: 2 })
      ]
    });
    const b = snap({
      sections: [
        section('s3', { sort_order: 0 }),
        section('s1', { sort_order: 1 }),
        section('s2', { sort_order: 2 })
      ]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.groups.map((g) => [g.key, g.kind])).toEqual([['section:s3', 'moved']]);
  });

  it('reads list fields as one value and detects a changed item', () => {
    const a = snap({
      sections: [
        section('s1', { entries: [entry('e1', { data: { name: 'A', keywords: ['go', 'sql'] } })] })
      ]
    });
    const b = snap({
      sections: [
        section('s1', {
          entries: [entry('e1', { data: { name: 'A', keywords: ['go', 'svelte'] } })]
        })
      ]
    });
    const f = diffProfileSnapshots(a, b).groups[0].fields[0];
    expect(f.label).toBe('Keywords');
    expect(text(f.older)).toBe('go, sql');
    expect(text(f.newer)).toBe('go, svelte');
  });

  it('keeps the older text exactly as stored when words are appended or spaces change', () => {
    const cases: [string, string][] = [
      ['One', 'One edited'],
      ['A  B', 'A B'],
      ['x y', 'x'],
      ['  lead', 'lead']
    ];
    for (const [o, n] of cases) {
      const f = diffProfileSnapshots(
        snap({ basics: { name: o, links: [], summary_variants: [], custom: {} } }),
        snap({ basics: { name: n, links: [], summary_variants: [], custom: {} } })
      ).groups[0].fields[0];
      expect(text(f.older)).toBe(o);
      expect(text(f.newer)).toBe(n);
    }
  });

  it('shows a whitespace-only edit instead of hiding it', () => {
    const a = snap({ basics: { name: 'A  B', links: [], summary_variants: [], custom: {} } });
    const b = snap({ basics: { name: 'A B', links: [], summary_variants: [], custom: {} } });
    const f = diffProfileSnapshots(a, b).groups[0].fields[0];
    expect([...(f.older ?? []), ...(f.newer ?? [])].some((t) => t.kind !== 'same')).toBe(true);
  });

  it('orders unsorted input by sort_order then id before comparing', () => {
    const a = snap({
      sections: [section('b', { sort_order: 1 }), section('a', { sort_order: 1 })]
    });
    const b = snap({
      sections: [section('a', { sort_order: 1 }), section('b', { sort_order: 1 })]
    });
    expect(diffProfileSnapshots(a, b).identical).toBe(true);
    expect(normalizeSnapshot(a).sections.map((s) => s.id)).toEqual(['a', 'b']);
  });
});
