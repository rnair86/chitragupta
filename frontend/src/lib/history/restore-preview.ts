import type { ProfileSnapshot } from '#lib/api/client.ts';
import { canonical, entryLabel, normalizeSnapshot } from './diff.ts';

// What a restore_only restore will do, worked out on the client because the server has no dry
// run. It follows backend applyRestore (rest-routes 8.4): the same canonical equality as diff.ts,
// and only the columns restore_only writes (a section's title, order and visibility; an entry's
// content, section and order). The scenarios in restore-preview.test.ts mirror the backend tests.

type Section = ProfileSnapshot['sections'][number];
type Entry = Section['entries'][number];

export type PreviewEntry = { id: string; label: string };
export type PreviewSection = { id: string; title: string };
export type HiddenSection = PreviewSection & { removedEntryCount: number; alreadyHidden: boolean };

export type RestoreOnlyPreview = {
  basicsChange: boolean;
  // Live now and in the target, but different.
  changedEntries: PreviewEntry[];
  // Live now, not in the target: soft-deleted by the restore.
  removedEntries: PreviewEntry[];
  // In the target, not live now: un-deleted by the restore.
  restoredEntries: PreviewEntry[];
  restoredSections: PreviewSection[];
  changedSections: PreviewSection[];
  // Newer sections: hidden, and their entries removed.
  hiddenSections: HiddenSection[];
  isNoOp: boolean;
};

type Placed = { entry: Entry; section: Section };

const placeEntries = (sections: Section[]): Map<string, Placed> =>
  new Map(sections.flatMap((s) => s.entries.map((e) => [e.id, { entry: e, section: s }] as const)));

const content = (e: Entry) =>
  canonical({ data: e.data, display_style: e.display_style, is_featured: e.is_featured });

const describe = ({ entry, section }: Placed): PreviewEntry => ({
  id: entry.id,
  label: `${section.title}: ${entryLabel(entry)}`
});

export function buildRestoreOnlyPreview(
  targetRaw: ProfileSnapshot,
  currentRaw: ProfileSnapshot
): RestoreOnlyPreview {
  const target = normalizeSnapshot(targetRaw);
  const current = normalizeSnapshot(currentRaw);
  const currentSections = new Map(current.sections.map((s) => [s.id, s]));
  const targetSections = new Map(target.sections.map((s) => [s.id, s]));
  const currentEntries = placeEntries(current.sections);
  const targetEntries = placeEntries(target.sections);

  const restoredSections: PreviewSection[] = [];
  const changedSections: PreviewSection[] = [];
  for (const want of target.sections) {
    const have = currentSections.get(want.id);
    if (!have) restoredSections.push({ id: want.id, title: want.title });
    else if (
      have.title !== want.title ||
      have.sort_order !== want.sort_order ||
      have.is_hidden !== want.is_hidden
    ) {
      changedSections.push({ id: want.id, title: want.title });
    }
  }

  const hiddenSections: HiddenSection[] = [];
  for (const have of current.sections) {
    if (targetSections.has(have.id)) continue;
    // Already hidden with nothing live in it: the restore leaves it alone.
    if (have.is_hidden && have.entries.length === 0) continue;
    hiddenSections.push({
      id: have.id,
      title: have.title,
      removedEntryCount: have.entries.length,
      alreadyHidden: have.is_hidden
    });
  }

  const changedEntries: PreviewEntry[] = [];
  const restoredEntries: PreviewEntry[] = [];
  for (const [id, want] of targetEntries) {
    const have = currentEntries.get(id);
    if (!have) restoredEntries.push(describe(want));
    else if (
      have.section.id !== want.section.id ||
      have.entry.sort_order !== want.entry.sort_order ||
      content(have.entry) !== content(want.entry)
    ) {
      changedEntries.push(describe(want));
    }
  }
  const removedEntries = [...currentEntries]
    .filter(([id]) => !targetEntries.has(id))
    .map(([, placed]) => describe(placed));

  const basicsChange = canonical(target.basics) !== canonical(current.basics);
  const isNoOp =
    !basicsChange &&
    [
      changedEntries,
      removedEntries,
      restoredEntries,
      restoredSections,
      changedSections,
      hiddenSections
    ].every((list) => list.length === 0);

  return {
    basicsChange,
    changedEntries,
    removedEntries,
    restoredEntries,
    restoredSections,
    changedSections,
    hiddenSections,
    isNoOp
  };
}
