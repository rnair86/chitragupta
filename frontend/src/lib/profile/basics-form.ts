// Framework-free state for the Basics editor: the draft the form edits, the PUT body it
// sends, and the readable messages for errors.v1 details. The form shows only part of the
// basics; everything it does not show (address, later summary variants, other custom keys)
// is carried through from the saved copy unchanged.
import type { ApiErrorDetail, ProfileBasics, PutBasicsBody } from '#lib/api/client.ts';

export interface LinkDraft {
  label: string;
  url: string;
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
  tagline: string;
  summary: string;
  seeking: string;
  monogram: string;
}

export interface FieldIssue {
  field: string;
  index?: number;
  message: string;
}

export const MAX_LINKS = 20;
const DEFAULT_VARIANT_NAME = 'Default';

export function emptyLink(): LinkDraft {
  return { label: '', url: '' };
}

function customText(custom: ProfileBasics['custom'], key: string): string {
  const value = custom[key];
  return typeof value === 'string' ? value : '';
}

export function draftFromBasics(basics: ProfileBasics): BasicsDraft {
  const first = basics.summary_variants[0];
  return {
    name: basics.name,
    title: basics.title,
    email: basics.email,
    phone: basics.phone,
    city: basics.location.city ?? '',
    region: basics.location.region ?? '',
    countryCode: basics.location.countryCode ?? '',
    links: basics.links.map((l) => ({ label: l.label, url: l.url })),
    tagline: first?.headline ?? '',
    summary: first?.summary ?? '',
    seeking: customText(basics.custom, 'seeking'),
    monogram: customText(basics.custom, 'monogram')
  };
}

const isBlank = (value: string) => value.trim() === '';

// Fully blank rows are never sent. Removing them from the draft before saving keeps the
// server's links.* detail indexes pointing at the rows the member sees.
export function pruneBlankLinks(draft: BasicsDraft): void {
  draft.links = draft.links.filter((l) => !(isBlank(l.label) && isBlank(l.url)));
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
    if (isBlank(link.label) && isBlank(link.url)) return;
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
  if (isBlank(draft.summary) && !isBlank(draft.tagline)) {
    issues.push({
      field: 'summary_variants.summary',
      index: 0,
      message: 'Add a summary to keep this tagline.'
    });
  }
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

  const [first, ...rest] = saved.summary_variants;
  const variants: PutBasicsBody['summary_variants'] = [];
  if (!isBlank(draft.summary)) {
    variants.push({
      ...(first ? { id: first.id } : {}),
      name: first?.name ?? DEFAULT_VARIANT_NAME,
      headline: draft.tagline,
      summary: draft.summary
    });
  }
  variants.push(...rest);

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
    links: draft.links
      .filter((l) => !(isBlank(l.label) && isBlank(l.url)))
      .map((l) => ({ label: l.label, url: l.url })),
    summary_variants: variants,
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
