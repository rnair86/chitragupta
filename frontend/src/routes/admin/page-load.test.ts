import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiError } from '#lib/api/client.ts';

// A plain function, not vi.fn: vitest reports any throw from a spy as a failure even when the code under test catches it.
let getImpl: () => unknown = () => undefined;
const get = () => getImpl();

// Node cannot build a Request from the SPA's relative URLs, so stub the client; the gate helper stays real.
vi.mock('#lib/api/client.ts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api/client.ts')>()),
  createApiClient: () => ({ GET: get })
}));

const { load } = await import('./+page.ts');
type LoadEvent = Parameters<typeof load>[0];

const loadEvent = {
  fetch: vi.fn(),
  parent: vi.fn().mockResolvedValue({ user: null })
} as unknown as LoadEvent;

function reply(status: number, body: { data?: unknown; error?: ApiError }) {
  const result = { ...body, response: { status, ok: status >= 200 && status < 300 } };
  getImpl = () => Promise.resolve(result);
}

beforeEach(() => {
  getImpl = () => undefined;
});

describe('admin page load', () => {
  it('returns the users on success', async () => {
    const users = [{ id: '1', username: 'admin' }];
    reply(200, { data: { users } });
    expect(await load(loadEvent)).toEqual({ users, error: null });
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
      users: [],
      error: 'Could not load users (HTTP 500).'
    });
  });

  it('reports an unreachable server', async () => {
    getImpl = () => {
      throw new TypeError('network');
    };
    const data = await load(loadEvent);
    expect(data).toEqual({
      users: [],
      error: 'Could not reach the server. Verify the service is running and try again.'
    });
  });
});
