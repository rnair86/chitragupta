export type TokenScope = 'read' | 'documents:write' | 'profile:write';
export type TokenPreset = 'read-only' | 'tailoring' | 'profile-import';

export interface TokenPresetOption {
  id: TokenPreset;
  label: string;
  description: string;
  scopes: readonly TokenScope[];
}

export const TOKEN_PRESETS: readonly TokenPresetOption[] = [
  {
    id: 'read-only',
    label: 'Read only',
    description: 'Read Master Profile and saved documents.',
    scopes: ['read']
  },
  {
    id: 'tailoring',
    label: 'Tailoring (Default)',
    description: 'Read profile and save tailored resumes and cover letters.',
    scopes: ['read', 'documents:write']
  },
  {
    id: 'profile-import',
    label: 'Profile import',
    description:
      'Read and update Master Profile entries. Agent profile editing arrives in Phase 9.',
    scopes: ['read', 'profile:write']
  }
];

export const ALL_SCOPES: readonly {
  value: TokenScope;
  label: string;
  hint: string;
}[] = [
  {
    value: 'read',
    label: 'read',
    hint: 'Read profile, search, and read or render documents.'
  },
  {
    value: 'documents:write',
    label: 'documents:write',
    hint: 'Save tailored resumes and cover letters (implies read).'
  },
  {
    value: 'profile:write',
    label: 'profile:write',
    hint: 'Edit Master Profile entries (implies read; always expires automatically; agent editing arrives in Phase 9).'
  }
];

export function scopesForPreset(preset: TokenPreset): TokenScope[] {
  const found = TOKEN_PRESETS.find((p) => p.id === preset);
  return found ? [...found.scopes] : ['read'];
}

export function normalizeSelectedScopes(selected: Iterable<TokenScope>): TokenScope[] {
  const set = new Set<TokenScope>(selected);
  if (set.has('documents:write') || set.has('profile:write')) {
    set.add('read');
  }
  const order: TokenScope[] = ['read', 'documents:write', 'profile:write'];
  return order.filter((scope) => set.has(scope));
}

export function hasProfileWriteScope(scopes: readonly string[]): boolean {
  return scopes.includes('profile:write');
}

export function buildMcpConfigSnippet(origin: string, plaintextToken: string): string {
  const base = origin.replace(/\/+$/, '');
  return JSON.stringify(
    {
      mcpServers: {
        chitragupta: {
          url: `${base}/mcp`,
          headers: {
            Authorization: `Bearer ${plaintextToken}`
          }
        }
      }
    },
    null,
    2
  );
}

export function formatTTLDuration(seconds: number): string {
  const safe = Math.max(1, Math.floor(seconds));
  const hours = Math.floor(safe / 3600);
  const minutes = Math.floor((safe % 3600) / 60);
  const secs = safe % 60;
  const parts: string[] = [];
  if (hours > 0) parts.push(`${hours} ${hours === 1 ? 'hour' : 'hours'}`);
  if (minutes > 0) parts.push(`${minutes} ${minutes === 1 ? 'minute' : 'minutes'}`);
  if (secs > 0 && hours === 0) parts.push(`${secs} ${secs === 1 ? 'second' : 'seconds'}`);
  return parts.join(' ');
}
