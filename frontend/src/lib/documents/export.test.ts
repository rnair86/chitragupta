import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ApiClient, ApiError } from '#lib/api/client.ts';
import { formatExportError, openDownload, requestExport, savedTarget } from './export.ts';

const err = (code: string, details?: ApiError['details']): ApiError => ({
  code,
  message: 'server text that must not be shown',
  details
});

describe('formatExportError', () => {
  it('tells a rate limited member when to retry', () => {
    expect(formatExportError(429, err('rate_limited', [{ retry_after_s: 12 }]))).toBe(
      'Too many downloads. Try again in 12 seconds.'
    );
    expect(formatExportError(429, err('rate_limited', [{ retry_after_s: 1 }]))).toBe(
      'Too many downloads. Try again in 1 second.'
    );
    expect(formatExportError(429, err('rate_limited'))).toBe(
      'Too many downloads. Try again shortly.'
    );
  });

  it('tells a member the renderer is busy', () => {
    expect(formatExportError(503, err('busy', [{ retry_after_s: 7 }]))).toBe(
      'The PDF builder is busy. Try again in 7 seconds.'
    );
  });

  it('words each render failure category and falls back for an unknown one', () => {
    expect(formatExportError(500, err('render_failed', [{ category: 'timeout' }]))).toContain(
      'too long'
    );
    expect(formatExportError(500, err('render_failed', [{ category: 'brand_new' }]))).toBe(
      'The PDF could not be built for this revision. Try a different saved revision.'
    );
  });

  it('words every named render failure category', () => {
    for (const category of [
      'timeout',
      'memory_limit',
      'output_too_large',
      'template_error',
      'missing_binary'
    ]) {
      const message = formatExportError(500, err('render_failed', [{ category }]));
      expect(message, category).not.toBe(
        'The PDF could not be built for this revision. Try a different saved revision.'
      );
    }
  });

  it('never shows server text for other failures', () => {
    for (const status of [401, 403, 404, 500, 502]) {
      expect(formatExportError(status, err('internal_error'))).not.toContain('server text');
    }
  });
});

describe('formatExportError member conflict', () => {
  it('shows the account notice for a member-mismatch 409', () => {
    const error = {
      code: 'conflict',
      message: 'x',
      details: [{ field: 'member', message: 'x' }]
    } as ApiError;
    expect(formatExportError(409, error)).toBe(
      'The active account could not be confirmed. Reload and try again.'
    );
  });
});

type Reply = { status: number; data?: { download_url: string }; error?: ApiError };

function fakeClient(reply: Reply | Error) {
  const POST = vi.fn(async () => {
    if (reply instanceof Error) throw reply;
    return { data: reply.data, error: reply.error, response: new Response(null, reply) };
  });
  return { POST, client: { POST } as unknown as ApiClient };
}

const target = { documentId: 'doc-1', version: 4 };
const link = { status: 200, data: { download_url: 'http://x.test/dl/t' } };

describe('requestExport', () => {
  it('asks for exactly the given version', async () => {
    const { POST, client } = fakeClient(link);
    expect(await requestExport(target, client)).toEqual({
      kind: 'ready',
      url: 'http://x.test/dl/t'
    });
    expect(POST).toHaveBeenCalledWith('/api/v1/documents/{document_id}/export', {
      params: { path: { document_id: 'doc-1' } },
      body: { version: 4 }
    });
  });

  it('reports a refused account or session apart from other failures', async () => {
    for (const reply of [
      { status: 401, error: err('unauthorized') },
      { status: 409, error: err('conflict', [{ field: 'member', message: 'x' }]) }
    ]) {
      expect(await requestExport(target, fakeClient(reply).client)).toEqual({ kind: 'refused' });
    }
  });

  it('reports the password change gate', async () => {
    const error = err('forbidden', [{ field: 'must_change_password', message: 'x' }]);
    expect(await requestExport(target, fakeClient({ status: 403, error }).client)).toEqual({
      kind: 'gate'
    });
  });

  it('words a busy renderer and an unreachable server', async () => {
    const busy = fakeClient({ status: 503, error: err('busy') });
    expect(await requestExport(target, busy.client)).toEqual({
      kind: 'failed',
      message: 'The PDF builder is busy. Try again shortly.'
    });
    expect(await requestExport(target, fakeClient(new TypeError('offline')).client)).toEqual({
      kind: 'failed',
      message: 'Could not reach the server. Verify the service is running and try again.'
    });
  });
});

describe('savedTarget', () => {
  // `replies` are what each save returns; `dirtyAfter` is whether edits remain after it.
  function editor(state: {
    dirty: boolean;
    pending?: boolean;
    replies?: (number | null)[];
    dirtyAfter?: boolean[];
    // The member leaves once this many saves have been answered.
    stopAfter?: number;
  }) {
    let dirty = state.dirty;
    let saves = 0;
    const save = vi.fn(async () => {
      const version = state.replies![saves];
      dirty = state.dirtyAfter?.[saves] ?? false;
      saves += 1;
      return version === null ? null : { documentId: 'doc-1', version };
    });
    return {
      save,
      pending: () => state.pending ?? false,
      dirty: () => dirty,
      stopped: () => (state.stopAfter ?? Infinity) <= saves,
      current: () => ({ documentId: 'doc-1', version: 2 })
    };
  }

  it('takes the version on screen when nothing is unsaved', async () => {
    const clean = editor({ dirty: false });
    expect(await savedTarget(clean)).toEqual({ documentId: 'doc-1', version: 2 });
    expect(clean.save).not.toHaveBeenCalled();
  });

  it('saves unsaved edits first and takes the returned version', async () => {
    const edited = editor({ dirty: true, replies: [3] });
    expect(await savedTarget(edited)).toEqual({ documentId: 'doc-1', version: 3 });
    expect(edited.save).toHaveBeenCalledTimes(1);
  });

  it('gives nothing to export when the save is refused', async () => {
    expect(await savedTarget(editor({ dirty: true, replies: [null] }))).toBeNull();
  });

  it('saves newer edits after replaying an unanswered save', async () => {
    const replayed = editor({
      dirty: true,
      pending: true,
      replies: [3, 4],
      dirtyAfter: [true, false]
    });
    expect(await savedTarget(replayed)).toEqual({ documentId: 'doc-1', version: 4 });
    expect(replayed.save).toHaveBeenCalledTimes(2);
  });

  it('gives nothing when the newer edits after a replay are refused', async () => {
    const replayed = editor({
      dirty: true,
      pending: true,
      replies: [3, null],
      dirtyAfter: [true, true]
    });
    expect(await savedTarget(replayed)).toBeNull();
  });

  it('saves no newer edits once the member has left during the replay', async () => {
    const left = editor({
      dirty: true,
      pending: true,
      replies: [3, 4],
      dirtyAfter: [true, false],
      stopAfter: 1
    });
    expect(await savedTarget(left)).toBeNull();
    expect(left.save).toHaveBeenCalledTimes(1);
  });

  it('keeps the version saved when the member typed on while it saved', async () => {
    const typed = editor({ dirty: true, replies: [3], dirtyAfter: [true] });
    expect(await savedTarget(typed)).toEqual({ documentId: 'doc-1', version: 3 });
    expect(typed.save).toHaveBeenCalledTimes(1);
  });
});

describe('openDownload', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('navigates to the link when the page has nothing to lose', () => {
    const assign = vi.fn();
    vi.stubGlobal('window', { location: { assign } });
    openDownload('/dl/t', false);
    expect(assign).toHaveBeenCalledWith('/dl/t');
  });

  it('saves a file instead of leaving a page with unsaved edits', () => {
    const file = { href: '', download: 'unset', click: vi.fn() };
    vi.stubGlobal('document', { createElement: () => file });
    openDownload('/dl/t', true);
    expect(file).toMatchObject({ href: '/dl/t', download: '' });
    expect(file.click).toHaveBeenCalled();
  });
});
