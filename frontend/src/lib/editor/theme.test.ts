import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import {
  BUILTIN_DEFAULT_THEME,
  clamp,
  draftTheme,
  fontOptions,
  hasOverrides,
  hexColor,
  mergeTheme,
  themeValue
} from './theme.ts';

const defaults = BUILTIN_DEFAULT_THEME;

describe('built-in default theme', () => {
  it('matches the theme the server ships', () => {
    const shipped = new URL(
      '../../../../backend/templates/resume-classic/theme.json',
      import.meta.url
    );
    expect(BUILTIN_DEFAULT_THEME).toEqual(JSON.parse(readFileSync(shipped, 'utf8')));
  });
});

describe('themeValue', () => {
  it('shows the override when set, else the template default', () => {
    const overrides = { page: { margins_mm: { top: 20 } }, layout: { company_grouping: false } };
    expect(themeValue(overrides, defaults, 'page.margins_mm.top')).toEqual({
      value: 20,
      overridden: true
    });
    expect(themeValue(overrides, defaults, 'page.margins_mm.left')).toEqual({
      value: 16,
      overridden: false
    });
    // An override equal to the default, or false, is still an override.
    expect(themeValue(overrides, defaults, 'layout.company_grouping')).toEqual({
      value: false,
      overridden: true
    });
  });
});

describe('mergeTheme', () => {
  it('replaces only what is overridden', () => {
    const merged = mergeTheme(defaults, {
      page: { margins_mm: { top: 20 } },
      colors: { accent: '#000000' }
    });
    expect(merged.page).toEqual({
      paper: 'us-letter',
      margins_mm: { top: 20, right: 16, bottom: 15, left: 16 }
    });
    expect(merged.colors).toEqual({ text: '#1a1a1a', accent: '#000000' });
    expect(mergeTheme(defaults, {})).toEqual(defaults);
    expect(hasOverrides({})).toBe(false);
    expect(hasOverrides({ fonts: { body: 'Lato' } })).toBe(true);
  });
});

describe('draftTheme', () => {
  const frozen = { frozen: true };

  it('keeps the frozen theme until the theme is edited, then merges', () => {
    const saved = { colors: { accent: '#000000' } };
    expect(draftTheme(saved, saved, defaults, frozen)).toBe(frozen);
    // Clearing every override is an edit too.
    expect(draftTheme({}, saved, defaults, frozen)).toEqual(defaults);
    expect(draftTheme({ page: { paper: 'a4' } }, saved, defaults, frozen)).toEqual(
      mergeTheme(defaults, { page: { paper: 'a4' } })
    );
  });
});

describe('fontOptions', () => {
  const fonts = [
    { family: 'Lato', source: 'bundled' },
    { family: 'Newsreader', source: 'custom' }
  ];

  it('labels custom fonts', () => {
    expect(fontOptions(fonts, 'Lato').map((o) => o.label)).toEqual(['Lato', 'Newsreader (custom)']);
  });

  it('keeps a removed font, flagged', () => {
    expect(fontOptions(fonts, 'Gone Sans')[0]).toEqual({
      family: 'Gone Sans',
      label: 'Gone Sans (unavailable)',
      unavailable: true
    });
  });

  it('flags nothing when the list could not be read', () => {
    expect(fontOptions(null, 'Lato')).toEqual([
      { family: 'Lato', label: 'Lato', unavailable: false }
    ]);
  });
});

describe('inputs', () => {
  it('holds a number to its range', () => {
    expect([clamp(2, 5, 40), clamp(12, 5, 40), clamp(99, 5, 40)]).toEqual([5, 12, 40]);
  });

  it('accepts six-digit colours only', () => {
    expect(hexColor(' #1E3A5F ')).toBe('#1e3a5f');
    expect(hexColor('1e3a5f')).toBe('#1e3a5f');
    expect(hexColor('#fff')).toBeNull();
    expect(hexColor('navy')).toBeNull();
  });
});
