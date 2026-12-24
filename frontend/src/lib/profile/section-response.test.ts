import { describe, expect, it } from 'vitest';
import { sectionProblem } from './section-response.ts';

const failure = (field: string, message = 'server says') => ({
  code: 'conflict',
  message,
  details: [{ field, message }]
});

describe('sectionProblem', () => {
  it('accepts 200, 201 and 204', () => {
    for (const status of [200, 201, 204]) expect(sectionProblem(status, undefined)).toBeNull();
  });

  it('tells the three conflicts apart by field', () => {
    expect(sectionProblem(409, failure('member') as never)?.kind).toBe('member');
    expect(sectionProblem(409, failure('expected_version') as never)?.kind).toBe('stale');
    expect(sectionProblem(409, failure('section_id') as never)?.kind).toBe('entries');
  });

  it('recognises the password gate', () => {
    const gate = { code: 'forbidden', details: [{ field: 'must_change_password' }] };
    expect(sectionProblem(403, gate as never)?.kind).toBe('gate');
  });

  it('reports a section that is gone', () => {
    expect(sectionProblem(404, undefined)?.kind).toBe('missing');
  });

  it('keeps the server message for a refused title', () => {
    const problem = sectionProblem(
      400,
      failure('title', 'a profile holds at most 50 sections') as never
    );
    expect(problem).toEqual({
      kind: 'invalid',
      message: 'A profile holds at most 50 sections.'
    });
  });

  it('explains an ended session and any other failure', () => {
    expect(sectionProblem(401, undefined)?.message).toContain('session ended');
    expect(sectionProblem(500, undefined)).toEqual({
      kind: 'failed',
      message: 'Could not save this section (HTTP 500). Try again.'
    });
  });
});
