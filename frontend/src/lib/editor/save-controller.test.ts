import { describe, expect, it, vi } from 'vitest';
import { createApiClient, type ApiError } from '#lib/api/client.ts';
import { fakeStorage } from '../drafts/fake-storage.ts';
import {
  draftKeys,
  newDraft,
  signOutKey,
  type DraftStorage,
  type PendingRequest,
  type SaveOutcome
} from '../drafts/storage.ts';
import {
  applyEdit,
  createDraft,
  openRevision,
  withExpectedVersion,
  type DraftState,
  type Edit
} from './draft-state.ts';
import { created, profile, ROBOTICS, WORK } from './fixtures.ts';
import { documentSender, SaveController, type Send } from './save-controller.ts';

const DOC = 'doc-1';

const saved = (version = 2): SaveOutcome => ({
  status: 200,
  data: { document: { id: DOC }, revision: { version } }
});

function setup(send: Send, storage: DraftStorage | null = fakeStorage()) {
  let state: DraftState = openRevision({
    operation: 'append',
    documentId: DOC,
    version: 1,
    content: created()
  });
  const content = () => {
    const { metadata, ...rest } = state.draft;
    return { metadata, content: rest };
  };
  const session = newDraft(
    { storage, userId: 'u1', writerTabId: 'tab', page: new Set() },
    {
      operation: 'append',
      document_id: DOC,
      source_document_id: null,
      base_version: 1,
      expected_version: 1
    },
    content()
  );
  const controller = new SaveController(session, send);
  return {
    session,
    controller,
    storage,
    state: () => state,
    edit(change: Edit) {
      state = applyEdit(state, change, profile());
      session.edit(content());
    },
    save: () => controller.save(state, profile())
  };
}

const retitle = (title: string): Edit => ({ type: 'metadata', changes: { title } });

describe('SaveController', () => {
  it('stores the request before sending a reorder with nothing refreshed', async () => {
    const storage = fakeStorage();
    let atSend: PendingRequest | undefined;
    const send = vi.fn<Send>(async () => {
      atSend = JSON.parse(storage.getItem(draftKeys(storage, 'u1')[0])!).pending_request;
      return saved();
    });
    const editor = setup(send, storage);
    editor.edit({ type: 'move', sectionId: WORK, entryId: ROBOTICS, direction: 'down' });

    expect(await editor.save()).toEqual({
      kind: 'saved',
      version: 2,
      documentId: DOC,
      unchanged: true
    });
    const request = send.mock.calls[0][0];
    expect(atSend).toEqual(request);
    expect(request.operation).toBe('append');
    expect(request.target).toBe(DOC);
    expect(request.body.request_key).toMatch(/^[0-9a-f]{32}$/);
    const { basics, sections } = request.body.content;
    expect(basics.refresh_contact || basics.refresh_introduction).toBe(false);
    expect(sections.some((s) => s.refresh_title || s.entries.some((e) => e.refresh))).toBe(false);
    expect(draftKeys(storage, 'u1')).toEqual([]);
    expect(editor.controller.pending).toBe(false);
  });

  it('replays the stored request first and leaves newer text unsaved', async () => {
    const send = vi.fn<Send>().mockRejectedValueOnce(new TypeError('offline'));
    send.mockResolvedValue(saved());
    const editor = setup(send);
    editor.edit(retitle('First'));
    expect(await editor.save()).toEqual({ kind: 'retained', reason: 'offline' });
    expect(editor.controller.pending).toBe(true);

    editor.edit(retitle('Second'));
    expect(await editor.save()).toMatchObject({ kind: 'saved', version: 2, unchanged: false });
    expect(send.mock.calls[1][0]).toEqual(send.mock.calls[0][0]);
    expect(editor.session.record).toMatchObject({
      base_version: 2,
      expected_version: 2,
      pending_request: null,
      metadata: { title: 'Second' }
    });
  });

  const gate: ApiError = {
    code: 'forbidden',
    message: 'Change your password',
    details: [{ field: 'must_change_password', message: 'required' }]
  };
  const member: ApiError = {
    code: 'conflict',
    message: 'Active account mismatch',
    details: [{ field: 'member', message: 'mismatch' }]
  };

  it.each([
    ['signed_out', { status: 401 }],
    ['password', { status: 403, error: gate }],
    ['member', { status: 409, error: member }],
    ['server', { status: 503 }]
  ] as const)('keeps the pending request on %s', async (reason, outcome) => {
    const editor = setup(async () => outcome);
    editor.edit(retitle('Kept'));
    expect(await editor.save()).toEqual({ kind: 'retained', reason });
    expect(editor.session.record?.pending_request?.body.title).toBe('Kept');
    expect(editor.session.record?.base_version).toBe(1);
  });

  it('clears the pending request on any other 4xx and keeps the draft', async () => {
    const error: ApiError = { code: 'invalid_input', message: 'Bad title' };
    const editor = setup(async () => ({ status: 400, error }));
    editor.edit(retitle('Bad'));
    expect(await editor.save()).toMatchObject({ kind: 'rejected', status: 400, error });
    expect(editor.controller.pending).toBe(false);
    expect(draftKeys(editor.storage!, 'u1')).toHaveLength(1);
  });

  it('names the units of a source conflict, keeps the draft and sends a new key next', async () => {
    const error: ApiError = {
      code: 'conflict',
      message: 'Your profile changed since the editor loaded it',
      details: [{ field: 'content.sections[0].entries[1]', message: 'changed' }]
    };
    const send = vi.fn<Send>().mockResolvedValueOnce({ status: 409, error });
    send.mockResolvedValue(saved());
    const editor = setup(send);
    editor.edit(retitle('Kept'));

    expect(await editor.save()).toMatchObject({
      kind: 'conflict',
      fields: ['content.sections[0].entries[1]']
    });
    expect(editor.controller.pending).toBe(false);
    expect(editor.session.record).toMatchObject({ base_version: 1, metadata: { title: 'Kept' } });

    await editor.save();
    expect(send.mock.calls[1][0].body.request_key).not.toBe(send.mock.calls[0][0].body.request_key);
  });

  it('sends nothing when a unit to refresh has no profile source', async () => {
    const send = vi.fn<Send>();
    const editor = setup(send);
    editor.edit({ type: 'summaryVariant', id: 'gone' });
    expect(await editor.save()).toEqual({
      kind: 'missing',
      units: ['content.basics.introduction']
    });
    expect(send).not.toHaveBeenCalled();
  });

  it('runs one save at a time', async () => {
    let finish: (outcome: SaveOutcome) => void = () => {};
    const send = vi.fn<Send>(() => new Promise((resolve) => (finish = resolve)));
    const editor = setup(send);
    editor.edit(retitle('Once'));
    const first = editor.save();
    expect(await editor.save()).toEqual({ kind: 'ignored' });
    finish(saved());
    expect(await first).toMatchObject({ kind: 'saved' });
    expect(send).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['the editor closed', (editor: ReturnType<typeof setup>) => editor.controller.close()],
    ['the draft was discarded', (editor: ReturnType<typeof setup>) => editor.session.discard()],
    [
      'the member signed out',
      (editor: ReturnType<typeof setup>) => editor.storage!.setItem(signOutKey('u1'), '1')
    ]
  ])('ignores a late reply after %s', async (_name, leave) => {
    let finish: (outcome: SaveOutcome) => void = () => {};
    const editor = setup(() => new Promise((resolve) => (finish = resolve)));
    editor.edit(retitle('Late'));
    const save = editor.save();
    leave(editor);
    finish(saved());
    expect(await save).toEqual({ kind: 'ignored' });
    expect(editor.session.record?.base_version ?? 1).toBe(1);
    expect(await editor.save()).toEqual({ kind: 'ignored' });
  });

  it.each([
    ['an ended session', { status: 401 }, 'signed_out'],
    [
      'another account',
      {
        status: 409,
        error: { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'x' }] }
      },
      'member'
    ]
  ])('still reports %s answered after the editor closed', async (_name, outcome, reason) => {
    let finish: (reply: SaveOutcome) => void = () => {};
    const editor = setup(() => new Promise((resolve) => (finish = resolve)));
    editor.edit(retitle('Once'));
    const save = editor.save();
    editor.controller.close();
    finish(outcome);
    expect(await save).toEqual({ kind: 'retained', reason });
  });

  it('keeps the pending request in memory when storage is blocked', async () => {
    const send = vi.fn<Send>().mockResolvedValueOnce({ status: null });
    send.mockResolvedValue(saved());
    const editor = setup(send, null);
    editor.edit(retitle('Memory'));
    await editor.save();
    expect(editor.session.autosaveUnavailable).toBe(true);
    await editor.save();
    expect(send.mock.calls[1][0]).toEqual(send.mock.calls[0][0]);
  });
});

describe('documentSender', () => {
  it.each([
    ['create', '/api/v1/documents'],
    ['copy', '/api/v1/documents/doc-1/copy'],
    ['append', '/api/v1/documents/doc-1/revisions']
  ] as const)('posts a %s to its route with the member header', async (operation, path) => {
    const fetch = vi.fn<typeof globalThis.fetch>(async () =>
      Response.json({ document: { id: DOC }, revision: { version: 2 } })
    );
    const base = 'http://app.test';
    vi.stubGlobal(
      'Request',
      class extends Request {
        constructor(input: string, init?: RequestInit) {
          super(new URL(input, base), init);
        }
      }
    );
    const client = createApiClient((input) => fetch(input), 'u1');
    try {
      const outcome = await documentSender(client)({
        operation,
        target: DOC,
        body: { request_key: 'k' } as PendingRequest['body'],
        draft_generation: 1
      });
      expect(outcome).toMatchObject({ status: 200, data: { revision: { version: 2 } } });
      const request = fetch.mock.calls[0][0] as Request;
      expect(new URL(request.url).pathname).toBe(path);
      expect(request.headers.get('X-Chitragupta-Member')).toBe('u1');
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe('SaveController for a new or copied resume', () => {
  const NEW = 'doc-2';
  const createdReply: SaveOutcome = {
    status: 201,
    data: { document: { id: NEW }, revision: { version: 1 } }
  };

  function start(initial: DraftState, send: Send) {
    const storage = fakeStorage();
    let state = initial;
    const content = () => {
      const { metadata, ...rest } = state.draft;
      return { metadata, content: rest };
    };
    const session = newDraft(
      { storage, userId: 'u1', writerTabId: 'tab', page: new Set() },
      {
        operation: state.operation,
        document_id: state.documentId,
        source_document_id: state.sourceDocumentId,
        base_version: state.baseVersion,
        expected_version: state.expectedVersion
      },
      content()
    );
    const controller = new SaveController(session, send);
    return {
      session,
      storage,
      edit(change: Edit) {
        state = applyEdit(state, change, profile());
        session.edit(content());
      },
      save: () => controller.save(state, profile())
    };
  }

  const copying = () =>
    openRevision({ operation: 'copy', documentId: DOC, version: 1, content: created() });

  it.each([
    { operation: 'create', initial: () => createDraft(profile()), target: '', base: undefined },
    { operation: 'copy', initial: copying, target: DOC, base: 1 }
  ])('sends a $operation and clears the draft', async ({ operation, initial, target, base }) => {
    const send = vi.fn<Send>(async () => createdReply);
    const editor = start(initial(), send);
    editor.edit(retitle('Another role'));

    expect(await editor.save()).toEqual({
      kind: 'saved',
      version: 1,
      documentId: NEW,
      unchanged: true
    });
    const request = send.mock.calls[0][0];
    expect(request).toMatchObject({ operation, target });
    expect(request.body.base_version).toBe(base);
    expect(request.body.expected_version).toBeUndefined();
    expect(draftKeys(editor.storage, 'u1')).toEqual([]);
  });

  it('saves a copy that was not edited', async () => {
    const send = vi.fn<Send>(async () => createdReply);
    expect(await start(copying(), send).save()).toMatchObject({ kind: 'saved', documentId: NEW });
    expect(send.mock.calls[0][0].body.content.basics.refresh_contact).toBe(false);
  });

  it('moves newer edits onto the new document, never back onto the source', async () => {
    let reply!: (outcome: SaveOutcome) => void;
    const editor = start(copying(), () => new Promise((resolve) => (reply = resolve)));
    const saving = editor.save();
    editor.edit(retitle('Typed while saving'));
    reply(createdReply);

    expect(await saving).toMatchObject({ kind: 'saved', unchanged: false });
    expect(editor.session.record).toMatchObject({
      operation: 'append',
      document_id: NEW,
      source_document_id: null,
      base_version: 1,
      expected_version: 1,
      pending_request: null,
      metadata: { title: 'Typed while saving' }
    });
  });

  it('keeps the entered fields when the server refuses them', async () => {
    const error: ApiError = {
      code: 'invalid_input',
      message: 'Some fields are not valid',
      details: [{ field: 'title', message: 'is required' }]
    };
    const editor = start(createDraft(profile()), async () => ({ status: 400, error }));
    editor.edit({ type: 'metadata', changes: { company: 'Acme Corp' } });

    expect(await editor.save()).toMatchObject({ kind: 'rejected', status: 400, error });
    expect(editor.session.record).toMatchObject({
      operation: 'create',
      document_id: null,
      metadata: { company: 'Acme Corp' }
    });
  });
});

describe('saving mine over a newer revision', () => {
  const stale: SaveOutcome = {
    status: 409,
    error: {
      code: 'conflict',
      message: 'x',
      details: [{ field: 'expected_version', message: 'changed' }]
    }
  };

  function setupStale(outcomes: SaveOutcome[]) {
    const sent: PendingRequest[] = [];
    const s = setup(async (request) => {
      sent.push(request);
      return outcomes.shift()!;
    });
    const overtaken = (head: number) =>
      s.controller.save(withExpectedVersion(s.state(), head), profile());
    return { ...s, sent, overtaken };
  }

  it('keeps the base, names the new head and leaves the job description out', async () => {
    const { edit, save, overtaken, sent } = setupStale([stale, saved(3)]);
    edit({ type: 'metadata', changes: { title: 'Mine', jdText: 'My notes' } });
    expect(await save()).toMatchObject({ kind: 'rejected', status: 409 });

    expect(await overtaken(2)).toMatchObject({ kind: 'saved', version: 3, jdTextLeft: true });
    expect(sent[1].body).toMatchObject({ base_version: 1, expected_version: 2, title: 'Mine' });
    expect(sent[1].body).not.toHaveProperty('jd_text');
    expect(sent[1].body.request_key).not.toBe(sent[0].body.request_key);
  });

  it('treats typing during that save as newer edits, not only a job description', async () => {
    const { edit, overtaken } = setupStale([saved(3)]);
    edit({ type: 'metadata', changes: { title: 'Mine', jdText: 'My notes' } });
    const answer = overtaken(2);
    edit(retitle('Typed meanwhile'));
    expect(await answer).toMatchObject({ kind: 'saved', unchanged: false });
    expect(await answer).not.toHaveProperty('jdTextLeft');
  });

  it('reports nothing left over when the job description was not edited', async () => {
    const { edit, overtaken } = setupStale([saved(3)]);
    edit(retitle('Mine'));
    expect(await overtaken(2)).not.toHaveProperty('jdTextLeft');
  });
});
