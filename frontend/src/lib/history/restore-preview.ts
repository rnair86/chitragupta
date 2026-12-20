import type { ProfileSnapshot, RestoreRequest } from '#lib/api/client.ts';
import { canonical, entryFields, entryLabel, normalizeSnapshot, type FieldChange } from './diff.ts';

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

// Target sections that come back, and those whose title, order or visibility the restore writes.
function sectionChanges(targetSections: Section[], currentSections: Map<string, Section>) {
  const restoredSections: PreviewSection[] = [];
  const changedSections: PreviewSection[] = [];
  for (const want of targetSections) {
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
  return { restoredSections, changedSections };
}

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

  const { restoredSections, changedSections } = sectionChanges(target.sections, currentSections);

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

// --- restore_and_merge ---
// Mirrors backend buildMergePlan, computeAssignedSortOrders and resolveEntryRestore (rest-routes
// 8.4). Choices the snapshots no longer allow are dropped rather than sent, so a preview rebuilt
// after a stale 409 keeps every choice that still applies and the server never sees one it refuses.

export type Keep = 'restored' | 'current';
export type Pair = { restored: string; current: string };

export type MergeChoices = {
  sectionPairs: Pair[];
  entryPairs: Pair[];
  keep: string[];
  resolutions: Record<string, Keep>;
};

export const emptyMergeChoices = (): MergeChoices => ({
  sectionPairs: [],
  entryPairs: [],
  keep: [],
  resolutions: {}
});

// A newer live section that could be paired with a restored section of the same entry type.
export type SectionPairChoice = {
  section: PreviewSection;
  options: PreviewSection[];
  pairedWith: string | null;
};

export type NewerEntryAction =
  { kind: 'remove' } | { kind: 'keep' } | { kind: 'pair'; restored: string };

// A newer live entry in a restored or paired section: it can be removed, kept or paired.
export type NewerEntryChoice = {
  id: string;
  label: string;
  sectionTitle: string;
  pairOptions: PreviewEntry[];
  action: NewerEntryAction;
};

export type MergeConflict = {
  // The entry that stays live: the same ID, or the current side of a manual pair.
  entryId: string;
  kind: 'same' | 'paired';
  label: string;
  restoredLabel: string;
  currentLabel: string;
  fields: FieldChange[];
  choice: Keep | null;
};

export type PairedEntry = PreviewEntry & { restoredLabel: string; choice: Keep | null };
export type MergeHiddenSection = HiddenSection & { pairedWith: string | null };
export type FinalOrderSection = PreviewSection & {
  entries: { id: string; label: string; source: 'restored' | 'paired' | 'kept' }[];
};

export type RestoreAndMergePreview = {
  choices: MergeChoices;
  sectionChoices: SectionPairChoice[];
  entryChoices: NewerEntryChoice[];
  conflicts: MergeConflict[];
  unresolvedConflictCount: number;
  basicsChange: boolean;
  changedEntries: PreviewEntry[];
  removedEntries: PreviewEntry[];
  restoredEntries: PreviewEntry[];
  pairedEntries: PairedEntry[];
  keptEntries: PreviewEntry[];
  restoredSections: PreviewSection[];
  changedSections: PreviewSection[];
  hiddenSections: MergeHiddenSection[];
  // Restored sections that take paired or kept entries, in their final order.
  finalOrder: FinalOrderSection[];
  isNoOp: boolean;
};

const byOrderThenId = (a: Entry, b: Entry) =>
  a.sort_order - b.sort_order || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);

export function buildRestoreAndMergePreview(
  targetRaw: ProfileSnapshot,
  currentRaw: ProfileSnapshot,
  wanted: MergeChoices
): RestoreAndMergePreview {
  const target = normalizeSnapshot(targetRaw);
  const current = normalizeSnapshot(currentRaw);
  const targetSections = new Map(target.sections.map((s) => [s.id, s]));
  const currentSections = new Map(current.sections.map((s) => [s.id, s]));
  const targetEntries = placeEntries(target.sections);
  const currentEntries = placeEntries(current.sections);
  const newerSections = current.sections.filter((s) => !targetSections.has(s.id));

  // Section pairs: a target section with a newer live section of the same entry type, one-to-one.
  const pairedSection = new Map<string, string>(); // current section -> restored section
  const restoredSectionTaken = new Set<string>();
  for (const p of wanted.sectionPairs) {
    const want = targetSections.get(p.restored);
    const have = currentSections.get(p.current);
    if (!want || !have || targetSections.has(p.current)) continue;
    if (want.entry_type !== have.entry_type) continue;
    if (restoredSectionTaken.has(p.restored) || pairedSection.has(p.current)) continue;
    pairedSection.set(p.current, p.restored);
    restoredSectionTaken.add(p.restored);
  }
  // Where a newer entry's section lands, if anywhere: its own section or the one it is paired to.
  const landing = (sectionId: string) =>
    targetSections.has(sectionId) ? sectionId : pairedSection.get(sectionId);

  // Entry pairs: a target entry that is not live with a newer live entry in the same section or
  // a paired one, one-to-one.
  const pairedCurrent = new Map<string, string>(); // current entry -> restored entry
  const pairedRestored = new Map<string, string>(); // restored entry -> current entry
  for (const p of wanted.entryPairs) {
    const want = targetEntries.get(p.restored);
    const have = currentEntries.get(p.current);
    if (!want || !have || currentEntries.has(p.restored) || targetEntries.has(p.current)) continue;
    if (pairedRestored.has(p.restored) || pairedCurrent.has(p.current)) continue;
    if (want.section.entry_type !== have.section.entry_type) continue;
    if (landing(have.section.id) !== want.section.id) continue;
    pairedCurrent.set(p.current, p.restored);
    pairedRestored.set(p.restored, p.current);
  }

  const kept = new Set<string>();
  for (const id of wanted.keep) {
    const have = currentEntries.get(id);
    if (!have || targetEntries.has(id) || pairedCurrent.has(id)) continue;
    if (landing(have.section.id) === undefined) continue;
    kept.add(id);
  }

  // Required conflicts: same-ID live entries whose content differs, and every manual pair.
  const required: { entryId: string; restoredId: string; kind: 'same' | 'paired' }[] = [];
  for (const [id, want] of targetEntries) {
    const have = currentEntries.get(id);
    if (have && content(have.entry) !== content(want.entry)) {
      required.push({ entryId: id, restoredId: id, kind: 'same' });
    }
  }
  for (const [currentId, restoredId] of pairedCurrent) {
    required.push({ entryId: currentId, restoredId, kind: 'paired' });
  }
  const resolutions: Record<string, Keep> = {};
  for (const r of required) {
    const keep = wanted.resolutions[r.entryId];
    if (keep === 'restored' || keep === 'current') resolutions[r.entryId] = keep;
  }

  const choices: MergeChoices = {
    sectionPairs: [...pairedSection].map(([cur, res]) => ({ restored: res, current: cur })),
    entryPairs: [...pairedCurrent].map(([cur, res]) => ({ restored: res, current: cur })),
    keep: [...kept],
    resolutions
  };

  const conflicts: MergeConflict[] = required.map((r) => {
    const want = targetEntries.get(r.restoredId) as Placed;
    const have = currentEntries.get(r.entryId) as Placed;
    return {
      entryId: r.entryId,
      kind: r.kind,
      label: describe(want).label,
      restoredLabel: entryLabel(want.entry),
      currentLabel: entryLabel(have.entry),
      fields: entryFields(want.entry, have.entry),
      choice: resolutions[r.entryId] ?? null
    };
  });

  // Final sort orders, as computeAssignedSortOrders assigns them.
  const keptBySection = new Map<string, Entry[]>();
  for (const id of kept) {
    const have = currentEntries.get(id) as Placed;
    const dest = landing(have.section.id) as string;
    keptBySection.set(dest, [...(keptBySection.get(dest) ?? []), have.entry]);
  }
  const finalSort = new Map<string, number>();
  const finalOrder: FinalOrderSection[] = [];
  for (const sec of target.sections) {
    const keptHere = (keptBySection.get(sec.id) ?? []).sort(byOrderThenId);
    const restored = [...sec.entries].sort(byOrderThenId);
    const survivor = (e: Entry) => pairedRestored.get(e.id) ?? e.id;
    if (keptHere.length === 0) {
      for (const e of sec.entries) finalSort.set(survivor(e), e.sort_order);
    } else {
      restored.forEach((e, i) => finalSort.set(survivor(e), i));
      keptHere.forEach((e, i) => finalSort.set(e.id, restored.length + i));
    }
    if (keptHere.length === 0 && !restored.some((e) => pairedRestored.has(e.id))) continue;
    finalOrder.push({
      id: sec.id,
      title: sec.title,
      entries: [
        ...restored.map((e) => {
          const currentId = pairedRestored.get(e.id);
          // The surviving row shows the side its conflict chose: a pair or a same-ID entry.
          const have = currentEntries.get(currentId ?? e.id);
          const shown = have && resolutions[have.entry.id] === 'current' ? have.entry : e;
          return {
            id: survivor(e),
            label: entryLabel(shown),
            source: currentId ? ('paired' as const) : ('restored' as const)
          };
        }),
        ...keptHere.map((e) => ({ id: e.id, label: entryLabel(e), source: 'kept' as const }))
      ]
    });
  }

  // Row changes, decided the way resolveEntryRestore decides them.
  const changedEntries: PreviewEntry[] = [];
  const restoredEntries: PreviewEntry[] = [];
  const pairedEntries: PairedEntry[] = [];
  let rowChanges = 0;
  const differs = (have: Placed, sectionId: string, sort: number, wantContent: string) =>
    have.section.id !== sectionId ||
    have.entry.sort_order !== sort ||
    content(have.entry) !== wantContent;
  for (const [id, want] of targetEntries) {
    const currentId = pairedRestored.get(id);
    const sort = finalSort.get(currentId ?? id) as number;
    if (currentId) {
      const have = currentEntries.get(currentId) as Placed;
      const choice = resolutions[currentId] ?? null;
      const wantContent = content(choice === 'current' ? have.entry : want.entry);
      if (differs(have, want.section.id, sort, wantContent)) rowChanges++;
      pairedEntries.push({
        id: currentId,
        label: `${want.section.title}: ${entryLabel(have.entry)}`,
        restoredLabel: entryLabel(want.entry),
        choice
      });
      continue;
    }
    const have = currentEntries.get(id);
    if (!have) {
      restoredEntries.push(describe(want));
      rowChanges++;
      continue;
    }
    const keepCurrent = resolutions[id] === 'current';
    const wantContent = content(keepCurrent ? have.entry : want.entry);
    if (differs(have, want.section.id, sort, wantContent)) {
      // Named by the content it ends up with, in the section it moves to.
      changedEntries.push(describe(keepCurrent ? { ...want, entry: have.entry } : want));
      rowChanges++;
    }
  }
  const keptEntries: PreviewEntry[] = [];
  const removedEntries: PreviewEntry[] = [];
  for (const [id, have] of currentEntries) {
    if (targetEntries.has(id) || pairedCurrent.has(id)) continue;
    if (kept.has(id)) {
      const dest = landing(have.section.id) as string;
      keptEntries.push({
        id,
        label: `${(targetSections.get(dest) as Section).title}: ${entryLabel(have.entry)}`
      });
      if (have.section.id !== dest || have.entry.sort_order !== finalSort.get(id)) rowChanges++;
    } else {
      removedEntries.push(describe(have));
      rowChanges++;
    }
  }

  const { restoredSections, changedSections } = sectionChanges(target.sections, currentSections);

  const hiddenSections: MergeHiddenSection[] = [];
  for (const have of newerSections) {
    if (have.is_hidden && have.entries.length === 0) continue;
    const restoredId = pairedSection.get(have.id);
    hiddenSections.push({
      id: have.id,
      title: have.title,
      removedEntryCount: have.entries.filter(
        (e) => !targetEntries.has(e.id) && !kept.has(e.id) && !pairedCurrent.has(e.id)
      ).length,
      alreadyHidden: have.is_hidden,
      pairedWith: restoredId ? (targetSections.get(restoredId) as Section).title : null
    });
  }

  const sectionChoices: SectionPairChoice[] = [];
  for (const have of newerSections) {
    const options = target.sections
      .filter(
        (t) =>
          t.entry_type === have.entry_type &&
          (!restoredSectionTaken.has(t.id) || pairedSection.get(have.id) === t.id)
      )
      .map((t) => ({ id: t.id, title: t.title }));
    if (options.length === 0) continue;
    sectionChoices.push({
      section: { id: have.id, title: have.title },
      options,
      pairedWith: pairedSection.get(have.id) ?? null
    });
  }

  const entryChoices: NewerEntryChoice[] = [];
  for (const [id, have] of currentEntries) {
    if (targetEntries.has(id)) continue;
    const dest = landing(have.section.id);
    if (dest === undefined) continue;
    const destSection = targetSections.get(dest) as Section;
    const pairOptions = destSection.entries
      .filter(
        (e) =>
          !currentEntries.has(e.id) &&
          destSection.entry_type === have.section.entry_type &&
          (!pairedRestored.has(e.id) || pairedRestored.get(e.id) === id)
      )
      .map((e) => ({ id: e.id, label: entryLabel(e) }));
    const restoredId = pairedCurrent.get(id);
    entryChoices.push({
      id,
      label: entryLabel(have.entry),
      sectionTitle: have.section.title,
      pairOptions,
      action: restoredId
        ? { kind: 'pair', restored: restoredId }
        : kept.has(id)
          ? { kind: 'keep' }
          : { kind: 'remove' }
    });
  }

  const unresolvedConflictCount = conflicts.filter((c) => c.choice === null).length;
  const basicsChange = canonical(target.basics) !== canonical(current.basics);
  const sectionRowChanges =
    restoredSections.length + changedSections.length + hiddenSections.length;
  return {
    choices,
    sectionChoices,
    entryChoices,
    conflicts,
    unresolvedConflictCount,
    basicsChange,
    changedEntries,
    removedEntries,
    restoredEntries,
    pairedEntries,
    keptEntries,
    restoredSections,
    changedSections,
    hiddenSections,
    finalOrder,
    // An open conflict keeps Confirm visible and blocked, even if either answer would change nothing.
    isNoOp:
      unresolvedConflictCount === 0 && !basicsChange && sectionRowChanges === 0 && rowChanges === 0
  };
}

// The exact restore_and_merge request for a preview's (already validated) choices.
export function mergeRequestBody(
  currentRevisionId: string,
  preview: RestoreAndMergePreview
): RestoreRequest {
  const { choices } = preview;
  return {
    current_revision_id: currentRevisionId,
    mode: 'restore_and_merge',
    merge: {
      section_pairs: choices.sectionPairs.map((p) => ({
        restored_section_id: p.restored,
        current_section_id: p.current
      })),
      entry_pairs: choices.entryPairs.map((p) => ({
        restored_entry_id: p.restored,
        current_entry_id: p.current
      })),
      conflict_resolutions: preview.conflicts.flatMap((c) =>
        c.choice ? [{ entry_id: c.entryId, keep: c.choice }] : []
      ),
      keep_current_entry_ids: choices.keep
    }
  };
}

// Applies one newer-entry action to a set of choices, replacing whatever that entry had before.
export function withEntryAction(
  choices: MergeChoices,
  entryId: string,
  action: NewerEntryAction
): MergeChoices {
  const entryPairs = choices.entryPairs.filter((p) => p.current !== entryId);
  const keep = choices.keep.filter((id) => id !== entryId);
  if (action.kind === 'pair') entryPairs.push({ restored: action.restored, current: entryId });
  if (action.kind === 'keep') keep.push(entryId);
  // A new action starts a new conflict, so an earlier choice for this entry no longer applies.
  const resolutions = { ...choices.resolutions };
  delete resolutions[entryId];
  return { ...choices, entryPairs, keep, resolutions };
}

// Pairs a newer section with a restored one, or unpairs it when restored is null.
export function withSectionPair(
  choices: MergeChoices,
  currentSectionId: string,
  restored: string | null
): MergeChoices {
  const sectionPairs = choices.sectionPairs.filter((p) => p.current !== currentSectionId);
  if (restored) sectionPairs.push({ restored, current: currentSectionId });
  return { ...choices, sectionPairs };
}

export function withResolution(choices: MergeChoices, entryId: string, keep: Keep): MergeChoices {
  return { ...choices, resolutions: { ...choices.resolutions, [entryId]: keep } };
}
