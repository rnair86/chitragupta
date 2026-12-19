import type { RevisionSummary } from '#lib/api/client.ts';

// A gap of exactly this long starts a new burst.
const BURST_GAP_MS = 10 * 60 * 1000;

export interface RevisionBurst {
  // The newest revision's id; it stays the same when Load older appends more of the burst.
  key: string;
  createdBy: RevisionSummary['created_by'];
  // Display only; two tokens may share a name, so it never decides grouping.
  tokenName: string | null;
  // Newest first.
  revisions: RevisionSummary[];
}

function sameActor(a: RevisionSummary, b: RevisionSummary): boolean {
  if (a.created_by !== b.created_by) return false;
  return a.created_by !== 'agent' || a.api_token_id === b.api_token_id;
}

// Revisions must be newest first (descending version). Pass every loaded page at once so a burst
// that straddles a page boundary stays one group.
export function groupRevisionBursts(revisions: readonly RevisionSummary[]): RevisionBurst[] {
  const bursts: RevisionBurst[] = [];
  let previous: RevisionSummary | undefined;
  for (const revision of revisions) {
    const current = bursts.at(-1);
    const gap = previous
      ? Date.parse(previous.created_at) - Date.parse(revision.created_at)
      : Number.POSITIVE_INFINITY;
    if (current && previous && sameActor(previous, revision) && gap < BURST_GAP_MS) {
      current.revisions.push(revision);
    } else {
      bursts.push({
        key: revision.id,
        createdBy: revision.created_by,
        tokenName: revision.token_name,
        revisions: [revision]
      });
    }
    previous = revision;
  }
  return bursts;
}

// Appends an older page without repeating a revision a concurrent save shifted across the boundary.
export function appendRevisions(
  loaded: readonly RevisionSummary[],
  page: readonly RevisionSummary[]
): RevisionSummary[] {
  const seen = new Set(loaded.map((r) => r.id));
  return [...loaded, ...page.filter((r) => !seen.has(r.id))];
}

export interface Timeline {
  revisions: RevisionSummary[];
  nextBeforeVersion: number | null;
}

// Folds a freshly fetched first page into the timeline already held. Revisions never change, so
// older rows stay valid only when the new page overlaps or directly touches what is held;
// otherwise a gap of unseen versions could hide between them and the held rows are dropped.
export function mergeFirstPage(held: Timeline, page: Timeline): Timeline {
  const heldTop = held.revisions[0]?.version;
  const pageLow = page.revisions.at(-1)?.version;
  if (page.nextBeforeVersion === null || heldTop === undefined || pageLow === undefined) {
    return page;
  }
  if (pageLow > heldTop + 1) return page;
  const older = held.revisions.filter((r) => r.version < pageLow);
  if (older.length === 0) return page;
  return { revisions: [...page.revisions, ...older], nextBeforeVersion: held.nextBeforeVersion };
}
