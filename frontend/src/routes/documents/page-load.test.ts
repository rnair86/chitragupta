import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiError } from '#lib/api/client.ts';

const get = vi.fn();
const createApiClient = vi.fn<(...args: unknown[]) => unknown>(() => ({ GET: get }));
const memberId = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';

vi.mock('#lib/api/client.ts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api/client.ts')>()),
  createApiClient: (...args: unknown[]) => createApiClient(...args)
}));

const list = await import('./+page.ts');
const detail = await import('./[id]/+page.ts');
const fresh = await import('./new/+page.ts');

function reply(status: number, body: { data?: unknown; error?: ApiError }) {
  get.mockResolvedValue({ ...body, response: { status, ok: status >= 200 && status < 300 } });
}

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

const base = { fetch: vi.fn(), parent: vi.fn().mockResolvedValue({ user: { id: memberId } }) };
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
  createApiClient.mockClear();
});

describe('/documents page load', () => {
  it('returns the saved documents', async () => {
    reply(200, { data: { documents: [{ id: 'doc-1' }] } });
    expect(await list.load(listEvent)).toEqual({
      memberId,
      documents: [{ id: 'doc-1' }],
      error: null,
      memberConflict: false
    });
    expect(createApiClient).toHaveBeenCalledWith(base.fetch, memberId);
  });

  it('redirects on the password change gate', async () => {
    reply(403, { error: gate });
    await expect(list.load(listEvent)).rejects.toMatchObject({ location: '/change-password' });
  });

  it('explains a failed or unreachable request', async () => {
    reply(500, {});
    expect(await list.load(listEvent)).toMatchObject({
      documents: [],
      error: 'Could not load your documents (HTTP 500).',
      memberConflict: false
    });
    get.mockRejectedValue(new TypeError('offline'));
    expect(await list.load(listEvent)).toMatchObject({
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    });
  });
});

describe('/documents/[id] page load', () => {
  it('reads the latest revision when none is asked for', async () => {
    reply(200, { data: { document: { id: 'doc-1' } } });
    expect(await detail.load(detailEvent())).toEqual({
      memberId,
      view: { document: { id: 'doc-1' } },
      profile: { document: { id: 'doc-1' } },
      fonts: null,
      notFound: false,
      error: null,
      memberConflict: false
    });
    expect(createApiClient).toHaveBeenCalledWith(base.fetch, memberId);
    expect(get).toHaveBeenCalledWith('/api/v1/documents/{document_id}', {
      params: { path: { document_id: 'doc-1' }, query: {} }
    });
  });

  // Answers each route on its own, as an account switch or an outage between the two would.
  function replyByPath(document: unknown, profile: unknown) {
    get.mockImplementation(async (path: string) => {
      const value = path === '/api/v1/profile' ? profile : document;
      if (value instanceof Error) throw value;
      return value;
    });
  }
  const ok = (data: unknown) => ({ data, response: { status: 200, ok: true } });
  const refused = { error: memberConflict, response: { status: 409, ok: false } };

  it('reads the profile with the same member', async () => {
    replyByPath(ok({ revision: 1 }), ok({ sections: [] }));
    expect(await detail.load(detailEvent())).toMatchObject({ profile: { sections: [] } });
    expect(get).toHaveBeenCalledWith('/api/v1/profile');
    expect(createApiClient).toHaveBeenCalledTimes(1);
  });

  it('keeps neither reply when either refuses the member', async () => {
    for (const [document, profile] of [
      [ok({ revision: 1 }), refused],
      [refused, ok({ sections: [] })]
    ]) {
      replyByPath(document, profile);
      expect(await detail.load(detailEvent())).toMatchObject({
        view: null,
        profile: null,
        memberConflict: true
      });
    }
  });

  it('shows the document when only the profile cannot be read', async () => {
    replyByPath(ok({ revision: 1 }), new TypeError('offline'));
    expect(await detail.load(detailEvent())).toMatchObject({
      view: { revision: 1 },
      profile: null,
      error: null
    });
  });

  it('reads the fonts, checks their reply, and does without a failed one', async () => {
    const list = [{ family: 'Inter', source: 'bundled' }];
    const byPath = (fonts: unknown) =>
      get.mockImplementation(async (path: string) => {
        if (path !== '/api/v1/fonts') return ok({});
        if (fonts instanceof Error) throw fonts;
        return fonts;
      });
    byPath(ok({ fonts: list }));
    expect(await detail.load(detailEvent())).toMatchObject({ fonts: list });
    byPath(refused);
    expect(await detail.load(detailEvent())).toMatchObject({ view: null, memberConflict: true });
    byPath(new TypeError('offline'));
    expect(await detail.load(detailEvent())).toMatchObject({ view: {}, fonts: null, error: null });
  });

  it('asks for the revision in the query', async () => {
    reply(200, { data: {} });
    await detail.load(detailEvent('?version=2'));
    expect(get.mock.calls[0]).toEqual([
      '/api/v1/documents/{document_id}',
      {
        params: { path: { document_id: 'doc-1' }, query: { version: 2 } }
      }
    ]);
  });

  it('treats an unknown document, revision or version as not found', async () => {
    reply(404, {});
    expect(await detail.load(detailEvent())).toEqual({
      memberId,
      view: null,
      profile: null,
      fonts: null,
      notFound: true,
      error: null,
      memberConflict: false
    });
    for (const query of ['?version=0', '?version=abc', '?version=1.5', '?version=']) {
      get.mockClear();
      expect(await detail.load(detailEvent(query))).toMatchObject({ memberId, notFound: true });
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
      error: 'Could not load this document (HTTP 500).',
      memberConflict: false
    });
  });
});

describe('signed out', () => {
  it('redirects to /login without a request', async () => {
    const parent = vi.fn().mockResolvedValue({ user: null });
    for (const run of [
      () => list.load({ ...listEvent, parent }),
      () => detail.load({ ...detailEvent(), parent })
    ]) {
      await expect(run()).rejects.toMatchObject({ status: 302, location: '/login' });
    }
    expect(createApiClient).not.toHaveBeenCalled();
  });
});

describe('documents member conflict', () => {
  it('refuses a list read with the notice and no documents', async () => {
    reply(409, { error: memberConflict });
    expect(await list.load(listEvent)).toEqual({
      memberId,
      documents: [],
      error: 'The active account could not be confirmed. Reload and try again.',
      memberConflict: true
    });
  });

  it('refuses a document read with the notice and no view', async () => {
    reply(409, { error: memberConflict });
    expect(await detail.load(detailEvent())).toEqual({
      memberId,
      view: null,
      profile: null,
      fonts: null,
      notFound: false,
      error: 'The active account could not be confirmed. Reload and try again.',
      memberConflict: true
    });
  });

  it('does not treat other 409s as a member conflict', async () => {
    reply(409, { error: staleVersion });
    expect(await list.load(listEvent)).toMatchObject({ memberConflict: false });
  });
});

const newEvent = (query = '') =>
  ({
    ...base,
    url: new URL(`http://app.test/documents/new${query}`)
  }) as unknown as Parameters<typeof fresh.load>[0];

const ok = (data: unknown) => ({ data, response: { status: 200, ok: true } });
const refused = (status: number, error?: ApiError) => ({
  error,
  response: { status, ok: false }
});

const fontList = [{ family: 'Inter', source: 'bundled' }];

function replies(profile: unknown, source?: unknown, fonts: unknown = ok({ fonts: fontList })) {
  get.mockImplementation(async (path: string) => {
    const value = path === '/api/v1/profile' ? profile : path === '/api/v1/fonts' ? fonts : source;
    if (value instanceof Error) throw value;
    return value;
  });
}

describe('/documents/new page load', () => {
  it('reads only the profile for a new resume', async () => {
    replies(ok({ sections: [] }));
    expect(await fresh.load(newEvent())).toMatchObject({
      memberId,
      copyFrom: null,
      source: null,
      profile: { sections: [] },
      fonts: fontList,
      error: null
    });
    expect(get).toHaveBeenCalledTimes(2);
    expect(createApiClient).toHaveBeenCalledWith(base.fetch, memberId);
  });

  it('reads the asked revision of the resume to copy', async () => {
    replies(ok({ sections: [] }), ok({ document: { id: 'doc-1' } }));
    expect(await fresh.load(newEvent('?copyFrom=doc-1&version=2'))).toMatchObject({
      copyFrom: 'doc-1',
      source: { document: { id: 'doc-1' } }
    });
    expect(get).toHaveBeenCalledWith('/api/v1/documents/{document_id}', {
      params: { path: { document_id: 'doc-1' }, query: { version: 2 } }
    });
  });

  it('treats a missing source or a malformed address as not found', async () => {
    replies(ok({ sections: [] }), refused(404));
    expect(await fresh.load(newEvent('?copyFrom=gone'))).toMatchObject({
      notFound: true,
      profile: null
    });
    get.mockClear();
    for (const query of ['?copyFrom=', '?copyFrom=doc-1&version=0']) {
      expect(await fresh.load(newEvent(query))).toMatchObject({ notFound: true });
    }
    expect(get).not.toHaveBeenCalled();
  });

  it('keeps nothing when either read is refused for the member', async () => {
    replies(ok({ sections: [] }), refused(409, memberConflict));
    expect(await fresh.load(newEvent('?copyFrom=doc-1'))).toMatchObject({
      memberConflict: true,
      profile: null,
      source: null
    });
  });

  it('redirects on the password change gate', async () => {
    replies(refused(403, gate));
    await expect(fresh.load(newEvent())).rejects.toMatchObject({ location: '/change-password' });
    replies(ok({ sections: [] }), undefined, refused(403, gate));
    await expect(fresh.load(newEvent())).rejects.toMatchObject({ location: '/change-password' });
  });

  it('checks the font reply for the member, and does without a failed one', async () => {
    replies(ok({ sections: [] }), undefined, refused(409, memberConflict));
    expect(await fresh.load(newEvent())).toMatchObject({ memberConflict: true, profile: null });
    for (const failed of [refused(500), new TypeError('offline')]) {
      replies(ok({ sections: [] }), undefined, failed);
      expect(await fresh.load(newEvent())).toMatchObject({
        profile: { sections: [] },
        fonts: null,
        error: null
      });
    }
  });

  it('names the read that failed, or says the server is unreachable', async () => {
    replies(refused(500));
    expect(await fresh.load(newEvent())).toMatchObject({
      error: 'Could not load your profile (HTTP 500).'
    });
    replies(ok({ sections: [] }), refused(500));
    expect(await fresh.load(newEvent('?copyFrom=doc-1'))).toMatchObject({
      error: 'Could not load the resume to copy (HTTP 500).'
    });
    get.mockRejectedValue(new TypeError('offline'));
    expect(await fresh.load(newEvent())).toMatchObject({
      error: 'Could not reach the server. Verify the service is running and try again.'
    });
  });
});
