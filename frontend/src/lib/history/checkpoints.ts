import type { RevisionSummary } from '#lib/api/client.ts';

export type Checkpoint = RevisionSummary['checkpoints'][number];

// SQLite orders text by UTF-8 bytes, which is code point order; a plain `<` compares UTF-16 units and
// disagrees for supplementary characters.
function compareCodePoints(a: string, b: string): number {
  const left = Array.from(a);
  const right = Array.from(b);
  for (let i = 0; i < Math.min(left.length, right.length); i++) {
    const diff = left[i].codePointAt(0)! - right[i].codePointAt(0)!;
    if (diff !== 0) return diff;
  }
  return left.length - right.length;
}

// The API order: created_at ascending (fixed-width RFC 3339, so text order is time order), then name.
export function compareCheckpoints(a: Checkpoint, b: Checkpoint): number {
  return a.created_at < b.created_at
    ? -1
    : a.created_at > b.created_at
      ? 1
      : compareCodePoints(a.name, b.name);
}

// Union by name, so a checkpoint reported by both a list response and a local write appears once
// whichever finished first. The first list wins a name clash, so put the server's answer first.
export function mergeCheckpoints(...lists: Checkpoint[][]): Checkpoint[] {
  const byName = new Map<string, Checkpoint>();
  for (const list of lists) for (const c of list) if (!byName.has(c.name)) byName.set(c.name, c);
  return [...byName.values()].sort(compareCheckpoints);
}

// Re-applies checkpoints this view wrote to rows from a list response that may predate the write.
export function applyKnownCheckpoints<T extends { id: string; checkpoints: Checkpoint[] }>(
  revisions: T[],
  known: Record<string, Checkpoint[]>
): T[] {
  return revisions.map((r) =>
    known[r.id] ? { ...r, checkpoints: mergeCheckpoints(r.checkpoints, known[r.id]) } : r
  );
}
