import type { RevisionSummary } from '#lib/api/client.ts';

// A gap of exactly this long starts a new burst.
export const BURST_GAP_MS = 10 * 60 * 1000;

export interface RevisionBurst {
  // The newest revision's id; it stays the same when Load older appends more of the burst.
  key: string;
  createdBy: RevisionSummary['created_by'];
  apiTokenId: string | null;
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
        apiTokenId: revision.api_token_id,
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
