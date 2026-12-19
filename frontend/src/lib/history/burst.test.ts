import { describe, expect, it } from 'vitest';
import type { RevisionSummary } from '#lib/api/client.ts';
import { appendRevisions, groupRevisionBursts, mergeFirstPage } from './burst.ts';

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
    expect(bursts[0]).toMatchObject({ createdBy: 'agent', key: 'rev-3' });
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

describe('mergeFirstPage', () => {
  const tl = (versions: number[], next: number | null) => ({
    revisions: versions.map((v) => rev(v, v * 1000)),
    nextBeforeVersion: next
  });
  const versions = (t: ReturnType<typeof tl>) => t.revisions.map((r) => r.version);

  it('keeps older held pages beneath a fresh first page that overlaps them', () => {
    const merged = mergeFirstPage(tl([6, 5, 4, 3, 2, 1], null), tl([8, 7, 6, 5, 4], 4));
    expect(versions(merged)).toEqual([8, 7, 6, 5, 4, 3, 2, 1]);
    expect(merged.nextBeforeVersion).toBeNull();
  });

  it('keeps the held cursor when older pages were loaded', () => {
    const merged = mergeFirstPage(tl([5, 4, 3, 2], 2), tl([6, 5, 4], 4));
    expect(versions(merged)).toEqual([6, 5, 4, 3, 2]);
    expect(merged.nextBeforeVersion).toBe(2);
  });

  it('merges a page that directly touches the held range', () => {
    const merged = mergeFirstPage(tl([30, 29, 28], 28), tl([55, 54, 53, 31], 31));
    expect(versions(merged)).toEqual([55, 54, 53, 31, 30, 29, 28]);
    expect(merged.nextBeforeVersion).toBe(28);
  });

  it('drops held rows when a gap of unseen versions could sit between', () => {
    const merged = mergeFirstPage(tl([5, 4, 3], 3), tl([30, 29, 28], 28));
    expect(versions(merged)).toEqual([30, 29, 28]);
    expect(merged.nextBeforeVersion).toBe(28);
  });

  it('uses the page alone when it reaches the end or nothing was held', () => {
    expect(versions(mergeFirstPage(tl([3, 2, 1], null), tl([4, 3, 2, 1], null)))).toEqual([
      4, 3, 2, 1
    ]);
    expect(mergeFirstPage(tl([], null), tl([2, 1], null)).revisions).toHaveLength(2);
  });
});
