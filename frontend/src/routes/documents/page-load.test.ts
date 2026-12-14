import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiError } from '#lib/api/client.ts';

const get = vi.fn();

vi.mock('#lib/api/client.ts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api/client.ts')>()),
  createApiClient: () => ({ GET: get })
}));

const list = await import('./+page.ts');
const detail = await import('./[id]/+page.ts');

function reply(status: number, body: { data?: unknown; error?: ApiError }) {
  get.mockResolvedValue({ ...body, response: { status, ok: status >= 200 && status < 300 } });
}

const base = { fetch: vi.fn(), parent: vi.fn().mockResolvedValue({ user: null }) };
const listEvent = base as unknown as Parameters<typeof list.load>[0];
const detailEvent = (query = '') =>
  ({
    ...base,
    params: { id: 'doc-1' },
    url: new URL(`http://app.test/documents/doc-1${query}`)
  }) as unknown as Parameters<typeof detail.load>[0];

const gate: ApiError = {
  code: 'forbidden',
  message: 'Change your password to continue',
  details: [{ field: 'must_change_password', message: 'A new password is required' }]
};

beforeEach(() => {
  get.mockReset();
});

describe('/documents page load', () => {
  it('returns the saved documents', async () => {
    reply(200, { data: { documents: [{ id: 'doc-1' }] } });
    expect(await list.load(listEvent)).toEqual({ documents: [{ id: 'doc-1' }], error: null });
  });

  it('redirects on the password change gate', async () => {
    reply(403, { error: gate });
    await expect(list.load(listEvent)).rejects.toMatchObject({ location: '/change-password' });
  });

  it('explains a failed or unreachable request', async () => {
    reply(500, {});
    expect(await list.load(listEvent)).toMatchObject({
      documents: [],
      error: 'Could not load your documents (HTTP 500).'
    });
    get.mockRejectedValue(new TypeError('offline'));
    expect(await list.load(listEvent)).toMatchObject({
      error: 'Could not reach the server. Verify the service is running and try again.'
    });
  });
});

describe('/documents/[id] page load', () => {
  it('reads the latest revision when none is asked for', async () => {
    reply(200, { data: { document: { id: 'doc-1' } } });
    expect(await detail.load(detailEvent())).toEqual({
      view: { document: { id: 'doc-1' } },
      notFound: false,
      error: null
    });
    expect(get).toHaveBeenCalledWith('/api/v1/documents/{document_id}', {
      params: { path: { document_id: 'doc-1' }, query: {} }
    });
  });

  it('asks for the revision in the query', async () => {
    reply(200, { data: {} });
    await detail.load(detailEvent('?version=2'));
    expect(get.mock.calls[0][1]).toEqual({
      params: { path: { document_id: 'doc-1' }, query: { version: 2 } }
    });
  });

  it('treats an unknown document, revision or version as not found', async () => {
    reply(404, {});
    expect(await detail.load(detailEvent())).toEqual({ view: null, notFound: true, error: null });
    for (const query of ['?version=0', '?version=abc', '?version=1.5', '?version=']) {
      get.mockClear();
      expect(await detail.load(detailEvent(query))).toMatchObject({ notFound: true });
      expect(get).not.toHaveBeenCalled();
    }
  });

  it('redirects on the password change gate and explains other failures', async () => {
    reply(403, { error: gate });
    await expect(detail.load(detailEvent())).rejects.toMatchObject({
      location: '/change-password'
    });
    reply(500, {});
    expect(await detail.load(detailEvent())).toMatchObject({
      view: null,
      notFound: false,
      error: 'Could not load this document (HTTP 500).'
    });
  });
});
