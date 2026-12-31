// What the theme controls show and accept (template-data.v1.md section 3).
import type { PartialTheme, Theme, ThemeField, ThemeValues } from './draft-state.ts';

// A new resume has no saved revision to name its template default, so this repeats the built-in's
// theme.json. theme.test.ts fails if the two drift apart.
export const BUILTIN_DEFAULT_THEME: Theme = {
  theme_version: 1,
  page: { paper: 'us-letter', margins_mm: { top: 15, right: 16, bottom: 15, left: 16 } },
  fonts: { body: 'Source Sans 3', heading: 'Source Sans 3', size_pt: 10.5 },
  colors: { text: '#1a1a1a', accent: '#1f4e79' },
  layout: { company_grouping: false }
};

export type Font = { family: string; source: string };
export type FontOption = { family: string; label: string; unavailable: boolean };

function leaf(tree: object, field: ThemeField): unknown {
  return field
    .split('.')
    .reduce<unknown>((node, key) => (node as Record<string, unknown> | undefined)?.[key], tree);
}

export function themeValue<F extends ThemeField>(
  overrides: PartialTheme,
  defaults: Theme,
  field: F
): { value: ThemeValues[F]; overridden: boolean } {
  const own = leaf(overrides, field);
  return {
    value: (own ?? leaf(defaults, field)) as ThemeValues[F],
    overridden: own !== undefined
  };
}

export function hasOverrides(overrides: PartialTheme): boolean {
  return Object.keys(overrides).length > 0;
}

export function mergeTheme(defaults: Theme, overrides: PartialTheme): Theme {
  return {
    theme_version: 1,
    page: {
      ...defaults.page,
      ...overrides.page,
      margins_mm: { ...defaults.page.margins_mm, ...overrides.page?.margins_mm }
    },
    fonts: { ...defaults.fonts, ...overrides.fonts },
    colors: { ...defaults.colors, ...overrides.colors },
    layout: { ...defaults.layout, ...overrides.layout }
  };
}

// What a save of the draft would freeze, or `baseTheme` while the theme is untouched.
export function draftTheme(
  overrides: PartialTheme,
  savedOverrides: PartialTheme,
  defaults: Theme,
  baseTheme: unknown
): unknown {
  return JSON.stringify(overrides) === JSON.stringify(savedOverrides)
    ? baseTheme
    : mergeTheme(defaults, overrides);
}

// The family in use stays selectable when the server no longer has it, so the draft keeps it until
// the member picks another. With no list to check against, nothing is called unavailable.
export function fontOptions(fonts: Font[] | null, current: string): FontOption[] {
  const options = (fonts ?? []).map(({ family, source }) => ({
    family,
    label: source === 'custom' ? `${family} (custom)` : family,
    unavailable: false
  }));
  if (options.some((o) => o.family === current)) return options;
  const unavailable = fonts !== null;
  const label = unavailable ? `${current} (unavailable)` : current;
  return [{ family: current, label, unavailable }, ...options];
}

export function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

// The lowercase `#rrggbb` the server accepts, or null if the text is not a colour.
export function hexColor(text: string): string | null {
  const match = /^#?([0-9a-f]{6})$/i.exec(text.trim());
  return match ? `#${match[1].toLowerCase()}` : null;
}
