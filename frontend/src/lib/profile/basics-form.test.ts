import { describe, expect, it } from 'vitest';
import type { ProfileBasics } from '#lib/api/client.ts';
import {
  constraintMessage,
  detailKey,
  draftFromBasics,
  emptyLink,
  fieldMessage,
  isDirty,
  pruneBlankLinks,
  toPutBody,
  validateDraft
} from './basics-form.ts';

const saved: ProfileBasics = {
  version: 3,
  name: 'Jordan Example',
  title: 'Data Engineer',
  email: 'jordan@example.com',
  phone: '',
  location: {
    address: '1 Main St',
    postalCode: '62701',
    city: 'Springfield',
    region: 'IL',
    countryCode: 'US'
  },
  links: [{ label: 'Portfolio', url: 'https://example.com/jordan' }],
  summary_variants: [
    { id: 'v1', name: 'Default', headline: 'Builds pipelines', summary: 'First.\n\nSecond.' },
    { id: 'v2', name: 'Short', headline: '', summary: 'Short one.' }
  ],
  custom: { seeking: 'Senior roles', monogram: 'JE', theme: { accent: 'blue' } }
};

describe('basics form state', () => {
  it('round-trips saved basics without changes', () => {
    const draft = draftFromBasics(saved);
    expect(draft.summary).toBe('First.\n\nSecond.');
    expect(draft.tagline).toBe('Builds pipelines');
    expect(isDirty(draft, saved)).toBe(false);
    expect(toPutBody(draft, saved)).toEqual({
      expected_version: 3,
      name: 'Jordan Example',
      title: 'Data Engineer',
      email: 'jordan@example.com',
      phone: '',
      location: saved.location,
      links: saved.links,
      summary_variants: saved.summary_variants,
      custom: saved.custom
    });
  });

  it('keeps fields the form does not show: address, later variants and other custom keys', () => {
    const draft = draftFromBasics(saved);
    draft.city = 'Chicago';
    draft.seeking = '';
    const body = toPutBody(draft, saved);
    expect(body.location).toEqual({ ...saved.location, city: 'Chicago' });
    expect(body.summary_variants[1]).toEqual(saved.summary_variants[1]);
    expect(body.custom).toEqual({ monogram: 'JE', theme: { accent: 'blue' } });
  });

  it('starts a first variant when Summary is filled on an empty profile', () => {
    const empty: ProfileBasics = {
      ...saved,
      version: 0,
      links: [],
      summary_variants: [],
      custom: {}
    };
    const draft = draftFromBasics(empty);
    expect(draft.links).toEqual([]);
    draft.summary = 'Hello';
    const body = toPutBody(draft, empty);
    expect(body.summary_variants).toEqual([{ name: 'Default', headline: '', summary: 'Hello' }]);
    expect(body.expected_version).toBe(0);
  });

  it('removes the first variant when Summary and tagline are both cleared', () => {
    const draft = draftFromBasics(saved);
    draft.summary = '  ';
    draft.tagline = '';
    expect(validateDraft(draft)).toEqual([]);
    expect(toPutBody(draft, saved).summary_variants).toEqual([saved.summary_variants[1]]);
  });

  it('asks for a summary before keeping a tagline alone', () => {
    const draft = draftFromBasics(saved);
    draft.summary = '';
    expect(validateDraft(draft)).toEqual([
      {
        field: 'summary_variants.summary',
        index: 0,
        message: 'Add a summary to keep this tagline.'
      }
    ]);
  });

  it('requires both parts of a link and drops fully blank link rows', () => {
    const draft = draftFromBasics(saved);
    draft.links.push(emptyLink(), { label: 'Blog', url: '' });
    expect(validateDraft(draft)).toEqual([
      { field: 'links.url', index: 2, message: 'Add a URL for this link, or remove the row.' }
    ]);
    draft.links[2].url = 'https://example.com/blog';
    expect(toPutBody(draft, saved).links).toEqual([
      saved.links[0],
      { label: 'Blog', url: 'https://example.com/blog' }
    ]);
  });

  it('turns server details into readable messages keyed by field and index', () => {
    expect(detailKey('links.url', 1)).toBe('links.url:1');
    expect(detailKey('email')).toBe('email');
    expect(
      fieldMessage({
        field: 'links.url',
        index: 1,
        message: 'must be an absolute http or https URL'
      })
    ).toBe('URL must be an absolute http or https URL.');
    expect(
      fieldMessage({ field: 'custom.monogram', message: 'must be at most 4 characters' })
    ).toBe('Monogram must be at most 4 characters.');
  });

  it('prunes blank link rows so server error indexes match the rows on screen', () => {
    const draft = draftFromBasics(saved);
    draft.links = [emptyLink(), { label: 'Files', url: 'ftp://files.example.com' }, emptyLink()];
    pruneBlankLinks(draft);
    expect(draft.links).toEqual([{ label: 'Files', url: 'ftp://files.example.com' }]);
    expect(toPutBody(draft, saved).links).toEqual(draft.links);
  });

  it('words browser constraint failures as inline messages', () => {
    expect(constraintMessage('email', 'x')).toBe('Email must look like name@example.com.');
    expect(constraintMessage('location.countryCode', 'x')).toBe(
      'Country Code must be two letters, such as US.'
    );
    expect(constraintMessage('links.url:2', 'x')).toBe(
      'URL must be a full address starting with http:// or https://.'
    );
    expect(constraintMessage('name', 'Please shorten this text.')).toBe(
      'Please shorten this text.'
    );
  });
});
