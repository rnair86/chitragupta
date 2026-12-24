import { describe, expect, it } from 'vitest';
import { moveNeighbour, reorderProblem, swapRequest } from './reorder.ts';

const row = (id: string, sort_order: number, version = 1, is_featured = false) => ({
  id,
  sort_order,
  version,
  is_featured
});

describe('swapRequest', () => {
  it('lists only the two swapped rows when the stored values are contiguous', () => {
    const rows = [row('a', 0, 4), row('b', 1, 7), row('c', 2, 2)];

    expect(swapRequest(rows, 'b', 'a')).toEqual({
      order: ['b', 'a', 'c'],
      moved: [
        { id: 'b', expected_version: 7 },
        { id: 'a', expected_version: 4 }
      ]
    });
  });

  it('also lists a row that stays in place but sits after a gap', () => {
    const rows = [row('a', 0), row('b', 1), row('c', 3, 5)];

    expect(swapRequest(rows, 'a', 'b').moved).toEqual([
      { id: 'b', expected_version: 1 },
      { id: 'a', expected_version: 1 },
      { id: 'c', expected_version: 5 }
    ]);
  });

  it('also lists a row that stays in place but sits in a tie', () => {
    const rows = [row('a', 0), row('b', 0), row('c', 0), row('d', 0)];

    const { order, moved } = swapRequest(rows, 'b', 'a');

    expect(order).toEqual(['b', 'a', 'c', 'd']);
    expect(moved.map((m) => m.id)).toEqual(['b', 'a', 'c', 'd']);
  });

  it('lists a swapped row whose stored value already equals its new position', () => {
    const rows = [row('a', 1), row('b', 1)];

    expect(swapRequest(rows, 'b', 'a').moved.map((m) => m.id)).toEqual(['b', 'a']);
  });
});

describe('moveNeighbour', () => {
  const rows = [row('a', 0), row('b', 1), row('c', 2)];

  it('returns the adjacent row in the direction of the move', () => {
    expect(moveNeighbour(rows, 'b', 'up')?.id).toBe('a');
    expect(moveNeighbour(rows, 'b', 'down')?.id).toBe('c');
  });

  it('has nothing above the first row or below the last', () => {
    expect(moveNeighbour(rows, 'a', 'up')).toBeUndefined();
    expect(moveNeighbour(rows, 'c', 'down')).toBeUndefined();
  });

  it('does not cross a group boundary', () => {
    const shown = [row('f', 2, 1, true), row('a', 0), row('b', 1)];
    const group = (r: { is_featured: boolean }) => r.is_featured;

    expect(moveNeighbour(shown, 'f', 'down', group)).toBeUndefined();
    expect(moveNeighbour(shown, 'a', 'up', group)).toBeUndefined();
    expect(moveNeighbour(shown, 'a', 'down', group)?.id).toBe('b');
  });

  it('returns nothing for an unknown row', () => {
    expect(moveNeighbour(rows, 'x', 'down')).toBeUndefined();
  });
});

describe('reorderProblem', () => {
  const error = (code: string, field?: string) =>
    ({ code, message: 'x', details: field ? [{ field, message: 'x' }] : [] }) as never;

  it('accepts a 200', () => {
    expect(reorderProblem(200, undefined)).toBeNull();
  });

  it('tells the password gate and member mismatch apart', () => {
    expect(reorderProblem(403, error('forbidden', 'must_change_password'))?.kind).toBe('gate');
    expect(reorderProblem(409, error('conflict', 'member'))?.kind).toBe('member');
  });

  it.each([404, 409])('asks for a reload on %i', (status) => {
    expect(reorderProblem(status, error('conflict', 'order'))).toEqual({
      kind: 'stale',
      message: 'Your profile changed elsewhere, so nothing moved. Reload to continue.'
    });
  });

  it('explains an ended session and other failures', () => {
    expect(reorderProblem(401, undefined)?.message).toContain('session ended');
    expect(reorderProblem(500, undefined)?.message).toContain('HTTP 500');
  });
});
