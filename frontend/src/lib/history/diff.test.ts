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
    expect(notes.sort()).toEqual([
      'Moved from position 1 to 3 in Section s1',
      'Moved from position 3 to 1 in Section s1'
    ]);
    for (const n of notes) {
      const m = /position (\d+) to (\d+)/.exec(n);
      expect(m?.[1]).not.toBe(m?.[2]);
    }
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
      'Highlight order|Position 1|Position 3',
      'Highlight order|Position 3|Position 1'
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
          const m = /position (\d+) to (\d+)/.exec(note);
          expect(m, `${p}: ${note}`).not.toBeNull();
          expect(m?.[1], `${p}: ${note}`).not.toBe(m?.[2]);
        }
        // Nothing but moves can differ here: the numbers shift only with the order.
        expect(d.groups.every((g) => g.fields.length === 0 && g.kind === 'moved')).toBe(true);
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
    expect(d.groups.map((g) => g.key)).not.toContain('section:C');
    expect(d.groups.flatMap((g) => g.notes).join('|')).not.toMatch(/position 3 to 3/);
    expect(d.groups.length).toBeGreaterThan(0);
  });

  it('reports section sort_order renumbering as a number change, not a move', () => {
    const a = snap({
      sections: [section('s1', { sort_order: 0 }), section('s2', { sort_order: 1 })]
    });
    const b = snap({
      sections: [section('s1', { sort_order: 5 }), section('s2', { sort_order: 9 })]
    });
    const d = diffProfileSnapshots(a, b);
    expect(d.identical).toBe(false);
    expect(d.groups.map((g) => [g.key, g.kind, g.notes])).toEqual([
      ['section:s1', 'changed', []],
      ['section:s2', 'changed', []]
    ]);
    const f = d.groups[0].fields[0];
    expect([f.label, text(f.older), text(f.newer)]).toEqual(['Sort order', '0', '5']);
  });

  it('reports entry sort_order renumbering the same way', () => {
    const mk = (n1: number, n2: number) =>
      snap({
        sections: [
          section('s1', {
            entries: [entry('e1', { sort_order: n1 }), entry('e2', { sort_order: n2 })]
          })
        ]
      });
    const d = diffProfileSnapshots(mk(0, 1), mk(5, 9));
    expect(d.groups.map((g) => [g.key, g.kind, g.notes.length])).toEqual([
      ['entry:e1', 'changed', 0],
      ['entry:e2', 'changed', 0]
    ]);
    expect(d.groups[1].fields.map((f) => f.label)).toEqual(['Sort order']);
  });

  it('does not add sort_order rows when an order change or an add/remove explains the numbers', () => {
    const secs = (ids: string[]) =>
      snap({ sections: ids.map((id, i) => section(id, { sort_order: i })) });
    // B moves to the front: A and B get new numbers because of the move, and only B is reported.
    const moved = diffProfileSnapshots(secs(['A', 'B', 'C']), secs(['B', 'A', 'C']));
    expect(moved.groups.every((g) => g.fields.length === 0)).toBe(true);
    // A new section at the front shifts every later number; those are not renumbering.
    const inserted = diffProfileSnapshots(secs(['A', 'B']), secs(['N', 'A', 'B']));
    expect(inserted.groups.map((g) => [g.key, g.kind])).toEqual([['section:N', 'added']]);
    // Removing the first one shifts the rest down the same way.
    const removed = diffProfileSnapshots(secs(['A', 'B', 'C']), secs(['B', 'C']));
    expect(removed.groups.map((g) => [g.key, g.kind])).toEqual([['section:A', 'removed']]);
    // Entries behave the same: removing one leaves the others' numbers unreported.
    const ents = (ids: string[]) =>
      snap({
        sections: [section('s1', { entries: ids.map((id, i) => entry(id, { sort_order: i })) })]
      });
    expect(
      diffProfileSnapshots(ents(['A', 'B', 'C']), ents(['B', 'C'])).groups.map((g) => [
        g.key,
        g.kind
      ])
    ).toEqual([['entry:A', 'removed']]);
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
