// How an entry's data reads on screen, shared by the profile and saved documents.
type EntryData = Record<string, unknown>;

export function entryHeading(data: EntryData): string {
  for (const key of ['position', 'name', 'institution', 'title', 'organization', 'language']) {
    const value = data[key];
    if (typeof value === 'string' && value.trim()) {
      return value;
    }
  }
  return 'Untitled entry';
}

export function entrySubtitle(data: EntryData): string {
  const parts: string[] = [];
  const heading = entryHeading(data);
  for (const key of ['name', 'area', 'issuer', 'awarder', 'publisher', 'fluency', 'subtitle']) {
    const value = data[key];
    if (typeof value === 'string' && value.trim() && value !== heading) {
      parts.push(value);
      break;
    }
  }
  return parts.join(' · ');
}

export function entrySummary(data: EntryData): string {
  for (const key of ['summary', 'description']) {
    const value = data[key];
    if (typeof value === 'string' && value.trim()) {
      return value;
    }
  }
  return '';
}

export function entryTags(data: EntryData): string[] {
  for (const key of ['keywords', 'courses']) {
    const value = data[key];
    if (Array.isArray(value)) {
      return value.filter((item): item is string => typeof item === 'string' && item.trim() !== '');
    }
  }
  return [];
}

export function entryHighlights(data: EntryData): { id: string; text: string }[] {
  const value = data.highlights;
  if (!Array.isArray(value)) return [];
  const out: { id: string; text: string }[] = [];
  for (const item of value) {
    if (item && typeof item === 'object') {
      const rec = item as Record<string, unknown>;
      if (typeof rec.text === 'string' && rec.text.trim()) {
        out.push({ id: typeof rec.id === 'string' ? rec.id : '', text: rec.text });
      }
    }
  }
  return out;
}

export function entryLevel(data: EntryData): string {
  const { level } = data;
  return typeof level === 'string' && level.trim() ? level : '';
}

// Display order only, the same partition the resume templates apply. Stored order is unchanged.
export function featuredFirst<T extends { is_featured: boolean }>(entries: T[]): T[] {
  return [
    ...entries.filter((entry) => entry.is_featured),
    ...entries.filter((entry) => !entry.is_featured)
  ];
}
