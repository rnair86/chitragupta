import { describe, expect, it } from 'vitest';
import {
  ALL_SCOPES,
  TOKEN_PRESETS,
  buildMcpConfigSnippet,
  formatTTLDuration,
  hasProfileWriteScope,
  normalizeSelectedScopes,
  scopesForPreset
} from './token-form.ts';

describe('token-form helpers', () => {
  it('maps presets to their canonical scope sets', () => {
    expect(scopesForPreset('read-only')).toEqual(['read']);
    expect(scopesForPreset('tailoring')).toEqual(['read', 'documents:write']);
    expect(scopesForPreset('profile-import')).toEqual(['read', 'profile:write']);
  });

  it('describes presets and scopes without announcing a future phase', () => {
    const copy = [
      ...TOKEN_PRESETS.map((preset) => preset.description),
      ...ALL_SCOPES.map((scope) => scope.hint)
    ];
    expect(copy.filter((text) => /phase/i.test(text))).toEqual([]);
  });

  it('normalizes selected scopes so write scopes imply read in canonical order', () => {
    expect(normalizeSelectedScopes(['documents:write'])).toEqual(['read', 'documents:write']);
    expect(normalizeSelectedScopes(['profile:write', 'documents:write'])).toEqual([
      'read',
      'documents:write',
      'profile:write'
    ]);
    expect(normalizeSelectedScopes([])).toEqual([]);
  });

  it('detects profile:write scope presence', () => {
    expect(hasProfileWriteScope(['read', 'profile:write'])).toBe(true);
    expect(hasProfileWriteScope(['read', 'documents:write'])).toBe(false);
  });

  it('builds a minimal MCP client JSON snippet with the instance /mcp URL and Bearer token', () => {
    const snippet = buildMcpConfigSnippet('http://chitragupta.test:8090/', 'cgt_example123');
    const parsed = JSON.parse(snippet) as {
      mcpServers: { chitragupta: { url: string; headers: { Authorization: string } } };
    };
    expect(parsed).toEqual({
      mcpServers: {
        chitragupta: {
          url: 'http://chitragupta.test:8090/mcp',
          headers: {
            Authorization: 'Bearer cgt_example123'
          }
        }
      }
    });
  });

  it('formats PROFILE_TOKEN_TTL durations in plain language', () => {
    expect(formatTTLDuration(86400)).toBe('24 hours');
    expect(formatTTLDuration(3600)).toBe('1 hour');
    expect(formatTTLDuration(5400)).toBe('1 hour 30 minutes');
    expect(formatTTLDuration(300)).toBe('5 minutes');
    expect(formatTTLDuration(45)).toBe('45 seconds');
  });
});
