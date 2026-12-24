// Framework-free state for the entry editor. The form is built from the entry type's field
// definition (rest-routes 4.1), so one editor serves every section. Values are kept as strings
// while editing; toEntryData turns them into the `data` object rest-routes 4.3 expects.
import type {
  ApiErrorDetail,
  EntryData,
  EntryTypeDefinition,
  FieldDefinition,
  ProfileEntry
} from '#lib/api/client.ts';
import type { FieldIssue } from './basics-form.ts';

export interface HighlightDraft {
  // Stable within this page for keyed rendering; never sent.
  key: string;
  // The saved highlight's ID, or '' for a row added in this edit.
  id: string;
  text: string;
}

export interface EntryDraft {
  values: Record<string, string>;
  highlights: HighlightDraft[];
  // The one display flag this entry type offers: compact or featured.
  flagged: boolean;
}

export type DisplayFlag = 'compact' | 'featured';

export function displayFlag(entryType: string): DisplayFlag | undefined {
  if (entryType === 'work' || entryType === 'volunteer') return 'compact';
  return entryType === 'skill' ? 'featured' : undefined;
}

export const MAX_HIGHLIGHTS = 100;

let nextKey = 0;
function rowKey(): string {
  nextKey += 1;
  return `row-${nextKey}`;
}

const isBlank = (value: string) => value.trim() === '';

function savedHighlights(entry?: ProfileEntry): { id: string; text: string }[] {
  const raw = entry?.data.highlights;
  if (!Array.isArray(raw)) return [];
  const out: { id: string; text: string }[] = [];
  for (const item of raw) {
    if (item && typeof item === 'object') {
      const rec = item as Record<string, unknown>;
      out.push({
        id: typeof rec.id === 'string' ? rec.id : '',
        text: typeof rec.text === 'string' ? rec.text : ''
      });
    }
  }
  return out;
}

export function draftFromEntry(def: EntryTypeDefinition, entry?: ProfileEntry): EntryDraft {
  const values: Record<string, string> = {};
  for (const field of def.fields) {
    if (field.kind === 'highlights') continue;
    const value = entry?.data[field.key];
    if (field.kind === 'list') {
      values[field.key] = Array.isArray(value)
        ? value.filter((v): v is string => typeof v === 'string').join('\n')
        : '';
    } else {
      values[field.key] = typeof value === 'string' ? value : '';
    }
  }
  const flag = displayFlag(def.entry_type);
  return {
    values,
    highlights: savedHighlights(entry).map((h) => ({ key: rowKey(), id: h.id, text: h.text })),
    flagged:
      (flag === 'compact' && entry?.display_style === 'compact') ||
      (flag === 'featured' && entry?.is_featured === true)
  };
}

// The server refuses a flag on any other entry type, so those send neither.
export function toDisplayFlags(
  entryType: string,
  draft: EntryDraft
): { display_style?: 'full' | 'compact'; is_featured?: boolean } {
  const flag = displayFlag(entryType);
  if (flag === 'compact') return { display_style: draft.flagged ? 'compact' : 'full' };
  return flag === 'featured' ? { is_featured: draft.flagged } : {};
}

export function addHighlight(draft: EntryDraft): void {
  draft.highlights.push({ key: rowKey(), id: '', text: '' });
}

export function removeHighlight(draft: EntryDraft, index: number): void {
  draft.highlights.splice(index, 1);
}

// Moves one row by delta (-1 up, +1 down). Returns false when the row is already at that end.
export function moveHighlight(draft: EntryDraft, index: number, delta: -1 | 1): boolean {
  const target = index + delta;
  if (target < 0 || target >= draft.highlights.length) return false;
  const [row] = draft.highlights.splice(index, 1);
  draft.highlights.splice(target, 0, row);
  return true;
}

// Removes rows left blank so the rows on screen line up with the indexes the server reports.
export function pruneBlankHighlights(draft: EntryDraft): void {
  draft.highlights = draft.highlights.filter((h) => h.text.trim() !== '');
}

// JSON.stringify writes an integer-valued number such as 1e20 as 100000000000000000000, which
// the server rejects as an inexact integer (rest-routes 4.3). Exponent form keeps the same value
// and passes, so saving an entry never changes or blocks the custom numbers it was loaded with.
export function serializeEntryBody(value: unknown): string {
  if (typeof value === 'number' && Number.isInteger(value) && !Number.isSafeInteger(value)) {
    return value.toExponential();
  }
  if (Array.isArray(value)) return `[${value.map(serializeEntryBody).join(',')}]`;
  if (value !== null && typeof value === 'object') {
    const parts = Object.entries(value)
      .filter(([, v]) => v !== undefined)
      .map(([k, v]) => `${JSON.stringify(k)}:${serializeEntryBody(v)}`);
    return `{${parts.join(',')}}`;
  }
  return JSON.stringify(value);
}

// Builds the request `data`. Keys the form does not show (custom) come from the saved entry.
export function toEntryData(
  def: EntryTypeDefinition,
  draft: EntryDraft,
  saved?: ProfileEntry
): EntryData {
  const data: EntryData = {};
  for (const field of def.fields) {
    if (field.kind === 'highlights') {
      const rows = draft.highlights
        .map((h) => ({ id: h.id, text: h.text.replace(/\s*[\r\n]+\s*/g, ' ').trim() }))
        .filter((h) => h.text !== '')
        .map((h) => (h.id ? { id: h.id, text: h.text } : { text: h.text }));
      if (rows.length > 0) data[field.key] = rows;
      continue;
    }
    const value = draft.values[field.key] ?? '';
    if (field.kind === 'list') {
      const items = value
        .split(/\r?\n/)
        .map((v) => v.trim())
        .filter((v) => v !== '');
      if (items.length > 0) data[field.key] = items;
    } else if (!isBlank(value)) {
      data[field.key] = value;
    }
  }
  const custom = saved?.data.custom;
  if (custom && typeof custom === 'object' && Object.keys(custom).length > 0) {
    data.custom = custom;
  }
  return data;
}

const datePattern = /^\d{4}(-\d{2}(-\d{2})?)?$/;

// Mirrors the server's partial date rule so most mistakes show before a round trip.
function realDate(value: string): boolean {
  const [y, m, d] = value.split('-').map(Number);
  if (m === undefined) return true;
  if (m < 1 || m > 12) return false;
  if (d === undefined) return true;
  const date = new Date(Date.UTC(y, m - 1, d));
  return date.getUTCMonth() === m - 1 && date.getUTCDate() === d;
}

export function validateEntryDraft(def: EntryTypeDefinition, draft: EntryDraft): FieldIssue[] {
  const issues: FieldIssue[] = [];
  for (const field of def.fields) {
    if (field.kind === 'highlights') continue;
    const value = (draft.values[field.key] ?? '').trim();
    const path = `data.${field.key}`;
    if (value === '') {
      if (field.required) issues.push({ field: path, message: `${field.label} is required.` });
      continue;
    }
    if (field.kind === 'date') {
      if (!datePattern.test(value)) {
        issues.push({
          field: path,
          message: `${field.label} must be a date written YYYY, YYYY-MM or YYYY-MM-DD.`
        });
      } else if (!realDate(value)) {
        issues.push({ field: path, message: `${field.label} must be a real calendar date.` });
      }
    }
  }
  return issues;
}

const enumLabels: Record<string, string> = {
  full_time: 'Full-time',
  part_time: 'Part-time'
};

// Contract values are snake_case; members see plain words.
export function enumLabel(value: string): string {
  const known = enumLabels[value];
  if (known) return known;
  const words = value.replace(/_/g, ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

// Date fields show their format as a placeholder and in the error message, so only the meaning
// of an empty work end date and the list input convention need a hint.
export function fieldHint(entryType: string, field: FieldDefinition): string | undefined {
  if (entryType === 'work' && field.key === 'endDate') return 'Leave empty for a current role.';
  if (field.kind === 'list') return 'One per line.';
  return undefined;
}

export type FieldSpan = 'full' | 'half' | 'third';

export interface FieldLayout {
  field: FieldDefinition;
  span: FieldSpan;
  // On phones text is full width and short fields pair up, like Start and End in the mockup.
  narrowSpan: 'full' | 'half';
}

// Orders the form like the mockups: text fields in pairs, then dates and choices on one row, then
// long fields. Highlights have their own editor and are left out.
export function layoutFields(def: EntryTypeDefinition): FieldLayout[] {
  const regular = def.fields.filter((f) => f.kind === 'text' || f.kind === 'url');
  const short = [
    ...def.fields.filter((f) => f.kind === 'date'),
    ...def.fields.filter((f) => f.kind === 'enum')
  ];
  const wide = def.fields.filter((f) => f.kind === 'longtext' || f.kind === 'list');
  const shortSpan: FieldSpan = short.length >= 3 ? 'third' : 'half';
  return [
    ...regular.map((field, i) => ({
      field,
      // An odd one out takes the whole row instead of leaving a gap beside it.
      span: (i === regular.length - 1 && regular.length % 2 === 1 ? 'full' : 'half') as FieldSpan,
      narrowSpan: 'full' as const
    })),
    ...short.map((field, i) => ({
      field,
      span: shortSpan,
      narrowSpan:
        i === short.length - 1 && short.length % 2 === 1 ? ('full' as const) : ('half' as const)
    })),
    ...wide.map((field) => ({ field, span: 'full' as FieldSpan, narrowSpan: 'full' as const }))
  ];
}

// An empty work end date means a current role (CHIT-18), shown as Present.
export function formatDateRange(entryType: string, data: Record<string, unknown>): string {
  const text = (key: string) => (typeof data[key] === 'string' ? (data[key] as string) : '');
  const start = text('startDate') || text('date') || text('releaseDate');
  const end = text('endDate');
  if (!start) return end;
  if (end) return `${start} – ${end}`;
  return entryType === 'work' ? `${start} – Present` : start;
}

// Server details name a dotted path and a sentence fragment ("must be a date"); prefix a label.
export function entryFieldMessage(
  def: EntryTypeDefinition,
  detail: Pick<ApiErrorDetail, 'field' | 'message'> & { index?: number | null }
): string {
  const path = detail.field ?? '';
  const text = (detail.message ?? 'is not valid').replace(/\.$/, '');
  if (path.startsWith('data.highlights.') && typeof detail.index === 'number') {
    return `Highlight ${detail.index + 1} ${text}.`;
  }
  const key = path.replace(/^data\./, '');
  const label = def.fields.find((f) => f.key === key)?.label ?? 'This field';
  return `${label} ${text}.`;
}
