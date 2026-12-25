import { describe, expect, it } from 'vitest';
import fixture from '../../../../docs/contracts/fixtures/documents/get_document.result.json';
import { parseResumeContent, safeHref, savedBy, formatTime } from './resume-view.ts';

describe('parseResumeContent', () => {
  const view = parseResumeContent(fixture.revision.content)!;

  it('reads the frozen header', () => {
    expect(view.title).toBe('Acme Corp - Senior Data Engineer');
    expect(view.role).toBe('Senior Data Engineer');
    expect(view.name).toBe('Jordan Example');
    expect(view.headline).toBe('Platform Data Engineer');
    expect(view.summary).toBe('Designs streaming data platforms that product teams can trust.');
    expect(view.contacts).toEqual(['Springfield, IL, US', 'jordan@example.com', '+1 555 0100']);
    expect(view.links).toEqual([
      {
        label: 'Portfolio',
        url: 'https://example.com/jordan',
        href: 'https://example.com/jordan'
      }
    ]);
    expect(view.custom).toEqual([{ key: 'monogram', value: 'JE' }]);
  });

  it('keeps sections, entries and highlights in print order', () => {
    expect(view.sections.map((section) => section.title)).toEqual(['Work', 'Skills', 'Education']);
    const [first, second] = view.sections[0].entries;
    expect(first.heading).toBe('Data Engineer');
    expect(first.subtitle).toBe('Example Robotics');
    expect(first.dates).toBe('2022-03 – Present');
    expect(first.details).toEqual(['Springfield, IL', 'Full time']);
    expect(first.summary).toBe('Led data platform reliability for telemetry pipelines.');
    expect(first.highlights.map((h) => h.text)[1]).toBe(
      'Cut nightly batch time from 4 hours to 50 minutes.'
    );
    expect(second.dates).toBe('2019-06 – 2022-02');
    expect(view.sections[1].entries[0].tags).toEqual(['Python', 'SQL', 'Airflow', 'Kafka']);
    expect(view.sections[2].entries[0].heading).toBe('State University');
    expect(view.sections[2].entries[0].details).toEqual(['BSc']);
  });

  it('keeps markup in stored text as text', () => {
    const parsed = parseResumeContent({
      content_schema_version: 1,
      basics: { name: '<img src=x onerror=alert(1)>', links: [], location: {}, custom: {} },
      sections: []
    })!;
    expect(parsed.name).toBe('<img src=x onerror=alert(1)>');
  });

  it('refuses a content version it does not know', () => {
    expect(parseResumeContent({ content_schema_version: 2 })).toBeNull();
    expect(parseResumeContent(null)).toBeNull();
  });
});

describe('safeHref', () => {
  it('links only web and mail addresses', () => {
    expect(safeHref('https://example.com/a')).toBe('https://example.com/a');
    expect(safeHref('http://example.com')).toBe('http://example.com');
    expect(safeHref('mailto:a@example.com')).toBe('mailto:a@example.com');
    expect(safeHref('javascript:alert(1)')).toBeNull();
    expect(safeHref(' JavaScript:alert(1)')).toBeNull();
    expect(safeHref('data:text/html,<p>x</p>')).toBeNull();
    expect(safeHref('//evil.example')).toBeNull();
    expect(safeHref('example.com')).toBeNull();
  });
});

describe('savedBy', () => {
  it('names the member, the token, or an unnamed agent', () => {
    expect(savedBy({ created_by: 'user', api_token_name: null })).toBe('Saved by you');
    expect(savedBy({ created_by: 'agent', api_token_name: 'Tailoring' })).toBe(
      'Saved by Tailoring'
    );
    expect(savedBy({ created_by: 'agent', api_token_name: null })).toBe('Saved by an agent');
  });
});

describe('formatTime', () => {
  it('writes a date and a time', () => {
    expect(formatTime('2026-12-25T12:00:00Z')).toMatch(/2026/);
  });
});
