import { describe, expect, it } from 'vitest';
import type { RevisionSummary } from '#lib/api/client.ts';
import { appendRevisions, groupRevisionBursts } from './burst.ts';

const T0 = Date.parse('2026-01-01T12:00:00.000Z');

function rev(
  version: number,
  msAgo: number,
  by: RevisionSummary['created_by'] = 'user',
  tokenId: string | null = null,
  tokenName: string | null = null
): RevisionSummary {
  return {
    id: `rev-${version}`,
    version,
    created_at: new Date(T0 - msAgo).toISOString(),
    created_by: by,
    api_token_id: tokenId,
    token_name: tokenName,
    change_summary: '',
    checkpoints: []
  };
}

const sizes = (revisions: RevisionSummary[]) =>
  groupRevisionBursts(revisions).map((b) => b.revisions.length);

describe('groupRevisionBursts', () => {
  it('returns no groups for no revisions', () => {
    expect(groupRevisionBursts([])).toEqual([]);
  });

  it('groups consecutive writes by the same user under ten minutes apart', () => {
    expect(sizes([rev(3, 0), rev(2, 60_000), rev(1, 120_000)])).toEqual([3]);
  });

  it('groups an agent multi-write burst by api_token_id', () => {
    const bursts = groupRevisionBursts([
      rev(3, 0, 'agent', 'tok-a', 'Resume agent'),
      rev(2, 30_000, 'agent', 'tok-a', 'Resume agent'),
      rev(1, 60_000, 'agent', 'tok-a', 'Resume agent')
    ]);
    expect(bursts).toHaveLength(1);
    expect(bursts[0]).toMatchObject({ createdBy: 'agent', apiTokenId: 'tok-a', key: 'rev-3' });
  });

  it('keeps two tokens with the same name apart', () => {
    expect(
      sizes([
        rev(2, 0, 'agent', 'tok-a', 'Shared name'),
        rev(1, 1_000, 'agent', 'tok-b', 'Shared name')
      ])
    ).toEqual([1, 1]);
  });

  it('keeps different actors apart', () => {
    expect(sizes([rev(2, 0, 'user'), rev(1, 1_000, 'agent', 'tok-a')])).toEqual([1, 1]);
  });

  it('groups a gap of 9m59.999s and splits at exactly 10m00.000s', () => {
    expect(sizes([rev(2, 0), rev(1, 599_999)])).toEqual([2]);
    expect(sizes([rev(2, 0), rev(1, 600_000)])).toEqual([1, 1]);
  });

  it('measures the gap between neighbours, so a long chain stays one burst', () => {
    expect(sizes([rev(4, 0), rev(3, 500_000), rev(2, 1_000_000), rev(1, 1_500_000)])).toEqual([4]);
  });

  it('keeps one burst whole when a second page is appended across the boundary', () => {
    const firstPage = [rev(4, 0), rev(3, 60_000)];
    const olderPage = [rev(2, 120_000), rev(1, 5_000_000)];
    const merged = appendRevisions(firstPage, olderPage);
    expect(sizes(firstPage)).toEqual([2]);
    expect(groupRevisionBursts(merged).map((b) => b.revisions.map((r) => r.version))).toEqual([
      [4, 3, 2],
      [1]
    ]);
    expect(groupRevisionBursts(merged)[0].key).toBe(groupRevisionBursts(firstPage)[0].key);
  });
});

describe('appendRevisions', () => {
  it('drops a revision already loaded', () => {
    const merged = appendRevisions([rev(3, 0), rev(2, 1)], [rev(2, 1), rev(1, 2)]);
    expect(merged.map((r) => r.version)).toEqual([3, 2, 1]);
  });
});
