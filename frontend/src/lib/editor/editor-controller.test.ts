import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiClient, DocumentView, ProfileData } from '#lib/api/client.ts';
import { createMemberClient } from '#lib/api/member-client.ts';
import { leaveRefused } from '#lib/api/refused.svelte.ts';
import { fakeStorage } from '../drafts/fake-storage.ts';
import { newDraft, type PendingRequest } from '../drafts/storage.ts';
import {
  createDraft,
  openRevision,
  redo,
  undo,
  type DraftState,
  type ResumeContent
} from './draft-state.ts';
import {
  createEditorController,
  storedDraft,
  type EditorControllerDeps
} from './editor-controller.svelte.ts';
import { created, profile, ROBOTICS, WORK } from './fixtures.ts';
import { documentSender, SaveController } from './save-controller.ts';

const account = vi.hoisted(() => ({ refused: false }));
vi.mock('#lib/api/refused.svelte.ts', () => ({
  isRefused: () => account.refused,
  leaveRefused: vi.fn(() => void (account.refused = true))
}));

const DOC = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';
const NEW_DOC = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e99';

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
});
afterAll(() => vi.unstubAllGlobals());
beforeEach(() => {
  account.refused = false;
  vi.clearAllMocks();
});

function reply(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' }
  });
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function revisionView(
  version: number,
  content: ResumeContent = created(),
  jdText = 'Old JD',
  documentId = DOC
): DocumentView {
  return {
    document: {
      id: documentId,
      version,
      jd_text: jdText
    },
    revision: {
      version,
      content: content as unknown as DocumentView['revision']['content'],
      template: 'classic',
      theme: null
    }
  } as unknown as DocumentView;
}

type PendingCall = {
  request: Request;
  resolve: (response: Response) => void;
  reject: (reason?: unknown) => void;
};

function setup(
  options: {
    mode?: 'append' | 'create' | 'copy';
    jdText?: string;
    exporting?: () => boolean;
    profileData?: ProfileData;
    initialMessage?: EditorControllerDeps['initialMessage'];
  } = {}
) {
  const mode = options.mode ?? 'append';
  const liveProfile = options.profileData ?? profile();
  const baseView =
    mode === 'create' ? undefined : revisionView(1, created(), options.jdText ?? 'Old JD');
  const initialDraft: DraftState =
    mode === 'create'
      ? createDraft(liveProfile)
      : openRevision({
          operation: mode,
          documentId: DOC,
          version: 1,
          content: created(),
          jdText: mode === 'copy' ? '' : (options.jdText ?? 'Old JD')
        });

  const storage = fakeStorage();
  const session = newDraft(
    { storage, userId: 'member-1', writerTabId: 'tab-1', page: new Set() },
    {
      operation: initialDraft.operation,
      document_id: initialDraft.documentId,
      source_document_id: initialDraft.sourceDocumentId,
      base_version: initialDraft.baseVersion,
      expected_version: initialDraft.expectedVersion
    },
    storedDraft(initialDraft)
  );

  const calls: PendingCall[] = [];
  const log: string[] = [];
  const customFetch: typeof fetch = (input) => {
    const request = input as Request;
    const method = request.method;
    const path = new URL(request.url).pathname;
    log.push(`${method} ${path}`);
    const d = deferred<Response>();
    calls.push({ request, resolve: d.resolve, reject: d.reject });
    return d.promise;
  };
  const client: ApiClient = createMemberClient('member-1', customFetch);
  const saveController = new SaveController(session, documentSender(client));

  const onSaveCallback = vi.fn(() => {
    log.push('onSave:shown');
  });
  const onSave = vi.fn(() => {
    log.push('onSave');
    return onSaveCallback;
  });
  const onCreated = mode === 'append' ? undefined : vi.fn();
  const onClose = vi.fn();
  const focusTitle = vi.fn();
  const dropExport = vi.fn();
  const onSaveStart = vi.fn();
  const onStale = vi.fn();
  const onConflict = vi.fn();

  const editor = createEditorController({
    client,
    session,
    saveController,
    initialDraft,
    profile: liveProfile,
    baseRevision: baseView?.revision,
    initialMessage: options.initialMessage ?? null,
    onSave,
    onCreated,
    onClose,
    focusTitle,
    exporting: options.exporting ?? (() => false),
    dropExport,
    onSaveStart,
    onStale,
    onConflict
  });

  const nextCall = async () => {
    await vi.waitFor(() => expect(calls.length).toBeGreaterThan(0));
    return calls.shift()!;
  };

  const sentJson = async (request: Request) =>
    (await request.clone().json()) as PendingRequest['body'];

  return {
    editor,
    session,
    storage,
    saveController,
    calls,
    log,
    nextCall,
    sentJson,
    onSave,
    onSaveCallback,
    onCreated,
    onClose,
    focusTitle,
    dropExport,
    onSaveStart,
    onStale,
    onConflict
  };
}

describe('createEditorController save and read-back races', () => {
  it('replays a retained request unchanged, then saves newer edits with a new request_key', async () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'First title' } });

    const firstSave = s.editor.save();
    const firstCall = await s.nextCall();
    const firstBody = await s.sentJson(firstCall.request);
    firstCall.reject(new TypeError('offline'));
    await firstSave;

    expect(s.editor.pending).toBe(true);
    expect(s.editor.message?.title).toBe('Save not confirmed');

    s.editor.type('title', { type: 'metadata', changes: { title: 'Second title' } });

    const secondSave = s.editor.save();
    const secondCall = await s.nextCall();
    const secondBody = await s.sentJson(secondCall.request);
    expect(secondBody).toEqual(firstBody);

    secondCall.resolve(reply(200, { document: { id: DOC }, revision: { version: 2 } }));
    const readCall = await s.nextCall();
    readCall.resolve(reply(200, revisionView(2)));
    await secondSave;

    expect(s.editor.pending).toBe(false);
    expect(s.editor.dirty).toBe(true);
    expect(s.editor.draft.draft.metadata.title).toBe('Second title');

    const thirdSave = s.editor.save();
    const thirdCall = await s.nextCall();
    const thirdBody = await s.sentJson(thirdCall.request);
    expect(thirdBody.request_key).not.toBe(firstBody.request_key);
    expect(thirdBody.title).toBe('Second title');

    thirdCall.resolve(reply(200, { document: { id: DOC }, revision: { version: 3 } }));
    const readCall2 = await s.nextCall();
    readCall2.resolve(reply(200, revisionView(3)));
    await thirdSave;

    expect(s.editor.dirty).toBe(false);
    expect(s.editor.status).toBe('Saved as revision 3.');
  });

  it('keeps text typed during or after a failed read-back, and retryRead sends no POST', async () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'Saved title' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();
    expect(postCall.request.method).toBe('POST');
    postCall.resolve(reply(200, { document: { id: DOC }, revision: { version: 2 } }));

    const firstRead = await s.nextCall();
    expect(firstRead.request.method).toBe('GET');
    s.editor.type('title', { type: 'metadata', changes: { title: 'Typed during read' } });
    firstRead.reject(new TypeError('network down'));
    await saving;

    expect(s.editor.unread?.version).toBe(2);
    expect(s.editor.newerEdits).toBe(true);
    expect(s.editor.message?.title).toBe('Saved as revision 2');

    s.editor.type('title', { type: 'metadata', changes: { title: 'Typed after failure' } });

    const retry = s.editor.retryRead();
    const secondRead = await s.nextCall();
    expect(secondRead.request.method).toBe('GET');
    secondRead.resolve(reply(200, revisionView(2)));
    await retry;

    expect(s.editor.unread).toBeNull();
    expect(s.editor.draft.draft.metadata.title).toBe('Typed after failure');
    expect(s.editor.dirty).toBe(true);
    expect(s.editor.status).toBe('Saved as revision 2. Your newer edits are not saved yet.');
    expect(s.log.filter((entry) => entry.startsWith('POST'))).toHaveLength(1);
  });

  it('keeps an edited job description left out of a stale save unsaved after read-back', async () => {
    const s = setup({ jdText: 'Original JD' });
    s.editor.type('title', { type: 'metadata', changes: { title: 'Mine' } });
    s.editor.type('jdText', { type: 'metadata', changes: { jdText: 'My JD edit' } });

    const firstSave = s.editor.save();
    const stalePost = await s.nextCall();
    stalePost.resolve(
      reply(409, {
        code: 'conflict',
        message: 'stale',
        details: [{ field: 'expected_version', message: 'changed' }]
      })
    );
    await firstSave;
    expect(s.onStale).toHaveBeenCalledOnce();

    s.editor.rebase(2);
    const secondSave = s.editor.save();
    const post2 = await s.nextCall();
    const body2 = await s.sentJson(post2.request);
    expect(body2).not.toHaveProperty('jd_text');
    post2.resolve(reply(200, { document: { id: DOC }, revision: { version: 3 } }));

    const readCall = await s.nextCall();
    readCall.resolve(reply(200, revisionView(3, created(), 'Head JD')));
    await secondSave;

    expect(s.editor.draft.draft.metadata.jdText).toBe('My JD edit');
    expect(s.editor.dirty).toBe(true);
    expect(s.editor.status).toBe(
      'Saved as revision 3. Your job description change is not saved yet.'
    );
  });

  it('calls onSave before POST and again for retryRead, running the returned callback after read-back', async () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'Ordered' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();
    postCall.resolve(reply(200, { document: { id: DOC }, revision: { version: 2 } }));
    const read1 = await s.nextCall();
    read1.resolve(reply(500, { code: 'internal', message: 'boom' }));
    await saving;

    expect(s.log).toEqual([
      'onSave',
      `POST /api/v1/documents/${DOC}/revisions`,
      `GET /api/v1/documents/${DOC}`
    ]);
    expect(s.onSaveCallback).not.toHaveBeenCalled();

    const retry = s.editor.retryRead();
    const read2 = await s.nextCall();
    read2.resolve(reply(200, revisionView(2)));
    await retry;

    expect(s.onSave).toHaveBeenCalledTimes(2);
    expect(s.log).toEqual([
      'onSave',
      `POST /api/v1/documents/${DOC}/revisions`,
      `GET /api/v1/documents/${DOC}`,
      'onSave',
      `GET /api/v1/documents/${DOC}`,
      'onSave:shown'
    ]);
  });

  it('still settles and reads back a late save after close() on an existing document', async () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'Closing' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();

    s.editor.close();
    expect(s.editor.left).toBe(true);
    expect(s.dropExport).toHaveBeenCalledOnce();
    expect(s.onClose).toHaveBeenCalledWith(true);

    postCall.resolve(reply(200, { document: { id: DOC }, revision: { version: 2 } }));
    const readCall = await s.nextCall();
    readCall.resolve(reply(200, revisionView(2)));
    await saving;

    expect(s.editor.pending).toBe(false);
    expect(s.editor.status).toBe('Saved as revision 2.');
    expect(s.onSaveCallback).toHaveBeenCalledOnce();
  });

  it('does not call onCreated on a late save after close() on a new resume', async () => {
    const s = setup({ mode: 'create' });
    s.editor.type('title', { type: 'metadata', changes: { title: 'New role' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();

    s.editor.close();
    expect(s.onClose).toHaveBeenCalledWith(true);
    expect(s.editor.left).toBe(true);

    postCall.resolve(reply(201, { document: { id: NEW_DOC }, revision: { version: 1 } }));
    await saving;

    expect(s.onCreated).not.toHaveBeenCalled();
    expect(s.editor.pending).toBe(false);
  });

  it('leaves a request stored as pending on destroy() and does not settle, read back, or navigate', async () => {
    const s = setup({ mode: 'create' });
    s.editor.type('title', { type: 'metadata', changes: { title: 'Destroyed' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();

    s.editor.destroy();
    expect(s.editor.left).toBe(true);

    postCall.resolve(reply(201, { document: { id: NEW_DOC }, revision: { version: 1 } }));
    await saving;

    expect(s.session.record?.pending_request).not.toBeNull();
    expect(s.onCreated).not.toHaveBeenCalled();
    expect(s.onSaveCallback).not.toHaveBeenCalled();
    expect(s.log.filter((entry) => entry.startsWith('GET'))).toHaveLength(0);
  });

  it('keeps the request pending on a refused save and applies nothing on a refused read-back', async () => {
    const s = setup({ mode: 'create' });
    s.editor.type('title', { type: 'metadata', changes: { title: 'Refused save' } });

    const saving = s.editor.save();
    const postCall = await s.nextCall();
    postCall.resolve(
      reply(409, {
        code: 'conflict',
        message: 'wrong member',
        details: [{ field: 'member', message: 'mismatch' }]
      })
    );
    await saving;

    expect(leaveRefused).toHaveBeenCalledOnce();
    expect(s.editor.pending).toBe(true);
    expect(s.editor.message).toBeNull();
    expect(s.onCreated).not.toHaveBeenCalled();

    account.refused = false;
    const s2 = setup({ mode: 'create' });
    s2.editor.type('title', { type: 'metadata', changes: { title: 'New resume' } });
    const saving2 = s2.editor.save();
    const post2 = await s2.nextCall();
    s2.editor.type('title', { type: 'metadata', changes: { title: 'Typed while saving' } });
    post2.resolve(reply(201, { document: { id: NEW_DOC }, revision: { version: 1 } }));
    const read2 = await s2.nextCall();
    const draftBeforeRead = s2.editor.draft;
    // A separate request refused the session before the successful read-back arrived.
    account.refused = true;
    read2.resolve(reply(200, revisionView(1, created(), 'Server JD', NEW_DOC)));
    await saving2;

    expect(s2.editor.draft).toBe(draftBeforeRead);
    expect(s2.editor.draft.draft.metadata.title).toBe('Typed while saving');
    expect(s2.editor.draft.operation).toBe('create');
    expect(s2.editor.draft.baseVersion).toBeNull();
    expect(s2.editor.unread).toMatchObject({ documentId: NEW_DOC, version: 1 });
    expect(s2.editor.message).toBeNull();
    expect(s2.editor.status).toBe('');
    expect(s2.onSaveCallback).not.toHaveBeenCalled();
    expect(s2.onCreated).not.toHaveBeenCalled();
  });
});

describe('createEditorController editing, guards, and CHIT-115 seams', () => {
  it('merges typing under the same key and resets typingKey on applyAll, resetOverride, and step', () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'A' } });
    s.editor.type('title', { type: 'metadata', changes: { title: 'AB' } });
    expect(s.editor.typingKey).toBe('title');
    expect(s.editor.draft.past).toHaveLength(1);

    s.editor.useKeptJdText('Restored JD');
    expect(s.editor.typingKey).toBe('title');
    expect(s.editor.draft.draft.metadata.jdText).toBe('Restored JD');

    s.editor.resetOverride('headline');
    expect(s.editor.typingKey).toBeUndefined();

    s.editor.type('headline', { type: 'override', kind: 'headline', value: 'Custom' });
    s.editor.applyAll([{ type: 'move', sectionId: WORK, entryId: ROBOTICS, direction: 'down' }]);
    expect(s.editor.typingKey).toBeUndefined();

    s.editor.step(undo);
    expect(s.editor.typingKey).toBeUndefined();
    s.editor.step(redo);
    expect(s.editor.dirty).toBe(true);
  });

  it('focuses title when save is blocked by empty title, and pressSave respects exporting()', async () => {
    let isExporting = true;
    const s = setup({ mode: 'create', exporting: () => isExporting });
    s.editor.pressSave();
    expect(s.focusTitle).not.toHaveBeenCalled();

    isExporting = false;
    s.editor.pressSave();
    expect(s.editor.attempted).toBe(true);
    expect(s.editor.showErrors).toBe(true);
    expect(s.focusTitle).toHaveBeenCalledOnce();
    expect(s.dropExport).not.toHaveBeenCalled();
  });

  it('drops export when pressSave can save, and reports missing/conflict/rejected results', async () => {
    const s = setup();
    s.editor.type('title', { type: 'metadata', changes: { title: 'Valid' } });
    s.editor.pressSave();
    expect(s.dropExport).toHaveBeenCalledOnce();
    const call = await s.nextCall();
    call.resolve(
      reply(400, {
        code: 'invalid_input',
        message: 'bad request',
        details: [{ field: 'title', message: 'invalid' }]
      })
    );
    await vi.waitFor(() => expect(s.editor.busy).toBe(false));
    expect(s.editor.message?.kind).toBe('error');

    const conflictSave = s.editor.save();
    const call2 = await s.nextCall();
    call2.resolve(
      reply(409, {
        code: 'conflict',
        message: 'profile changed',
        details: [{ field: 'content.basics.contact', message: 'changed' }]
      })
    );
    await conflictSave;
    expect(s.onConflict).toHaveBeenCalledOnce();

    s.editor.change({ type: 'summaryVariant', id: 'gone' });
    expect(await s.editor.save()).toBeNull();
    expect(s.editor.message?.title).toBe('Not saved');
  });

  it('exposes CHIT-115 seam methods and navigates immediately on unchanged new resume save', async () => {
    const s = setup({ mode: 'copy' });
    const nextProfile = profile();
    s.editor.setLive(nextProfile);
    s.editor.flag([], []);
    s.editor.notify({ kind: 'warning', title: 'Heads up', body: 'Test' });
    expect(s.editor.live).toBe(nextProfile);
    expect(s.editor.message?.title).toBe('Heads up');

    const saving = s.editor.save();
    const call = await s.nextCall();
    call.resolve(reply(201, { document: { id: NEW_DOC }, revision: { version: 1 } }));
    await saving;

    expect(s.editor.leftFor).toBe(NEW_DOC);
    expect(s.editor.createdId()).toBe(NEW_DOC);
    expect(s.onCreated).toHaveBeenCalledWith(NEW_DOC);

    s.editor.close();
    expect(s.onClose).not.toHaveBeenCalled();
    expect(s.onCreated).toHaveBeenCalledTimes(2);
  });
});
