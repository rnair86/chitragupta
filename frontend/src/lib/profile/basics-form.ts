// Framework-free state for the Basics editor: the draft the form edits, the PUT body it
// sends, and the readable messages for errors.v1 details. The form shows only part of the
// basics; everything it does not show (address, other custom keys) is carried through from
// the saved copy unchanged.
import type { ApiErrorDetail, ProfileBasics, PutBasicsBody } from '#lib/api/client.ts';

export interface LinkDraft {
  label: string;
  url: string;
}

export interface VariantDraft {
  // Stays with the row while it moves, so labels and focus follow it.
  key: number;
  id?: string;
  name: string;
  headline: string;
  summary: string;
  removed: boolean;
}

export interface BasicsDraft {
  name: string;
  title: string;
  email: string;
  phone: string;
  city: string;
  region: string;
  countryCode: string;
  links: LinkDraft[];
  variants: VariantDraft[];
  seeking: string;
  monogram: string;
}

export interface FieldIssue {
  field: string;
  index?: number;
  message: string;
}

export const MAX_LINKS = 20;
export const MAX_VARIANTS = 20;

export function emptyLink(): LinkDraft {
  return { label: '', url: '' };
}

export function newVariant(variants: VariantDraft[]): VariantDraft {
  const key = variants.reduce((next, v) => Math.max(next, v.key + 1), 0);
  return { key, name: '', headline: '', summary: '', removed: false };
}

// The rows that stay after Save. A server detail index on summary_variants.* counts these.
export function keptVariants(draft: BasicsDraft): VariantDraft[] {
  return draft.variants.filter((v) => !v.removed);
}

// Card errors are keyed by position among the kept rows, so they move when a row leaves or
// returns. The error of a row that left is dropped.
export function rekeyVariantErrors(
  errors: Record<string, string>,
  before: VariantDraft[],
  after: VariantDraft[]
): Record<string, string> {
  return Object.fromEntries(
    Object.entries(errors).flatMap(([key, message]) => {
      const match = /^(summary_variants\.\w+):(\d+)$/.exec(key);
      if (!match) return [[key, message]];
      const position = after.indexOf(before[Number(match[2])]);
      return position < 0 ? [] : [[detailKey(match[1], position), message]];
    })
  );
}

function customText(custom: ProfileBasics['custom'], key: string): string {
  const value = custom[key];
  return typeof value === 'string' ? value : '';
}

export function draftFromBasics(basics: ProfileBasics): BasicsDraft {
  return {
    name: basics.name,
    title: basics.title,
    email: basics.email,
    phone: basics.phone,
    city: basics.location.city ?? '',
    region: basics.location.region ?? '',
    countryCode: basics.location.countryCode ?? '',
    links: basics.links.map((l) => ({ label: l.label, url: l.url })),
    variants: basics.summary_variants.map((v, key) => ({
      key,
      id: v.id,
      name: v.name,
      headline: v.headline ?? '',
      summary: v.summary,
      removed: false
    })),
    seeking: customText(basics.custom, 'seeking'),
    monogram: customText(basics.custom, 'monogram')
  };
}

const isBlank = (value: string) => value.trim() === '';

const isBlankLink = (l: LinkDraft) => isBlank(l.label) && isBlank(l.url);

// A saved variant is never "untouched": emptying it is an error, and Remove is how it goes.
const isUntouched = (v: VariantDraft) =>
  v.id === undefined && isBlank(v.name) && isBlank(v.headline) && isBlank(v.summary);

// Fully blank rows are never sent. Removing them from the draft before saving keeps the
// server's detail indexes pointing at the rows the member sees.
export function pruneBlankRows(draft: BasicsDraft): void {
  draft.links = draft.links.filter((l) => !isBlankLink(l));
  draft.variants = draft.variants.filter((v) => !isUntouched(v));
}

const constraintMessages: Record<string, string> = {
  email: 'Email must look like name@example.com.',
  'location.countryCode': 'Country Code must be two letters, such as US.',
  'links.url': 'URL must be a full address starting with http:// or https://.'
};

// The form uses novalidate so failures show inline; this words a failed browser constraint.
export function constraintMessage(key: string, browserMessage: string): string {
  return constraintMessages[key.replace(/:\d+$/, '')] ?? browserMessage;
}

export function validateDraft(draft: BasicsDraft): FieldIssue[] {
  const issues: FieldIssue[] = [];
  draft.links.forEach((link, index) => {
    if (isBlankLink(link)) return;
    if (isBlank(link.label)) {
      issues.push({
        field: 'links.label',
        index,
        message: 'Add a label for this link, or remove the row.'
      });
    }
    if (isBlank(link.url)) {
      issues.push({
        field: 'links.url',
        index,
        message: 'Add a URL for this link, or remove the row.'
      });
    }
  });
  keptVariants(draft).forEach((variant, index) => {
    if (isUntouched(variant)) return;
    if (isBlank(variant.name)) {
      issues.push({
        field: 'summary_variants.name',
        index,
        message: 'Add a name for this introduction.'
      });
    }
    if (isBlank(variant.summary)) {
      issues.push({
        field: 'summary_variants.summary',
        index,
        message: isBlank(variant.headline)
          ? 'Add a summary, or remove this introduction.'
          : 'Add a summary to keep this tagline.'
      });
    }
  });
  return issues;
}

function withText(target: Record<string, unknown>, key: string, value: string) {
  if (isBlank(value)) delete target[key];
  else target[key] = value;
}

export function toPutBody(draft: BasicsDraft, saved: ProfileBasics): PutBasicsBody {
  const location: Record<string, string> = {};
  const merged: Record<string, string | undefined> = {
    ...saved.location,
    city: draft.city,
    region: draft.region,
    countryCode: draft.countryCode
  };
  for (const [key, value] of Object.entries(merged)) {
    if (value !== undefined && value !== '') location[key] = value;
  }

  const custom: Record<string, unknown> = { ...saved.custom };
  withText(custom, 'seeking', draft.seeking);
  withText(custom, 'monogram', draft.monogram);

  return {
    expected_version: saved.version,
    name: draft.name,
    title: draft.title,
    email: draft.email,
    phone: draft.phone,
    location,
    links: draft.links.filter((l) => !isBlankLink(l)).map((l) => ({ label: l.label, url: l.url })),
    summary_variants: keptVariants(draft)
      .filter((v) => !isUntouched(v))
      .map((v) => ({
        ...(v.id === undefined ? {} : { id: v.id }),
        name: v.name,
        headline: v.headline,
        summary: v.summary
      })),
    custom
  };
}

export function isDirty(draft: BasicsDraft, saved: ProfileBasics): boolean {
  return JSON.stringify(draft) !== JSON.stringify(draftFromBasics(saved));
}

export function detailKey(field: string, index?: number | null): string {
  return index === undefined || index === null ? field : `${field}:${index}`;
}

const fieldLabels: Record<string, string> = {
  name: 'Name',
  title: 'Headline',
  email: 'Email',
  phone: 'Phone',
  'location.city': 'City',
  'location.region': 'Region',
  'location.countryCode': 'Country Code',
  links: 'Links',
  'links.label': 'Label',
  'links.url': 'URL',
  summary_variants: 'Introductions',
  'summary_variants.name': 'Introduction Name',
  'summary_variants.headline': 'Tagline',
  'summary_variants.summary': 'Summary',
  'custom.seeking': 'Seeking',
  'custom.monogram': 'Monogram'
};

// Server details carry a sentence fragment ("must be a single line"); prefix the field label.
export function fieldMessage(
  detail: Pick<ApiErrorDetail, 'field' | 'message'> & { index?: number | null }
): string {
  const label = fieldLabels[detail.field ?? ''] ?? 'This field';
  const text = (detail.message ?? 'is not valid').replace(/\.$/, '');
  return `${label} ${text}.`;
}
