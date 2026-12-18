import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiError } from '#lib/api/client.ts';

// A plain function, not vi.fn: vitest reports any throw from a spy as a failure even when the code under test catches it.
let getImpl: () => unknown = () => undefined;
const get = () => getImpl();
const createApiClient = vi.fn<(...args: unknown[]) => unknown>(() => ({ GET: get }));
const memberId = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';

// Node cannot build a Request from the SPA's relative URLs, so stub the client; the gate helper stays real.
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

describe('admin page load', () => {
  it('returns the users on success', async () => {
    const users = [{ id: '1', username: 'admin' }];
    reply(200, { data: { users } });
    expect(await load(loadEvent)).toEqual({ memberId, users, error: null, memberConflict: false });
    expect(createApiClient).toHaveBeenCalledWith(loadEvent.fetch, memberId);
  });

  it('redirects to /change-password on the password gate instead of reporting a network error', async () => {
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

  it('reports other failures without redirecting', async () => {
    reply(500, { error: { code: 'internal_error', message: 'x' } });
    expect(await load(loadEvent)).toEqual({
      memberId,
      users: [],
      error: 'Could not load users (HTTP 500).',
      memberConflict: false
    });
  });

  it('reports an unreachable server', async () => {
    getImpl = () => {
      throw new TypeError('network');
    };
    const data = await load(loadEvent);
    expect(data).toEqual({
      memberId,
      users: [],
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    });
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

describe('admin member conflict', () => {
  it('refuses a member-mismatch read with the notice and no entity data', async () => {
    reply(409, { error: memberConflict });
    expect(await load(loadEvent)).toEqual({
      memberId,
      users: [],
      error: 'The active account could not be confirmed. Reload and try again.',
      memberConflict: true
    });
  });

  it('does not treat other 409s as a member conflict', async () => {
    reply(409, { error: staleVersion });
    expect(await load(loadEvent)).toMatchObject({ memberConflict: false });
  });
});
