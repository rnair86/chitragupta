import { describe, expect, it } from 'vitest';
import {
  applyKnownCheckpoints,
  compareCheckpoints,
  mergeCheckpoints,
  type Checkpoint
} from './checkpoints.ts';

const at = (name: string, created_at = '2026-12-17T18:00:00.000Z'): Checkpoint => ({
  name,
  created_at
});
const names = (list: Checkpoint[]) => list.map((c) => c.name);

describe('mergeCheckpoints', () => {
  it('lists a checkpoint once when the list response already holds the committed write', () => {
    const merged = mergeCheckpoints([at('Stable')], [at('Stable')]);
    expect(names(merged)).toEqual(['Stable']);
  });

  it('orders by created_at, then name by code point like the API', () => {
    const merged = mergeCheckpoints([
      at('b', '2026-12-17T18:00:01.000Z'),
      at('z'),
      at('a'),
      // UTF-16 puts the emoji (a surrogate pair) before U+FF5E; code point order puts it after.
      at('\u{1F600}'),
      at('\uFF5E')
    ]);
    expect(names(merged)).toEqual(['a', 'z', '\uFF5E', '\u{1F600}', 'b']);
  });

  it('keeps the first list on a name clash', () => {
    const merged = mergeCheckpoints(
      [at('x', '2026-12-17T18:00:00.000Z')],
      [at('x', '2026-12-17T19:00:00.000Z')]
    );
    expect(merged).toEqual([at('x', '2026-12-17T18:00:00.000Z')]);
  });
});

describe('applyKnownCheckpoints', () => {
  const row = (id: string, checkpoints: Checkpoint[]) => ({ id, checkpoints });

  it('restores a write that an older list response left out', () => {
    // The GET captured the rows before the POST committed and finished after it.
    const stale = [row('r1', []), row('r2', [at('Other')])];
    const applied = applyKnownCheckpoints(stale, { r1: [at('Before import')] });
    expect(names(applied[0].checkpoints)).toEqual(['Before import']);
    expect(applied[1]).toBe(stale[1]);
  });

  it('does not duplicate a write the newer list response already carries', () => {
    const fresh = [row('r1', [at('Before import')])];
    const applied = applyKnownCheckpoints(fresh, { r1: [at('Before import')] });
    expect(names(applied[0].checkpoints)).toEqual(['Before import']);
  });
});

describe('compareCheckpoints', () => {
  it('is a total order on equal timestamps', () => {
    expect(compareCheckpoints(at('a'), at('b'))).toBeLessThan(0);
    expect(compareCheckpoints(at('b'), at('a'))).toBeGreaterThan(0);
    expect(compareCheckpoints(at('a'), at('a'))).toBe(0);
  });
});
