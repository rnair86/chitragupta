import { diffArrays, diffWords, diffWordsWithSpace } from 'diff';
import type { ProfileSnapshot } from '#lib/api/client.ts';

// Compares two profile-snapshot.v1 objects the way the server does: after the absent-value rule
// (contract section 2.3), so a cleared field and a never-set field are the same, and with numbers
// and key order canonical, so `1.0` and `1` never differ.

export type TokenKind = 'same' | 'added' | 'removed';
export type Token = { text: string; kind: TokenKind };

// `older` / `newer` are null when that side has no value for the field.
export type FieldChange = { label: string; older: Token[] | null; newer: Token[] | null };

export type GroupKind = 'added' | 'removed' | 'changed' | 'moved';
export type ChangeGroup = {
  key: string;
  scope: 'basics' | 'section' | 'entry';
  heading: string;
  kind: GroupKind;
  notes: string[];
  fields: FieldChange[];
};

export type SnapshotDiff = { identical: boolean; groups: ChangeGroup[] };

type Json = unknown;
type Obj = Record<string, Json>;
type Section = ProfileSnapshot['sections'][number];
type Entry = Section['entries'][number];

const isObj = (v: Json): v is Obj => typeof v === 'object' && v !== null && !Array.isArray(v);

function isAbsent(v: Json): boolean {
  if (v === undefined || v === null || v === '') return true;
  if (Array.isArray(v)) return v.length === 0;
  return isObj(v) && Object.keys(v).length === 0;
}

// Bottom-up prune. Array elements are never removed (contract 2.3).
function prune(v: Json): Json {
  if (Array.isArray(v)) return v.map(prune);
  if (!isObj(v)) return v;
  const out: Obj = {};
  for (const [k, child] of Object.entries(v)) {
    const p = prune(child);
    if (!isAbsent(p)) out[k] = p;
  }
  return out;
}

// `basics` and an entry's `data` are pruned, except the values inside their `custom` map.
function pruneWithCustom(v: Obj | undefined): Obj {
  if (!v) return {};
  const { custom, ...rest } = v;
  const out = prune(rest) as Obj;
  if (isObj(custom) && Object.keys(custom).length > 0) out.custom = custom;
  return out;
}

function byOrder<T extends { sort_order: number; id: string }>(items: T[]): T[] {
  return [...items].sort((a, b) => a.sort_order - b.sort_order || (a.id < b.id ? -1 : 1));
}

export function normalizeSnapshot(snapshot: ProfileSnapshot): ProfileSnapshot {
  return {
    snapshot_schema_version: snapshot.snapshot_schema_version,
    basics: pruneWithCustom(snapshot.basics as Obj) as ProfileSnapshot['basics'],
    sections: byOrder(snapshot.sections).map((s) => ({
      ...s,
      entries: byOrder(s.entries).map((e) => ({
        ...e,
        data: pruneWithCustom(e.data as Obj)
      }))
    }))
  };
}

// RFC 8785 key order (UTF-16 code units, which is the default string sort) with ECMAScript
// numbers, so two values are equal exactly when the server would hash them equal.
function canonical(v: Json): string {
  if (Array.isArray(v)) return `[${v.map(canonical).join(',')}]`;
  if (isObj(v)) {
    const keys = Object.keys(v).sort();
    return `{${keys.map((k) => `${JSON.stringify(k)}:${canonical(v[k])}`).join(',')}}`;
  }
  return JSON.stringify(v) ?? 'null';
}

function display(v: Json): string {
  if (typeof v === 'string') return v;
  if (typeof v === 'number' || typeof v === 'boolean') return String(v);
  return canonical(v);
}

function wholeValue(text: string | null, kind: 'added' | 'removed'): Token[] | null {
  return text === null ? null : [{ text, kind }];
}

function textChange(label: string, older: string | null, newer: string | null): FieldChange | null {
  if (older === newer) return null;
  if (older === null || newer === null) {
    return { label, older: wholeValue(older, 'removed'), newer: wholeValue(newer, 'added') };
  }
  const split = (parts: ReturnType<typeof diffWords>) => {
    const o: Token[] = [];
    const n: Token[] = [];
    for (const part of parts) {
      if (part.added) n.push({ text: part.value, kind: 'added' });
      else if (part.removed) o.push({ text: part.value, kind: 'removed' });
      else {
        o.push({ text: part.value, kind: 'same' });
        n.push({ text: part.value, kind: 'same' });
      }
    }
    return { o, n };
  };
  const join = (tokens: Token[]) => tokens.map((t) => t.text).join('');
  let { o: olderTokens, n: newerTokens } = split(diffWords(older, newer));
  // diffWords folds whitespace differences into shared text. The Older line must still be the
  // exact stored text, so fall back to the whitespace-aware diff when either side would drift.
  if (join(olderTokens) !== older || join(newerTokens) !== newer) {
    ({ o: olderTokens, n: newerTokens } = split(diffWordsWithSpace(older, newer)));
  }
  return { label, older: olderTokens, newer: newerTokens };
}

function prettyKey(key: string): string {
  const spaced = key
    .replace(/_/g, ' ')
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .toLowerCase();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

function singular(key: string): string {
  const k = prettyKey(key);
  if (k.endsWith('ies')) return `${k.slice(0, -3)}y`;
  return k.endsWith('s') ? k.slice(0, -1) : k;
}

// Ids that left the longest run of shared items still in the same relative order: the items a
// reorder actually moved, so one move is not reported as every neighbour moving too. Among equally
// long runs the one keeping the most items at their exact index wins, so a reversal A,B,C to
// C,B,A leaves B alone instead of reporting it as "moved from 2 to 2".
function movedIds(olderIds: string[], newerIds: string[]): Set<string> {
  const newerSet = new Set(newerIds);
  const olderSet = new Set(olderIds);
  const seq = olderIds.filter((id) => newerSet.has(id));
  const target = newerIds.filter((id) => olderSet.has(id));
  const pos = new Map(target.map((id, i) => [id, i]));
  const ranks = seq.map((id) => pos.get(id) ?? 0);
  const fixed = seq.map((id) => (olderIds.indexOf(id) === newerIds.indexOf(id) ? 1 : 0));
  // Score of the best run ending at i: [length, fixed items kept].
  const score: [number, number][] = ranks.map((_, i) => [1, fixed[i]]);
  const better = (x: [number, number], y: [number, number]) =>
    x[0] > y[0] || (x[0] === y[0] && x[1] > y[1]);
  const prev: number[] = ranks.map(() => -1);
  let end = -1;
  for (let i = 0; i < ranks.length; i++) {
    for (let j = 0; j < i; j++) {
      const candidate: [number, number] = [score[j][0] + 1, score[j][1] + fixed[i]];
      if (ranks[j] < ranks[i] && better(candidate, score[i])) {
        score[i] = candidate;
        prev[i] = j;
      }
    }
    if (end === -1 || better(score[i], score[end])) end = i;
  }
  const stable = new Set<string>();
  for (let i = end; i !== -1; i = prev[i]) stable.add(seq[i]);
  return new Set(seq.filter((id) => !stable.has(id)));
}

// 1-based positions of an id in the full lists, or null when it sits at the same index in both.
// An item that never changed index is not reported as moved, whatever the run logic inferred.
function positionChange(
  olderIds: string[],
  newerIds: string[],
  id: string
): { from: number; to: number } | null {
  const from = olderIds.indexOf(id) + 1;
  const to = newerIds.indexOf(id) + 1;
  return from === to ? null : { from, to };
}

// True when the only difference in a list's numbering is the numbers themselves: the same members
// in the same relative order. Numbers that shift because of a move, an insert or a removal are
// explained by that change and not reported again.
function isRenumbered(olderIds: string[], newerIds: string[], moved: Set<string>): boolean {
  if (moved.size > 0 || olderIds.length !== newerIds.length) return false;
  const members = new Set(olderIds);
  return newerIds.every((id) => members.has(id));
}

// "Entry › Highlights" becomes the prefix "Entry › " and the singular item name "Highlight".
function splitLabel(label: string): { prefix: string; item: string } {
  const cut = label.lastIndexOf(' › ');
  const last = cut === -1 ? label : label.slice(cut + 3);
  return { prefix: cut === -1 ? '' : label.slice(0, cut + 3), item: singular(last) };
}

function withoutId(v: Obj): Obj {
  return Object.fromEntries(Object.entries(v).filter(([k]) => k !== 'id'));
}

type Identified = Obj & { id: string };

// Schema lists (highlights, summary variants) pair by id. Free-form `custom` data never does, so
// the caller only asks outside `custom`.
function isIdentified(list: Json[]): list is Identified[] {
  return list.every((v) => isObj(v) && typeof v.id === 'string');
}

// A list such as keywords is compared item by item and shown one item per line, so a single item
// that contains a comma never reads the same as two items.
function diffList(label: string, older: Json[], newer: Json[], out: FieldChange[]): void {
  if (canonical(older) === canonical(newer)) return;
  const entries = (list: Json[]) => list.map((v) => ({ key: canonical(v), text: display(v) }));
  const a = entries(older);
  const b = entries(newer);
  const olderTokens: Token[] = [];
  const newerTokens: Token[] = [];
  const push = (tokens: Token[], text: string, kind: TokenKind) => {
    if (tokens.length) tokens.push({ text: '\n', kind: 'same' });
    tokens.push({ text, kind });
  };
  for (const part of diffArrays(a, b, { comparator: (l, r) => l.key === r.key })) {
    for (const item of part.value) {
      if (part.added) push(newerTokens, item.text, 'added');
      else if (part.removed) push(olderTokens, item.text, 'removed');
      else {
        push(olderTokens, item.text, 'same');
        push(newerTokens, item.text, 'same');
      }
    }
  }
  out.push({
    label,
    older: older.length ? olderTokens : null,
    newer: newer.length ? newerTokens : null
  });
}

// Walks two values side by side and appends one FieldChange per differing leaf.
// `raw` is true inside `custom`, where values are copied as stored and nothing is pruned.
function diffValue(
  label: string,
  older: Json,
  newer: Json,
  out: FieldChange[],
  raw: boolean
): void {
  if (older === undefined && newer === undefined) return;
  const bothOrMissing = (pred: (v: Json) => boolean) =>
    (pred(older) || older === undefined) && (pred(newer) || newer === undefined);

  if (bothOrMissing(isObj) && (isObj(older) || isObj(newer))) {
    const a = (older ?? {}) as Obj;
    const b = (newer ?? {}) as Obj;
    // An empty object inside `custom` is a stored value, not an absent one.
    if (raw && (Object.keys(a).length === 0 || Object.keys(b).length === 0)) {
      pushLeaf(label, older, newer, out);
      return;
    }
    const keys = [...new Set([...Object.keys(a), ...Object.keys(b)])].sort();
    for (const key of keys) {
      const sub = label ? `${label} › ${prettyKey(key)}` : prettyKey(key);
      diffValue(sub, a[key], b[key], out, raw || key === 'custom');
    }
    return;
  }

  if (bothOrMissing(Array.isArray) && (Array.isArray(older) || Array.isArray(newer))) {
    const a = (older ?? []) as Json[];
    const b = (newer ?? []) as Json[];
    if (raw && (a.length === 0 || b.length === 0)) {
      pushLeaf(label, older, newer, out);
      return;
    }
    if (!raw && isIdentified(a) && isIdentified(b)) {
      diffIdentified(label, a, b, out);
    } else if (!raw && [...a, ...b].every((v) => !isObj(v) && !Array.isArray(v))) {
      diffList(label, a, b, out);
    } else {
      const { prefix, item } = splitLabel(label);
      for (let i = 0; i < Math.max(a.length, b.length); i++) {
        diffValue(`${prefix}${item} ${i + 1}`, a[i], b[i], out, raw);
      }
    }
    return;
  }

  pushLeaf(label, older, newer, out);
}

function pushLeaf(label: string, older: Json, newer: Json, out: FieldChange[]): void {
  if (older !== undefined && newer !== undefined && canonical(older) === canonical(newer)) return;
  let shownOlder = older === undefined ? null : display(older);
  let shownNewer = newer === undefined ? null : display(newer);
  // The number 1 and the string "1" print alike but are different stored values: show them as JSON.
  if (older !== undefined && newer !== undefined && shownOlder === shownNewer) {
    shownOlder = canonical(older);
    shownNewer = canonical(newer);
  }
  const change = textChange(label, shownOlder, shownNewer);
  if (change) out.push(change);
}

// Lists whose items carry an `id` (highlights, summary variants) pair by id, so an edit, an
// insert and a reorder are told apart.
function diffIdentified(
  label: string,
  older: Identified[],
  newer: Identified[],
  out: FieldChange[]
): void {
  const { prefix, item } = splitLabel(label);
  const name = `${prefix}${item}`;
  const olderById = new Map(older.map((v) => [v.id, v]));
  const newerById = new Map(newer.map((v) => [v.id, v]));
  const ids = [...new Set([...older.map((v) => v.id), ...newer.map((v) => v.id)])];
  const olderIds = older.map((v) => v.id);
  const newerIds = newer.map((v) => v.id);
  const moved = movedIds(olderIds, newerIds);
  for (const id of ids) {
    const a = olderById.get(id);
    const b = newerById.get(id);
    diffValue(name, a && withoutId(a), b && withoutId(b), out, false);
    const shift = a && b && moved.has(id) ? positionChange(olderIds, newerIds, id) : null;
    if (shift) {
      out.push({
        label: `${name} order`,
        older: [{ text: `Position ${shift.from}`, kind: 'removed' }],
        newer: [{ text: `Position ${shift.to}`, kind: 'added' }]
      });
    }
  }
}

// Collapses a one-field object (a highlight is only `text`) so the row reads "Highlight", not
// "Highlight › Text".
function trimSingle(fields: FieldChange[], name: string): FieldChange[] {
  return fields.map((f) => (f.label === `${name} › Text` ? { ...f, label: name } : f));
}

const HEADING_KEYS = ['name', 'position', 'title', 'institution', 'degree', 'company', 'role'];

function entryLabel(entry: Entry): string {
  const found: string[] = [];
  for (const key of HEADING_KEYS) {
    const v = entry.data[key];
    if (typeof v === 'string' && v.trim() && !found.includes(v.trim())) found.push(v.trim());
    if (found.length === 2) break;
  }
  return found.length ? found.join(' · ') : 'Entry';
}

function sectionFields(a: Section, b: Section): FieldChange[] {
  const out: FieldChange[] = [];
  const pairs: [string, Json, Json][] = [
    ['Title', a.title, b.title],
    ['Hidden', a.is_hidden, b.is_hidden],
    ['Slug', a.slug, b.slug],
    ['Entry type', a.entry_type, b.entry_type],
    ['Custom section', a.is_custom, b.is_custom]
  ];
  for (const [label, x, y] of pairs) pushLeaf(label, x, y, out);
  return out;
}

function entryFields(a: Entry, b: Entry): FieldChange[] {
  const out: FieldChange[] = [];
  diffValue('', a.data, b.data, out, false);
  pushLeaf('Display style', a.display_style, b.display_style, out);
  pushLeaf('Featured', a.is_featured, b.is_featured, out);
  return trimSingle(out, 'Highlight');
}

function sortedLabel(sections: Section[], id: string): string {
  return sections.find((s) => s.id === id)?.title ?? 'a section';
}

export function diffProfileSnapshots(
  olderRaw: ProfileSnapshot,
  newerRaw: ProfileSnapshot
): SnapshotDiff {
  const older = normalizeSnapshot(olderRaw);
  const newer = normalizeSnapshot(newerRaw);
  const groups: ChangeGroup[] = [];

  const basics: FieldChange[] = [];
  diffValue('', older.basics, newer.basics, basics, false);
  if (basics.length) {
    groups.push({
      key: 'basics',
      scope: 'basics',
      heading: 'Basics',
      kind: 'changed',
      notes: [],
      fields: trimSingle(basics, 'Summary variant')
    });
  }

  groups.push(...diffSections(older.sections, newer.sections));
  groups.push(...diffEntries(older.sections, newer.sections));
  return { identical: groups.length === 0, groups };
}

function diffSections(older: Section[], newer: Section[]): ChangeGroup[] {
  const groups: ChangeGroup[] = [];
  const olderById = new Map(older.map((s) => [s.id, s]));
  const newerById = new Map(newer.map((s) => [s.id, s]));
  const olderIds = older.map((s) => s.id);
  const newerIds = newer.map((s) => s.id);
  const moved = movedIds(olderIds, newerIds);
  const renumbered = isRenumbered(olderIds, newerIds, moved);
  const ordered = [...newer, ...older.filter((s) => !newerById.has(s.id))];
  for (const s of ordered) {
    const a = olderById.get(s.id);
    const b = newerById.get(s.id);
    const key = `section:${s.id}`;
    if (!a && b) {
      groups.push({
        key,
        scope: 'section',
        heading: `Section: ${b.title}`,
        kind: 'added',
        notes: [],
        fields: []
      });
    } else if (a && !b) {
      groups.push({
        key,
        scope: 'section',
        heading: `Section: ${a.title}`,
        kind: 'removed',
        notes: [],
        fields: []
      });
    } else if (a && b) {
      const fields = sectionFields(a, b);
      if (renumbered) pushLeaf('Sort order', a.sort_order, b.sort_order, fields);
      const notes: string[] = [];
      const shift = moved.has(s.id) ? positionChange(olderIds, newerIds, s.id) : null;
      if (shift) notes.push(`Moved from position ${shift.from} to ${shift.to}`);
      if (fields.length || notes.length) {
        groups.push({
          key,
          scope: 'section',
          heading: `Section: ${b.title}`,
          kind: fields.length ? 'changed' : 'moved',
          notes,
          fields
        });
      }
    }
  }
  return groups;
}

type Placed = { entry: Entry; section: Section };

function placeEntries(sections: Section[]): Placed[] {
  return sections.flatMap((section) => section.entries.map((entry) => ({ entry, section })));
}

function diffEntries(olderSections: Section[], newerSections: Section[]): ChangeGroup[] {
  const groups: ChangeGroup[] = [];
  const olderPlaced = placeEntries(olderSections);
  const newerPlaced = placeEntries(newerSections);
  const olderById = new Map(olderPlaced.map((p) => [p.entry.id, p]));
  const newerById = new Map(newerPlaced.map((p) => [p.entry.id, p]));

  // Within one section, only entries that stayed in it have an order to compare.
  const movedWithin = new Set<string>();
  const renumbered = new Set<string>();
  for (const section of newerSections) {
    const before = olderSections.find((s) => s.id === section.id);
    if (!before) continue;
    const stay = (e: Entry) =>
      olderById.get(e.id)?.section.id === section.id &&
      newerById.get(e.id)?.section.id === section.id;
    const ids = movedIds(
      before.entries.filter(stay).map((e) => e.id),
      section.entries.filter(stay).map((e) => e.id)
    );
    ids.forEach((id) => movedWithin.add(id));
    const olderIds = before.entries.map((e) => e.id);
    const newerIds = section.entries.map((e) => e.id);
    if (isRenumbered(olderIds, newerIds, ids)) newerIds.forEach((id) => renumbered.add(id));
  }

  const ordered = [...newerPlaced, ...olderPlaced.filter((p) => !newerById.has(p.entry.id))];
  for (const { entry } of ordered) {
    const a = olderById.get(entry.id);
    const b = newerById.get(entry.id);
    const key = `entry:${entry.id}`;
    if (!a && b) {
      const fields: FieldChange[] = [];
      diffValue('', undefined, b.entry.data, fields, false);
      groups.push({
        key,
        scope: 'entry',
        heading: `${b.section.title}: ${entryLabel(b.entry)}`,
        kind: 'added',
        notes: [],
        fields: trimSingle(fields, 'Highlight')
      });
    } else if (a && !b) {
      const fields: FieldChange[] = [];
      diffValue('', a.entry.data, undefined, fields, false);
      groups.push({
        key,
        scope: 'entry',
        heading: `${a.section.title}: ${entryLabel(a.entry)}`,
        kind: 'removed',
        notes: [],
        fields: trimSingle(fields, 'Highlight')
      });
    } else if (a && b) {
      const fields = entryFields(a.entry, b.entry);
      if (renumbered.has(entry.id)) {
        pushLeaf('Sort order', a.entry.sort_order, b.entry.sort_order, fields);
      }
      const notes: string[] = [];
      if (a.section.id !== b.section.id) {
        notes.push(
          `Moved from ${sortedLabel(olderSections, a.section.id)} to ${sortedLabel(newerSections, b.section.id)}`
        );
      } else if (movedWithin.has(entry.id)) {
        const shift = positionChange(
          a.section.entries.map((e) => e.id),
          b.section.entries.map((e) => e.id),
          entry.id
        );
        if (shift) {
          notes.push(`Moved from position ${shift.from} to ${shift.to} in ${b.section.title}`);
        }
      }
      if (fields.length || notes.length) {
        groups.push({
          key,
          scope: 'entry',
          heading: `${b.section.title}: ${entryLabel(b.entry)}`,
          kind: fields.length ? 'changed' : 'moved',
          notes,
          fields
        });
      }
    }
  }
  return groups;
}
