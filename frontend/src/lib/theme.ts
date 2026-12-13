export type ThemePreference = 'light' | 'dark' | 'system';

export const THEME_STORAGE_KEY = 'chitragupta-theme';

export const THEME_OPTIONS: ReadonlyArray<{ value: ThemePreference; label: string }> = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' }
];

export function parseThemePreference(raw: string | null | undefined): ThemePreference {
  if (raw === 'light' || raw === 'dark' || raw === 'system') {
    return raw;
  }
  return 'system';
}

export function readThemePreference(
  storage: Pick<Storage, 'getItem'> | null = typeof window !== 'undefined'
    ? window.localStorage
    : null
): ThemePreference {
  if (!storage) {
    return 'system';
  }
  try {
    return parseThemePreference(storage.getItem(THEME_STORAGE_KEY));
  } catch {
    return 'system';
  }
}

export function writeThemePreference(
  pref: ThemePreference,
  storage: Pick<Storage, 'setItem'> | null = typeof window !== 'undefined'
    ? window.localStorage
    : null
): void {
  if (!storage) {
    return;
  }
  try {
    storage.setItem(THEME_STORAGE_KEY, pref);
  } catch {
    // Ignore storage write failures (e.g., restricted private browsing modes).
  }
}

export function applyThemePreference(
  pref: ThemePreference,
  root: Pick<HTMLElement, 'setAttribute' | 'removeAttribute'> | null = typeof document !==
  'undefined'
    ? document.documentElement
    : null
): void {
  if (!root) {
    return;
  }
  if (pref === 'system') {
    root.removeAttribute('data-theme');
  } else {
    root.setAttribute('data-theme', pref);
  }
}
