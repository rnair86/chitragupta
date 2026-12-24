// Builds the requests for the two reorder routes (rest-routes.md 9.4) and reads their refusals.
import {
  MEMBER_CONFLICT_NOTICE,
  isMemberConflict,
  isPasswordChangeGate,
  type ApiError
} from '#lib/api/client.ts';

export type ReorderRow = { id: string; sort_order: number; version: number };

export type Direction = 'up' | 'down';

export type ReorderRequest = {
  order: string[];
  moved: { id: string; expected_version: number }[];
};

// The row a move trades places with, as listed on screen. A row never crosses into another group,
// because the screen would sort it straight back.
export function moveNeighbour<T extends { id: string }>(
  shown: T[],
  id: string,
  direction: Direction,
  group: (row: T) => unknown = () => null
): T | undefined {
  const index = shown.findIndex((row) => row.id === id);
  if (index < 0) return undefined;
  const other = shown[index + (direction === 'up' ? -1 : 1)];
  return other && group(other) === group(shown[index]) ? other : undefined;
}

// `rows` is the server's current order (sort_order, then id). The server refuses the whole request
// unless `moved` lists every row that changes place or is renumbered, including one that stays put
// after a gap or in a tie.
export function swapRequest(rows: ReorderRow[], first: string, second: string): ReorderRequest {
  const next = rows.map((row) => {
    if (row.id === first) return rows.find((r) => r.id === second)!;
    if (row.id === second) return rows.find((r) => r.id === first)!;
    return row;
  });
  return {
    order: next.map((row) => row.id),
    moved: next
      .filter((row, position) => rows[position] !== row || row.sort_order !== position)
      .map((row) => ({ id: row.id, expected_version: row.version }))
  };
}

export type ReorderProblem = { kind: 'gate' | 'member' | 'stale' | 'failed'; message: string };

export const REORDER_STALE_NOTICE =
  'Your profile changed elsewhere, so nothing moved. Reload to continue.';
export const REORDER_UNREACHABLE_NOTICE = 'Could not reach the server. Try again.';

// Null means the new order was saved. A 404 is a row deleted elsewhere, so it is stale too.
export function reorderProblem(status: number, error: ApiError | undefined): ReorderProblem | null {
  if (status === 200) return null;
  if (isPasswordChangeGate(status, error)) return { kind: 'gate', message: '' };
  if (isMemberConflict(status, error)) return { kind: 'member', message: MEMBER_CONFLICT_NOTICE };
  if (status === 404 || status === 409) return { kind: 'stale', message: REORDER_STALE_NOTICE };
  return {
    kind: 'failed',
    message:
      status === 401
        ? 'Your session ended. Sign in again in another tab, then try again.'
        : `Could not save the new order (HTTP ${status}). Try again.`
  };
}
