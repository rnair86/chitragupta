// Turns a revision's frozen content (resume-content.v1) into what the document page prints.
// Every value stays plain text; only web and mail addresses become links.
import { formatDateRange } from '../profile/definition-form.ts';
import {
  entryHeading,
  entryHighlights,
  entrySubtitle,
  entrySummary,
  entryTags
} from '../profile/entry-display.ts';

export interface ViewLink {
  label: string;
  url: string;
  href: string | null;
}

export interface CustomValue {
  key: string;
  value: string;
}

export interface EntryView {
  id: string;
  heading: string;
  subtitle: string;
  dates: string;
  details: string[];
  link: ViewLink | null;
  summary: string;
  highlights: { id: string; text: string }[];
  tags: string[];
  custom: CustomValue[];
}

export interface SectionView {
  id: string;
  title: string;
  entries: EntryView[];
}

export interface ResumeView {
  // The head's title, company and role as this revision froze them.
  title: string;
  company: string;
  role: string;
  name: string;
  headline: string;
  contacts: string[];
  links: ViewLink[];
  summary: string;
  custom: CustomValue[];
  sections: SectionView[];
}

type Json = Record<string, unknown>;

const record = (value: unknown): Json =>
  value && typeof value === 'object' && !Array.isArray(value) ? (value as Json) : {};
const list = (value: unknown): unknown[] => (Array.isArray(value) ? value : []);
const text = (value: unknown): string => (typeof value === 'string' ? value : '');

export function safeHref(url: string): string | null {
  return /^(https?:\/\/|mailto:)/i.test(url) ? url : null;
}

function customValues(value: unknown): CustomValue[] {
  return Object.entries(record(value)).map(([key, item]) => ({
    key,
    value: typeof item === 'string' ? item : JSON.stringify(item)
  }));
}

function viewLink(label: string, url: string): ViewLink {
  return { label: label || url, url, href: safeHref(url) };
}

// The fields a resume prints beside the heading, subtitle and dates.
function entryDetails(data: Json, shown: string[]): string[] {
  const humanize = (value: string) =>
    value.replaceAll('_', ' ').replace(/^./, (first) => first.toUpperCase());
  return [
    text(data.organization),
    text(data.location),
    humanize(text(data.employment_type)),
    text(data.studyType),
    text(data.category),
    text(data.level),
    humanize(text(data.status)),
    data.score ? `Score ${text(data.score)}` : ''
  ].filter((value) => value !== '' && !shown.includes(value));
}

function entryView(value: unknown, entryType: string): EntryView {
  const entry = record(value);
  const data = record(entry.data);
  const heading = entryHeading(data);
  const subtitle = entrySubtitle(data);
  return {
    id: text(entry.entry_id),
    heading,
    subtitle,
    dates: formatDateRange(entryType, data),
    details: entryDetails(data, [heading, subtitle]),
    link: data.url ? viewLink('', text(data.url)) : null,
    summary: entrySummary(data),
    highlights: entryHighlights(data),
    tags: entryTags(data),
    custom: customValues(data.custom)
  };
}

export function parseResumeContent(content: unknown): ResumeView | null {
  const root = record(content);
  if (root.content_schema_version !== 1) return null;
  const basics = record(root.basics);
  const location = record(basics.location);
  const place = ['address', 'city', 'region', 'postalCode', 'countryCode']
    .map((key) => text(location[key]))
    .filter(Boolean)
    .join(', ');
  const frozen = record(root.document);
  return {
    title: text(frozen.title),
    company: text(frozen.company),
    role: text(frozen.role),
    name: text(basics.name),
    headline: text(basics.headline),
    contacts: [place, text(basics.email), text(basics.phone)].filter(Boolean),
    links: list(basics.links).map((value) => {
      const link = record(value);
      return viewLink(text(link.label), text(link.url));
    }),
    summary: text(basics.summary),
    custom: customValues(basics.custom),
    sections: list(root.sections).map((value) => {
      const section = record(value);
      const type = text(section.entry_type);
      return {
        id: text(section.section_id),
        title: text(section.title),
        entries: list(section.entries).map((entry) => entryView(entry, type))
      };
    })
  };
}

export function savedBy(revision: { created_by: string; api_token_name: string | null }): string {
  if (revision.created_by !== 'agent') return 'Saved by you';
  return revision.api_token_name ? `Saved by ${revision.api_token_name}` : 'Saved by an agent';
}

const timeFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

export function formatTime(value: string): string {
  return timeFormat.format(new Date(value));
}
