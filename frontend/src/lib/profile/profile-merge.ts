// Applies a write the server already confirmed to the profile on screen. Used only when the
// refresh after that write fails, so the page never shows a saved entry or section as missing
// (inviting a duplicate) or a deleted one as present.
import type { ProfileData, ProfileEntry, ProfileSection } from '#lib/api/client.ts';

export function withSavedEntry(
  profile: ProfileData,
  sectionId: string,
  saved: ProfileEntry
): ProfileData {
  return {
    ...profile,
    sections: profile.sections.map((section) => {
      if (section.id !== sectionId) return section;
      const exists = section.entries.some((e) => e.id === saved.id);
      return {
        ...section,
        entries: exists
          ? section.entries.map((e) => (e.id === saved.id ? saved : e))
          : [...section.entries, saved]
      };
    })
  };
}

export function withoutEntry(profile: ProfileData, entryId: string): ProfileData {
  return {
    ...profile,
    sections: profile.sections.map((section) => ({
      ...section,
      entries: section.entries.filter((e) => e.id !== entryId)
    }))
  };
}

export function withSavedSection(profile: ProfileData, saved: ProfileSection): ProfileData {
  const exists = profile.sections.some((s) => s.id === saved.id);
  return {
    ...profile,
    sections: exists
      ? profile.sections.map((s) => (s.id === saved.id ? saved : s))
      : [...profile.sections, saved]
  };
}

export function withoutSection(profile: ProfileData, sectionId: string): ProfileData {
  return { ...profile, sections: profile.sections.filter((s) => s.id !== sectionId) };
}

type Position = { id: string; sort_order: number; version: number };

// `positions` is the whole scope in its new order, as a reorder route answers.
function inOrder<T extends Position>(rows: T[], positions: Position[]): T[] {
  return positions.flatMap((position) => {
    const row = rows.find((r) => r.id === position.id);
    return row ? [{ ...row, ...position }] : [];
  });
}

export function withSectionOrder(profile: ProfileData, positions: Position[]): ProfileData {
  return { ...profile, sections: inOrder(profile.sections, positions) };
}

export function withEntryOrder(
  profile: ProfileData,
  sectionId: string,
  positions: Position[]
): ProfileData {
  return {
    ...profile,
    sections: profile.sections.map((section) =>
      section.id === sectionId
        ? { ...section, entries: inOrder(section.entries, positions) }
        : section
    )
  };
}
