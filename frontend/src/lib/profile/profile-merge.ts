// Applies a write the server already confirmed to the profile on screen. Used only when the
// refresh after that write fails, so the page never shows a saved entry as missing (inviting a
// duplicate) or a deleted one as present.
import type { ProfileData, ProfileEntry } from '#lib/api/client.ts';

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
