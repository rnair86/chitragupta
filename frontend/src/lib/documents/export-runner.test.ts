import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiClient } from '#lib/api/client.ts';
import { createMemberClient } from '#lib/api/member-client.ts';
import { leaveRefused } from '#lib/api/refused.svelte.ts';
import { createExportRunner } from './export-runner.svelte.ts';
import { savedTarget, type ExportTarget } from './export.ts';

const account = vi.hoisted(() => ({ refused: false }));
vi.mock('#lib/api/refused.svelte.ts', () => ({
  isRefused: () => account.refused,
  leaveRefused: vi.fn(() => void (account.refused = true))
}));

const assign = vi.fn();
const link = { href: '', download: 'unset', click: vi.fn() };

// The client's URLs are relative, which only a browser can resolve.
beforeAll(() => {
  const Native = Request;
  vi.stubGlobal(
    'Request',
    class extends Native {
      constructor(input: string, init?: RequestInit) {
        super(new URL(input, 'http://chitragupta.test'), init);
      }
    }
  );
  vi.stubGlobal('window', { location: { assign } });
  vi.stubGlobal('document', { createElement: () => link });
});
afterAll(() => vi.unstubAllGlobals());
beforeEach(() => {
  account.refused = false;
  vi.clearAllMocks();
});

const target: ExportTarget = { documentId: '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61', version: 3 };
const url = '/dl/abc';
const ready = () => reply(200, { download_url: url });
const gated = () =>
  reply(403, {
    code: 'forbidden',
    message: 'no',
    details: [{ field: 'must_change_password', message: 'no' }]
  });

function reply(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' }
  });
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => (resolve = done));
  return { promise, resolve };
}

// Each request waits for the test to answer it.
function setup() {
  const sent: Request[] = [];
  const replies: ((response: Response) => void)[] = [];
  const customFetch: typeof fetch = (input) => {
    sent.push(input as Request);
    const answer = deferred<Response>();
    replies.push(answer.resolve);
    return answer.promise;
  };
  const client: ApiClient = createMemberClient('member-1', customFetch);
  const keepPage = vi.fn(() => false);
  const gate = vi.fn();
  const runner = createExportRunner({ client: () => client, keepPage, gate });
  const answer = async (response: Response) => {
    await vi.waitFor(() => expect(replies.length).toBeGreaterThan(0));
    replies.shift()!(response);
  };
  const exported = () =>
    Promise.all(
      sent.map(async (request) => ({
        path: new URL(request.url).pathname,
        body: await request.clone().json()
      }))
    );
  return { runner, keepPage, gate, sent, answer, exported };
}

const request = (of: ExportTarget) => ({
  path: `/api/v1/documents/${of.documentId}/export`,
  body: { version: of.version }
});

function expectNoDownload() {
  expect(assign).not.toHaveBeenCalled();
  expect(link.click).not.toHaveBeenCalled();
}

describe('createExportRunner', () => {
  it('sends the prepared target once and follows the link', async () => {
    const { runner, answer, exported } = setup();
    const done = runner.run(() =>
      savedTarget({
        pending: () => false,
        dirty: () => false,
        stopped: () => false,
        save: vi.fn(),
        current: () => target
      })
    );
    await answer(ready());
    await done;
    expect(await exported()).toEqual([request(target)]);
    expect(assign).toHaveBeenCalledWith(url);
    expect(runner).toMatchObject({ running: false, target: null, error: null });
  });

  it('replays a pending save, saves the newer edits, then exports the second version', async () => {
    const { runner, answer, exported } = setup();
    const versions = [4, 5];
    const saves: number[] = [];
    const done = runner.run((stopped) =>
      savedTarget({
        pending: () => true,
        dirty: () => true,
        stopped,
        save: async () => {
          const version = versions.shift()!;
          saves.push(version);
          return { ...target, version };
        },
        current: () => target
      })
    );
    await answer(ready());
    await done;
    expect(saves).toEqual([4, 5]);
    expect(await exported()).toEqual([request({ ...target, version: 5 })]);
  });

  it('asks whether to keep the page only once the export is answered', async () => {
    const { runner, keepPage, sent, answer } = setup();
    const done = runner.run(() => target);
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(keepPage).not.toHaveBeenCalled();
    expect(runner).toMatchObject({ running: true, target });
    keepPage.mockReturnValue(true);
    await answer(ready());
    await done;
    expect(link).toMatchObject({ href: url, download: '' });
    expect(link.click).toHaveBeenCalledOnce();
    expect(assign).not.toHaveBeenCalled();
  });

  it('is running before anything is awaited, and ignores a second run or retry', async () => {
    const { runner, sent, answer } = setup();
    const done = runner.run(() => target);
    expect(runner.running).toBe(true);
    const prepare = vi.fn(() => target);
    await runner.run(prepare);
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    await runner.retry();
    await answer(ready());
    await done;
    expect(prepare).not.toHaveBeenCalled();
    expect(sent).toHaveLength(1);
  });

  it('ends without exporting when nothing may be exported', async () => {
    const { runner, sent } = setup();
    await runner.run(async () => null);
    expect(sent).toHaveLength(0);
    expect(runner).toMatchObject({ running: false, target: null, error: null });
  });

  it('exports nothing when cancelled while preparing, and leaves the next run alone', async () => {
    const { runner, sent, answer, exported } = setup();
    const slow = deferred<ExportTarget>();
    let stopped!: () => boolean;
    const first = runner.run((check) => {
      stopped = check;
      return slow.promise;
    });
    expect(stopped()).toBe(false);
    runner.cancel();
    expect(stopped()).toBe(true);
    expect(runner.running).toBe(false);
    const second = runner.run(() => ({ ...target, version: 9 }));
    slow.resolve(target);
    await first;
    expect(runner.running).toBe(true);
    await answer(ready());
    await second;
    expect(sent).toHaveLength(1);
    expect(await exported()).toEqual([request({ ...target, version: 9 })]);
  });

  it.each([
    ['success', ready],
    ['failure', () => reply(500, { code: 'internal', message: 'no' })],
    ['password gate', gated]
  ])('ignores a %s answered after cancel', async (_, response) => {
    const { runner, gate, sent, answer } = setup();
    const done = runner.run(() => target);
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    runner.cancel();
    expect(runner).toMatchObject({ running: false, target: null, error: null });
    await answer(response());
    await done;
    expectNoDownload();
    expect(gate).not.toHaveBeenCalled();
    expect(runner.error).toBeNull();
  });

  it.each([
    ['an ended session', 401, { code: 'unauthorized', message: 'no' }],
    [
      'another account',
      409,
      { code: 'conflict', message: 'no', details: [{ field: 'member', message: 'no' }] }
    ]
  ])('still leaves on %s answered after cancel', async (_, status, body) => {
    const { runner, sent, answer } = setup();
    const done = runner.run(() => target);
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    runner.cancel();
    await answer(reply(status, body));
    await done;
    expect(leaveRefused).toHaveBeenCalled();
    expectNoDownload();
  });

  it('downloads nothing for a page refused by another request, and reports stopped', async () => {
    const { runner, sent, answer } = setup();
    let stopped!: () => boolean;
    const done = runner.run((check) => {
      stopped = check;
      return target;
    });
    await vi.waitFor(() => expect(sent).toHaveLength(1));
    account.refused = true;
    expect(stopped()).toBe(true);
    await answer(ready());
    await done;
    expectNoDownload();
  });

  it('goes to the password gate', async () => {
    const { runner, gate, answer } = setup();
    const done = runner.run(() => target);
    await answer(gated());
    await done;
    expect(gate).toHaveBeenCalledOnce();
    // The editor's status still names the revision that was saved for this export.
    expect(runner).toMatchObject({ running: false, target, error: null });
    expectNoDownload();
  });

  it('keeps the target of a failed export and retries it without preparing again', async () => {
    const { runner, answer, exported } = setup();
    const prepare = vi.fn(() => target);
    const done = runner.run(prepare);
    await answer(reply(503, { code: 'unavailable', message: 'no' }));
    await done;
    expect(runner).toMatchObject({
      running: false,
      target,
      error: 'The PDF builder is busy. Try again shortly.'
    });

    const retried = runner.retry();
    expect(runner).toMatchObject({ running: true, error: null });
    await answer(ready());
    await retried;
    expect(prepare).toHaveBeenCalledOnce();
    expect(await exported()).toEqual([request(target), request(target)]);
    expect(assign).toHaveBeenCalledWith(url);
  });

  it('retries nothing without a held target', async () => {
    const { runner, sent } = setup();
    await runner.retry();
    expect(sent).toHaveLength(0);
    expect(runner.running).toBe(false);
  });
});
