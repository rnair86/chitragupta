import { describe, expect, it } from 'vitest';
import type { ProfileBasics } from '#lib/api/client.ts';
import {
  constraintMessage,
  detailKey,
  draftFromBasics,
  emptyLink,
  fieldMessage,
  isDirty,
  keptVariants,
  newVariant,
  pruneBlankRows,
  rekeyVariantErrors,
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
    expect(draft.variants.map((v) => v.id)).toEqual(['v1', 'v2']);
    expect(draft.variants[0].summary).toBe('First.\n\nSecond.');
    expect(draft.variants[0].headline).toBe('Builds pipelines');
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

  it('keeps fields the form does not show: address and other custom keys', () => {
    const draft = draftFromBasics(saved);
    draft.city = 'Chicago';
    draft.seeking = '';
    const body = toPutBody(draft, saved);
    expect(body.location).toEqual({ ...saved.location, city: 'Chicago' });
    expect(body.summary_variants).toEqual(saved.summary_variants);
    expect(body.custom).toEqual({ monogram: 'JE', theme: { accent: 'blue' } });
  });

  it('reads a variant saved without a headline as an empty one', () => {
    const draft = draftFromBasics({
      ...saved,
      summary_variants: [{ id: 'v3', name: 'Bare', summary: 'Text.' }]
    });
    expect(draft.variants[0].headline).toBe('');
  });

  it('changes only the edited variant and keeps every ID', () => {
    const draft = draftFromBasics(saved);
    draft.variants[1].summary = 'Edited.';
    expect(isDirty(draft, saved)).toBe(true);
    expect(toPutBody(draft, saved).summary_variants).toEqual([
      saved.summary_variants[0],
      { ...saved.summary_variants[1], summary: 'Edited.' }
    ]);
  });

  it('sends a new variant without an ID, after the saved ones', () => {
    const draft = draftFromBasics(saved);
    const added = newVariant(draft.variants);
    expect(added.key).toBe(2);
    draft.variants.push({ ...added, name: 'Lead', summary: 'Leads teams.' });
    expect(toPutBody(draft, saved).summary_variants[2]).toEqual({
      name: 'Lead',
      headline: '',
      summary: 'Leads teams.'
    });
  });

  it('leaves a removed variant out of the save and takes it back when restored', () => {
    const draft = draftFromBasics(saved);
    draft.variants[0].removed = true;
    expect(keptVariants(draft).map((v) => v.id)).toEqual(['v2']);
    expect(toPutBody(draft, saved).summary_variants).toEqual([saved.summary_variants[1]]);
    draft.variants[0].removed = false;
    expect(toPutBody(draft, saved).summary_variants).toEqual(saved.summary_variants);
  });

  it('drops an untouched new variant, but not a saved one that was emptied', () => {
    const draft = draftFromBasics(saved);
    draft.variants.splice(1, 0, newVariant(draft.variants));
    expect(validateDraft(draft)).toEqual([]);
    expect(toPutBody(draft, saved).summary_variants).toEqual(saved.summary_variants);
    Object.assign(draft.variants[2], { name: '', summary: '' });
    pruneBlankRows(draft);
    expect(draft.variants.map((v) => v.id)).toEqual(['v1', 'v2']);
    expect(validateDraft(draft).map((i) => [i.field, i.index])).toEqual([
      ['summary_variants.name', 1],
      ['summary_variants.summary', 1]
    ]);
  });

  it('reports a missing name or summary by position among the kept variants', () => {
    const draft = draftFromBasics(saved);
    draft.variants[0].removed = true;
    draft.variants[1].name = ' ';
    draft.variants.push({ ...newVariant(draft.variants), name: 'Lead' });
    expect(validateDraft(draft)).toEqual([
      { field: 'summary_variants.name', index: 0, message: 'Add a name for this introduction.' },
      {
        field: 'summary_variants.summary',
        index: 1,
        message: 'Add a summary, or remove this introduction.'
      }
    ]);
  });

  it('moves each card error with its card when another one is removed', () => {
    const [first, second] = draftFromBasics(saved).variants;
    const errors = {
      email: 'Bad email.',
      'summary_variants.name:0': 'First.',
      'summary_variants.summary:1': 'Second.'
    };
    expect(rekeyVariantErrors(errors, [first, second], [second])).toEqual({
      email: 'Bad email.',
      'summary_variants.summary:0': 'Second.'
    });
    expect(
      rekeyVariantErrors({ 'summary_variants.name:0': 'Second.' }, [second], [first, second])
    ).toEqual({ 'summary_variants.name:1': 'Second.' });
  });

  it('asks for a summary before keeping a tagline alone', () => {
    const draft = draftFromBasics(saved);
    draft.variants[0].summary = '';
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
    expect(fieldMessage({ field: 'summary_variants.name', index: 1, message: 'is required' })).toBe(
      'Introduction Name is required.'
    );
  });

  it('prunes blank link rows so server error indexes match the rows on screen', () => {
    const draft = draftFromBasics(saved);
    draft.links = [emptyLink(), { label: 'Files', url: 'ftp://files.example.com' }, emptyLink()];
    pruneBlankRows(draft);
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
