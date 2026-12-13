import { describe, expect, it } from 'vitest';
import {
  THEME_STORAGE_KEY,
  applyThemePreference,
  parseThemePreference,
  readThemePreference,
  writeThemePreference
} from './theme';

describe('theme preference helpers', () => {
  it('parses valid preferences and falls back to system', () => {
    expect(parseThemePreference('light')).toBe('light');
    expect(parseThemePreference('dark')).toBe('dark');
    expect(parseThemePreference('system')).toBe('system');
    expect(parseThemePreference('sepia')).toBe('system');
    expect(parseThemePreference(null)).toBe('system');
    expect(parseThemePreference(undefined)).toBe('system');
  });

  it('reads and writes preferences safely via storage', () => {
    const store = new Map<string, string>();
    const storage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => {
        store.set(key, value);
      }
    };

    expect(readThemePreference(storage)).toBe('system');
    writeThemePreference('dark', storage);
    expect(store.get(THEME_STORAGE_KEY)).toBe('dark');
    expect(readThemePreference(storage)).toBe('dark');
  });

  it('handles storage errors without throwing', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      }
    };
    expect(readThemePreference(broken)).toBe('system');
    expect(() => writeThemePreference('light', broken)).not.toThrow();
  });

  it('sets or removes data-theme on the document root', () => {
    const attrs = new Map<string, string>();
    const root = {
      setAttribute: (name: string, value: string) => {
        attrs.set(name, value);
      },
      removeAttribute: (name: string) => {
        attrs.delete(name);
      }
    };

    applyThemePreference('dark', root);
    expect(attrs.get('data-theme')).toBe('dark');

    applyThemePreference('light', root);
    expect(attrs.get('data-theme')).toBe('light');

    applyThemePreference('system', root);
    expect(attrs.has('data-theme')).toBe(false);
  });
});
