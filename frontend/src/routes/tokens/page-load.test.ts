import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiError, ListTokensData } from '#lib/api/client.ts';

let getImpl: () => unknown = () => undefined;
const get = () => getImpl();
const createApiClient = vi.fn<(...args: unknown[]) => unknown>(() => ({ GET: get }));
const memberId = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';

vi.mock('#lib/api/client.ts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api/client.ts')>()),
  createApiClient: (...args: unknown[]) => createApiClient(...args)
}));

const memberConflict: ApiError = {
  code: 'conflict',
  message: 'Active account mismatch',
  details: [{ field: 'member', message: 'The active account could not be confirmed' }]
};
const staleVersion: ApiError = {
  code: 'conflict',
  message: 'Version mismatch',
  details: [{ field: 'expected_version', message: 'stale' }]
};

const { load } = await import('./+page.ts');
type LoadEvent = Parameters<typeof load>[0];

const loadEvent = {
  fetch: vi.fn(),
  parent: vi.fn().mockResolvedValue({ user: { id: memberId } })
} as unknown as LoadEvent;

function reply(status: number, body: { data?: unknown; error?: ApiError }) {
  const result = { ...body, response: { status, ok: status >= 200 && status < 300 } };
  getImpl = () => Promise.resolve(result);
}

beforeEach(() => {
  getImpl = () => undefined;
  createApiClient.mockClear();
});

describe('/tokens page load', () => {
  it('returns active tokens and configured profile_token_ttl_seconds on 200', async () => {
    const body: ListTokensData = {
      tokens: [
        {
          id: '01960a3e-c000-7e00-8000-000000000501',
          name: 'Claude Code',
          scopes: ['read', 'documents:write'],
          expires_at: null,
          last_used_at: null,
          created_at: '2026-12-12T18:00:00Z'
        }
      ],
      profile_token_ttl_seconds: 43200
    };
    reply(200, { data: body });
    expect(await load(loadEvent)).toEqual({
      memberId,
      tokens: body.tokens,
      profileTokenTTLSeconds: 43200,
      error: null,
      memberConflict: false
    });
    expect(createApiClient).toHaveBeenCalledWith(loadEvent.fetch, memberId);
  });

  it('redirects to /change-password on the password change gate', async () => {
    reply(403, {
      error: {
        code: 'forbidden',
        message: 'Change your password to continue',
        details: [{ field: 'must_change_password', message: 'A new password is required' }]
      }
    });
    await expect(load(loadEvent)).rejects.toMatchObject({
      status: 302,
      location: '/change-password'
    });
  });

  it('returns an error message when the server is unreachable', async () => {
    getImpl = () => {
      throw new TypeError('offline');
    };
    const data = await load(loadEvent);
    expect(data?.error).toContain('Could not reach the server');
    expect(data?.tokens).toEqual([]);
    expect(data?.memberId).toBe(memberId);
  });

  it('redirects to /login without a request when signed out', async () => {
    const signedOut = { fetch: vi.fn(), parent: vi.fn().mockResolvedValue({ user: null }) };
    await expect(load(signedOut as unknown as LoadEvent)).rejects.toMatchObject({
      status: 302,
      location: '/login'
    });
    expect(createApiClient).not.toHaveBeenCalled();
  });
});

describe('tokens member conflict', () => {
  it('refuses a member-mismatch read with the notice and no entity data', async () => {
    reply(409, { error: memberConflict });
    expect(await load(loadEvent)).toEqual({
      memberId,
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: 'The active account could not be confirmed. Reload and try again.',
      memberConflict: true
    });
  });

  it('does not treat other 409s as a member conflict', async () => {
    reply(409, { error: staleVersion });
    expect(await load(loadEvent)).toMatchObject({ memberConflict: false });
  });
});
