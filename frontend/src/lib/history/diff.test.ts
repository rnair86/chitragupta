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
      'Highlight order|The end, after \u201COne\u201D|The start, before \u201COne edited\u201D',
      'Highlight|null|Four'
    ]);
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
    // e1 moved; e2 and e3 only took new numbers (1 to 0, 2 to 1) because of it.
    expect(d.groups.map((g) => `${g.key}:${g.kind}`)).toEqual([
      'entry:e2:changed',
      'entry:e3:changed',
      'entry:e1:moved'
    ]);
    const e1 = d.groups[2];
    expect(e1.notes).toEqual([
      'Moved from the start, before \u201COrg e2 \u00B7 Engineer\u201D to the end, after \u201COrg e3 \u00B7 Engineer\u201D'
    ]);
    expect(d.groups.every((g) => g.fields.every((f) => f.label === 'Sort order'))).toBe(true);
    expect(d.groups.slice(0, 2).every((g) => g.notes.length === 0)).toBe(true);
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
    // s3 jumped to the front; s1 and s2 only took new numbers.
    expect(d.groups.map((g) => [g.key, g.kind])).toEqual([
      ['section:s3', 'moved'],
      ['section:s1', 'changed'],
      ['section:s2', 'changed']
    ]);
    expect(d.groups[0].notes).toEqual([
      'Moved from the end, after \u201CSection s2\u201D to the start, before \u201CSection s1\u201D'
    ]);
  });

  it('shows list fields one item per line and detects a changed item', () => {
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
    expect(text(f.older)).toBe('go\nsql');
    expect(text(f.newer)).toBe('go\nsvelte');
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

  it('keeps list item boundaries: one item with a comma is not two items', () => {
    const a = snap({
      sections: [
        section('s1', {
          entries: [entry('e1', { data: { name: 'A', keywords: ['Design, Research'] } })]
        })
      ]
    });
    const b = snap({
      sections: [
        section('s1', {
          entries: [entry('e1', { data: { name: 'A', keywords: ['Design', 'Research'] } })]
        })
      ]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.identical).toBe(false);
    const f = d.groups[0].fields[0];
    expect(f.label).toBe('Keywords');
    expect(text(f.older)).toBe('Design, Research');
    expect(text(f.newer)).toBe('Design\nResearch');
    expect(marked(f.older, 'removed')).toEqual(['Design, Research']);
    expect(marked(f.newer, 'added')).toEqual(['Design', 'Research']);
  });

  it('marks only the changed list item and keeps the others unmarked', () => {
    const mk = (kw: string[]) =>
      snap({
        sections: [section('s1', { entries: [entry('e1', { data: { name: 'A', keywords: kw } })] })]
      });
    const f = diffProfileSnapshots(mk(['go', 'sql', 'git']), mk(['go', 'svelte', 'git'])).groups[0]
      .fields[0];
    expect(text(f.older)).toBe('go\nsql\ngit');
    expect(text(f.newer)).toBe('go\nsvelte\ngit');
    expect(marked(f.older, 'removed')).toEqual(['sql']);
    expect(marked(f.newer, 'added')).toEqual(['svelte']);
  });

  it('reports a custom value whose JSON type changed even when it prints the same', () => {
    const mk = (custom: Record<string, unknown>) =>
      snap({ basics: { links: [], summary_variants: [], custom } });
    const cases: [unknown, unknown, string, string][] = [
      [1, '1', '1', '"1"'],
      [true, 'true', 'true', '"true"'],
      [null, 'null', 'null', '"null"']
    ];
    for (const [o, n, shownOlder, shownNewer] of cases) {
      const d = diffProfileSnapshots(mk({ v: o }), mk({ v: n }));
      expect(d.identical).toBe(false);
      const f = d.groups[0].fields[0];
      expect([text(f.older), text(f.newer)]).toEqual([shownOlder, shownNewer]);
    }
  });

  it('treats custom arrays structurally, even when items look like id-keyed records', () => {
    const mk = (items: unknown[]) =>
      snap({ basics: { links: [], summary_variants: [], custom: { items } } });
    const a = mk([
      { id: 'x', v: 1 },
      { id: 'x', v: 2 }
    ]);
    const b = mk([
      { id: 'x', v: 1 },
      { id: 'x', v: 3 }
    ]);
    const fields = diffProfileSnapshots(a, b).groups[0].fields;
    expect(fields).toHaveLength(1);
    expect(fields[0].label).toBe('Custom › Item 2 › V');
    expect([text(fields[0].older), text(fields[0].newer)]).toEqual(['2', '3']);
    // Swapping two records with the same id is a real change that reads as two edits.
    const swapped = diffProfileSnapshots(
      mk([
        { id: 'x', v: 1 },
        { id: 'x', v: 2 }
      ]),
      mk([
        { id: 'x', v: 2 },
        { id: 'x', v: 1 }
      ])
    );
    expect(swapped.identical).toBe(false);
  });

  it('reports a full reversal without a zero-distance move', () => {
    const rev = (ids: string[]) =>
      snap({
        sections: [section('s1', { entries: ids.map((id, i) => entry(id, { sort_order: i })) })]
      });
    const d = diffProfileSnapshots(rev(['A', 'B', 'C']), rev(['C', 'B', 'A']));
    const keys = d.groups.map((g) => g.key).sort();
    expect(keys).toEqual(['entry:A', 'entry:C']);
    const notes = d.groups.flatMap((g) => g.notes);
    const b = '\u201COrg B \u00B7 Engineer\u201D';
    expect(notes.sort()).toEqual([
      `Moved from the end, after ${b} to the start, before ${b}`,
      `Moved from the start, before ${b} to the end, after ${b}`
    ]);
  });

  it('applies the same fixed-position tie-break to sections and highlights', () => {
    const secs = (ids: string[]) =>
      snap({ sections: ids.map((id, i) => section(id, { sort_order: i })) });
    expect(
      diffProfileSnapshots(secs(['A', 'B', 'C']), secs(['C', 'B', 'A']))
        .groups.map((g) => g.key)
        .sort()
    ).toEqual(['section:A', 'section:C']);

    const hl = (ids: string[]) =>
      snap({
        sections: [
          section('s1', {
            entries: [entry('e1', { data: { highlights: ids.map((id) => ({ id, text: id })) } })]
          })
        ]
      });
    const fields = diffProfileSnapshots(hl(['A', 'B', 'C']), hl(['C', 'B', 'A'])).groups[0].fields;
    expect(fields.map((f) => `${f.label}|${text(f.older)}|${text(f.newer)}`).sort()).toEqual([
      'Highlight order|The end, after \u201CB\u201D|The start, before \u201CB\u201D',
      'Highlight order|The start, before \u201CB\u201D|The end, after \u201CB\u201D'
    ]);
  });

  it('prefers the run that keeps the most items at their index, not just the first longest', () => {
    const secs = (ids: string) =>
      snap({ sections: [...ids].map((id, i) => section(id, { sort_order: i })) });
    // C never changes index, so B and D are the ones that moved.
    expect(
      diffProfileSnapshots(secs('ABCDE'), secs('ADCBE'))
        .groups.map((g) => g.key)
        .sort()
    ).toEqual(['section:B', 'section:D']);
  });

  it('reports identical list fields, highlights and custom arrays as no difference', () => {
    const build = () =>
      snap({
        basics: {
          links: [{ label: 'Site', url: 'https://a.example' }],
          summary_variants: [{ id: 'v1', name: 'Default', summary: 'Hi.' }],
          custom: { tags: ['a', 'b'], items: [{ id: 'x', v: 1 }] }
        },
        sections: [
          section('s1', {
            entries: [
              entry('e1', {
                data: {
                  name: 'A',
                  keywords: ['go', 'sql'],
                  highlights: [{ id: 'h1', text: 'One' }]
                }
              })
            ]
          })
        ]
      });
    expect(diffProfileSnapshots(build(), build())).toEqual({ identical: true, groups: [] });
  });

  it('never reports a zero-distance move, for any reordering of five items', () => {
    const perms = (s: string): string[] =>
      s.length < 2
        ? [s]
        : [...s].flatMap((c, i) => perms(s.slice(0, i) + s.slice(i + 1)).map((p) => c + p));
    const secs = (ids: string) =>
      snap({ sections: [...ids].map((id, i) => section(id, { sort_order: i })) });
    const ents = (ids: string) =>
      snap({
        sections: [
          section('s1', { entries: [...ids].map((id, i) => entry(id, { sort_order: i })) })
        ]
      });
    const hls = (ids: string) =>
      snap({
        sections: [
          section('s1', {
            entries: [
              entry('e1', { data: { highlights: [...ids].map((id) => ({ id, text: id })) } })
            ]
          })
        ]
      });
    for (const p of perms('ABCDE')) {
      for (const build of [secs, ents]) {
        const d = diffProfileSnapshots(build('ABCDE'), build(p));
        for (const note of d.groups.flatMap((g) => g.notes)) {
          const m = /^Moved from (.+) to (.+)$/.exec(note);
          expect(m, `${p}: ${note}`).not.toBeNull();
          expect(m?.[1], `${p}: ${note}`).not.toBe(m?.[2]);
        }
        // Only moves and the sort_order numbers they shift can differ here.
        for (const g of d.groups) {
          expect(g.fields.every((f) => f.label === 'Sort order')).toBe(true);
        }
      }
      const rows = diffProfileSnapshots(hls('ABCDE'), hls(p)).groups.flatMap((g) => g.fields);
      for (const f of rows) {
        const [from, to] = [text(f.older), text(f.newer)];
        expect(from, `${p}`).not.toBe(to);
      }
    }
  });

  it('does not report C as moved from 3 to 3 when ABCDE becomes DECAB', () => {
    const secs = (ids: string) =>
      snap({ sections: [...ids].map((id, i) => section(id, { sort_order: i })) });
    const d = diffProfileSnapshots(secs('ABCDE'), secs('DECAB'));
    // C is still third, but it now sits between E and A, so it is a relative reorder.
    const notes = d.groups.flatMap((g) => g.notes);
    expect(notes.join('|')).not.toMatch(/position/);
    for (const note of notes) {
      const m = /^Moved from (.+) to (.+)$/.exec(note);
      expect(m?.[1]).not.toBe(m?.[2]);
    }
    expect(notes.length).toBeGreaterThan(0);
  });

  it('reports every member of a moved block longer than two (ABCDEFG to EFGABCD)', () => {
    const older = [...'ABCDEFG'];
    const newer = [...'EFGABCD'];
    const secs = (ids: string[]) =>
      snap({ sections: ids.map((id, i) => section(id, { sort_order: i })) });
    const ents = (ids: string[]) =>
      snap({
        sections: [section('s1', { entries: ids.map((id, i) => entry(id, { sort_order: i })) })]
      });
    const hls = (ids: string[]) =>
      snap({
        sections: [
          section('s1', {
            entries: [
              entry('e1', { data: { highlights: ids.map((id) => ({ id, text: `Text ${id}` })) } })
            ]
          })
        ]
      });
    for (const [build, prefix] of [
      [secs, 'section'],
      [ents, 'entry']
    ] as const) {
      const d = diffProfileSnapshots(build(older), build(newer));
      for (const id of 'EFG') {
        const g = d.groups.find((x) => x.key === `${prefix}:${id}`);
        expect(g?.kind, `${prefix}:${id}`).toBe('moved');
        expect(g?.notes.length, `${prefix}:${id}`).toBe(1);
      }
      // F keeps both neighbours, so it is described by its place among the shared items.
      expect(d.groups.find((x) => x.key === `${prefix}:F`)?.notes).toEqual([
        'Moved from position 6 of 7 to position 2 of 7'
      ]);
    }
    const h = diffProfileSnapshots(hls(older), hls(newer));
    const rows = h.groups.flatMap((g) => g.fields).filter((f) => f.label.endsWith('order'));
    expect(rows.length).toBe(3);
  });

  it('shows a relative reorder even when the item keeps its absolute index (A,B,C to X,Y,C,A,B)', () => {
    const secs = (ids: string[]) =>
      snap({ sections: ids.map((id, i) => section(id, { sort_order: i })) });
    const sections = diffProfileSnapshots(secs(['A', 'B', 'C']), secs(['X', 'Y', 'C', 'A', 'B']));
    const c = sections.groups.find((g) => g.key === 'section:C');
    expect(c?.kind).toBe('moved');
    expect(c?.notes).toEqual([
      'Moved from the end, after \u201CSection B\u201D to the start, before \u201CSection A\u201D'
    ]);
    // A and B kept their order; only their numbers changed (0 to 3, 1 to 4), and X, Y are new.
    expect(sections.groups.map((g) => `${g.key}:${g.kind}`).sort()).toEqual([
      'section:A:changed',
      'section:B:changed',
      'section:C:moved',
      'section:X:added',
      'section:Y:added'
    ]);

    const ents = (ids: string[]) =>
      snap({
        sections: [section('s1', { entries: ids.map((id, i) => entry(id, { sort_order: i })) })]
      });
    const entries = diffProfileSnapshots(ents(['A', 'B', 'C']), ents(['X', 'Y', 'C', 'A', 'B']));
    expect(entries.groups.find((g) => g.key === 'entry:C')).toMatchObject({
      kind: 'moved',
      notes: [
        'Moved from the end, after \u201COrg B \u00B7 Engineer\u201D to the start, before \u201COrg A \u00B7 Engineer\u201D'
      ]
    });

    const hl = (ids: string[]) =>
      snap({
        sections: [
          section('s1', {
            entries: [
              entry('e1', { data: { highlights: ids.map((id) => ({ id, text: `Bullet ${id}` })) } })
            ]
          })
        ]
      });
    const rows = diffProfileSnapshots(hl(['A', 'B', 'C']), hl(['X', 'Y', 'C', 'A', 'B']))
      .groups.flatMap((g) => g.fields)
      .filter((f) => f.label === 'Highlight order');
    expect(rows.map((f) => [text(f.older), text(f.newer)])).toEqual([
      ['The end, after \u201CBullet B\u201D', 'The start, before \u201CBullet A\u201D']
    ]);
  });

  it('reports sort_order changes independently of an insertion (A0,B1 to A5,B9,N10)', () => {
    const mk = (nums: [string, number][]) =>
      snap({ sections: nums.map(([id, n]) => section(id, { sort_order: n })) });
    const d = diffProfileSnapshots(
      mk([
        ['A', 0],
        ['B', 1]
      ]),
      mk([
        ['A', 5],
        ['B', 9],
        ['N', 10]
      ])
    );
    expect(d.groups.map((g) => `${g.key}:${g.kind}`)).toEqual([
      'section:A:changed',
      'section:B:changed',
      'section:N:added'
    ]);
    const rows = d.groups
      .slice(0, 2)
      .map((g) => [g.fields[0].label, text(g.fields[0].older), text(g.fields[0].newer)]);
    expect(rows).toEqual([
      ['Sort order', '0', '5'],
      ['Sort order', '1', '9']
    ]);
    expect(d.groups.every((g) => g.notes.length === 0)).toBe(true);

    const ents = (nums: [string, number][]) =>
      snap({
        sections: [section('s1', { entries: nums.map(([id, n]) => entry(id, { sort_order: n })) })]
      });
    const e = diffProfileSnapshots(
      ents([
        ['A', 0],
        ['B', 1]
      ]),
      ents([
        ['A', 5],
        ['B', 9],
        ['N', 10]
      ])
    );
    expect(e.groups.map((g) => `${g.key}:${g.kind}`)).toEqual([
      'entry:A:changed',
      'entry:B:changed',
      'entry:N:added'
    ]);
  });

  it('reports surviving items\u2019 sort_order changes when a neighbour is removed', () => {
    const secs = (ids: string[]) =>
      snap({ sections: ids.map((id, i) => section(id, { sort_order: i })) });
    const d = diffProfileSnapshots(secs(['A', 'B', 'C']), secs(['B', 'C']));
    expect(d.groups.map((g) => `${g.key}:${g.kind}`)).toEqual([
      'section:B:changed',
      'section:C:changed',
      'section:A:removed'
    ]);
    expect(d.groups[0].fields.map((f) => [f.label, text(f.older), text(f.newer)])).toEqual([
      ['Sort order', '1', '0']
    ]);
  });

  it('keeps edits, moves, renumbering, additions and removals separate when they combine', () => {
    const named = (id: string, name: string, sort: number) =>
      entry(id, { sort_order: sort, data: { name, position: 'Engineer' } });
    const a = snap({
      sections: [
        section('s1', {
          title: 'Work',
          sort_order: 0,
          entries: [
            named('e1', 'Alpha', 0),
            named('e2', 'Beta', 1),
            named('e3', 'Gamma', 2),
            named('e4', 'Delta', 3)
          ]
        }),
        section('s2', { title: 'Projects', sort_order: 1 })
      ]
    });
    const b = snap({
      sections: [
        section('s1', {
          title: 'Work',
          sort_order: 0,
          entries: [named('e4', 'Delta', 0), named('n1', 'Nova', 1), named('e1', 'Alpha 2', 2)]
        }),
        section('s2', { title: 'Projects', sort_order: 1, entries: [named('e3', 'Gamma', 0)] })
      ]
    });
    const byKey = Object.fromEntries(diffProfileSnapshots(a, b).groups.map((g) => [g.key, g]));
    expect(Object.keys(byKey).sort()).toEqual([
      'entry:e1',
      'entry:e2',
      'entry:e3',
      'entry:e4',
      'entry:n1'
    ]);
    expect(byKey['entry:n1'].kind).toBe('added');
    expect(byKey['entry:e2'].kind).toBe('removed');
    // Edited, renumbered 0 to 2, and no move note of its own.
    expect(byKey['entry:e1'].kind).toBe('changed');
    expect(byKey['entry:e1'].notes).toEqual([]);
    expect(byKey['entry:e1'].fields.map((f) => f.label)).toEqual(['Name', 'Sort order']);
    // Left Work for Projects and was renumbered 2 to 0.
    expect(byKey['entry:e3'].kind).toBe('moved');
    expect(byKey['entry:e3'].notes).toEqual(['Moved from Work to Projects']);
    expect(byKey['entry:e3'].fields.map((f) => f.label)).toEqual(['Sort order']);
    // Delta jumped ahead of Alpha within Work.
    expect(byKey['entry:e4'].notes).toEqual([
      'Moved from the end, after \u201CAlpha \u00B7 Engineer\u201D to the start, before \u201CAlpha 2 \u00B7 Engineer\u201D'
    ]);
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
