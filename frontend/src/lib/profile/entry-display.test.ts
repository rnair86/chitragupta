import { describe, expect, it } from 'vitest';
import { entryHeading, entryLevel, featuredFirst } from './entry-display.ts';

describe('entryHeading', () => {
  it('falls back when no heading field holds text', () => {
    for (const data of [{}, { name: '  ' }, { position: 3, summary: 'Led the team.' }]) {
      expect(entryHeading(data)).toBe('Untitled entry');
    }
  });
});

describe('entryLevel', () => {
  it('returns the level text', () => {
    expect(entryLevel({ level: 'Expert' })).toBe('Expert');
  });

  it('is empty when the level is missing, blank or not text', () => {
    for (const data of [{}, { level: '  ' }, { level: 3 }]) {
      expect(entryLevel(data)).toBe('');
    }
  });
});

describe('featuredFirst', () => {
  const entry = (id: string, is_featured: boolean) => ({ id, is_featured });

  it('lists featured entries first and keeps the given order within each part', () => {
    const rows = [entry('a', false), entry('b', true), entry('c', false), entry('d', true)];
    expect(featuredFirst(rows).map((row) => row.id)).toEqual(['b', 'd', 'a', 'c']);
    expect(rows.map((row) => row.id)).toEqual(['a', 'b', 'c', 'd']);
  });
});
