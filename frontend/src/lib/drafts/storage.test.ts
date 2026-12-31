import { describe, expect, it } from 'vitest';
import type { SaveBody } from '../editor/request-builder.ts';
import { fakeStorage } from './fake-storage.ts';
import {
  DraftSession,
  discardDraft,
  draftKeys,
  draftPrefix,
  dropRequest,
  newDraft,
  openDraft,
  randomId,
  restoreDraft,
  resumeUnconfirmed,
  scanDrafts,
  signOutKey,
  type StoredContent,
  type DraftSource,
  type TabContext
} from './storage.ts';

const metadata = { title: 'T', company: 'C', role: 'R', jdText: '' };
const content: StoredContent = {
  refreshContact: true,
  refreshIntroduction: true,
  sections: [
    {
      id: 's1',
      included: true,
      refreshTitle: true,
      entries: [
        { id: 'e1', included: true, refresh: true, highlightIds: [], fields: {}, highlights: {} }
      ]
    }
  ]
};
const append: DraftSource = {
  operation: 'append',
  document_id: 'doc',
  source_document_id: null,
  base_version: 1,
  expected_version: 1
};
const filter = { operation: 'append', documentId: 'doc' } as const;

function body(changes: Partial<SaveBody> = {}): SaveBody {
  return {
    request_key: 'k1',
    base_version: 1,
    expected_version: 1,
    title: 'T',
    company: 'C',
    role: 'R',
    content: { basics: { refresh_contact: false, refresh_introduction: false }, sections: [] },
    ...changes
  };
}

const request = { operation: 'append', target: 'doc', body: body() } as const;
const saved = { status: 200, data: { document: { id: 'doc' }, revision: { version: 2 } } };

function setup(source: DraftSource = append) {
  const storage = fakeStorage();
  const tabA: TabContext = { storage, userId: 'u1', writerTabId: 'tab-a' };
  const tabB: TabContext = { storage, userId: 'u1', writerTabId: 'tab-b' };
  const session = newDraft(tabA, source, { metadata, content });
  return { storage, tabA, tabB, session };
}

const keys = (context: TabContext) => draftKeys(context.storage!, context.userId);
const stored = (context: TabContext, session: DraftSession) =>
  JSON.parse(context.storage!.getItem(draftPrefix('u1') + session.record!.draft_id)!);

describe('randomId', () => {
  it('is 32 hex characters and never repeats', () => {
    const ids = new Set(Array.from({ length: 100 }, randomId));
    expect(ids.size).toBe(100);
    for (const id of ids) expect(id).toMatch(/^[0-9a-f]{32}$/);
  });
});

describe('writing', () => {
  it('stores nothing until the first edit, then the whole 10.7 record', () => {
    const { tabA, session } = setup();
    expect(keys(tabA)).toEqual([]);
    session.edit({ metadata, content });
    expect(stored(tabA, session)).toMatchObject({
      schema_version: 1,
      user_id: 'u1',
      writer_tab_id: 'tab-a',
      signout_epoch: null,
      operation: 'append',
      document_id: 'doc',
      draft_generation: 1,
      pending_request: null
    });
  });

  it('keeps two tabs on the same document on separate keys', () => {
    const { tabA, tabB, session } = setup();
    const other = newDraft(tabB, append, { metadata, content });
    session.edit({ metadata, content });
    other.edit({ metadata: { ...metadata, title: 'B' }, content });
    expect(keys(tabA)).toHaveLength(2);
    expect(stored(tabA, session).metadata.title).toBe('T');
    expect(stored(tabA, other).metadata.title).toBe('B');
  });

  it('forks when another tab owns the key it was about to write', () => {
    const { tabA, session } = setup();
    session.edit({ metadata, content });
    const id = session.record!.draft_id;
    const key = draftPrefix('u1') + id;
    const theirs = { ...session.record!, writer_tab_id: 'tab-z' };
    tabA.storage!.setItem(key, JSON.stringify(theirs));
    session.edit({ metadata, content });
    expect(session.record!.draft_id).not.toBe(id);
    expect(JSON.parse(tabA.storage!.getItem(key)!).writer_tab_id).toBe('tab-z');
    expect(keys(tabA)).toHaveLength(2);
  });

  it('forks on Open, copying the pending request and leaving the original', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    session.beginSave(request);
    const source = session.record!;
    const fork = openDraft(tabB, source.draft_id)!;
    expect(fork.record).toMatchObject({
      writer_tab_id: 'tab-b',
      pending_request: source.pending_request,
      recovered_from: { draft_id: source.draft_id, writer_tab_id: 'tab-a', draft_generation: 1 }
    });
    expect(fork.record!.draft_id).not.toBe(source.draft_id);
    expect(keys(tabA)).toHaveLength(2);
    fork.discard();
    expect(keys(tabA)).toEqual([draftPrefix('u1') + source.draft_id]);
    expect(openDraft(tabB, 'missing')).toBeNull();
  });
});

describe('recovery', () => {
  it('returns only this member’s drafts that match, newest first', () => {
    const { storage, tabA, session } = setup();
    session.edit({ metadata, content });
    const copy = newDraft(
      tabA,
      { ...append, operation: 'copy', document_id: null, source_document_id: 'doc' },
      { metadata, content }
    );
    copy.edit({ metadata, content });
    const create = newDraft(
      tabA,
      { ...append, operation: 'create', document_id: null, base_version: null },
      { metadata, content }
    );
    create.edit({ metadata, content });
    storage.setItem(draftPrefix('u1') + 'junk', '{');
    storage.setItem(draftPrefix('u1') + 'empty', 'null');
    const undated = { ...session.record!, draft_id: 'undated', updated_at: undefined };
    storage.setItem(draftPrefix('u1') + 'undated', JSON.stringify(undated));

    expect(scanDrafts(tabA, filter).map((r) => r.draft_id)).toEqual([session.record!.draft_id]);
    expect(scanDrafts(tabA, { operation: 'copy' })).toHaveLength(1);
    expect(scanDrafts(tabA, { operation: 'copy', sourceDocumentId: 'other' })).toEqual([]);
    expect(scanDrafts(tabA, { operation: 'create' })).toHaveLength(1);
    expect(scanDrafts({ ...tabA, userId: 'u2' }, filter)).toEqual([]);
    expect(openDraft({ ...tabA, userId: 'u2' }, session.record!.draft_id)).toBeNull();
    expect(scanDrafts({ ...tabA, storage: null }, filter)).toEqual([]);
  });

  it('keeps the epoch it checked, so a sign out during Open still wins', () => {
    const { storage, tabA, session } = setup();
    session.edit({ metadata, content });
    let reads = 0;
    const read = storage.getItem;
    storage.getItem = (key) => {
      const value = read(key);
      // The sign out lands right after Open has checked the marker.
      if (key === signOutKey('u1') && ++reads === 1) storage.setItem(key, '2');
      return value;
    };
    expect(openDraft(tabA, session.record!.draft_id)!.record).toBeNull();
    expect(keys(tabA)).toHaveLength(1);
  });

  it('deletes records from before the last sign out', () => {
    const { storage, tabA, session } = setup();
    session.edit({ metadata, content });
    const id = session.record!.draft_id;
    storage.setItem(signOutKey('u1'), '2');
    expect(openDraft(tabA, id)).toBeNull();
    expect(scanDrafts(tabA, filter)).toEqual([]);
    expect(keys(tabA)).toEqual([]);
  });

  it('discards one record', () => {
    const { tabA, session } = setup();
    session.edit({ metadata, content });
    expect(discardDraft(tabA, session.record!)).toBe(true);
    expect(keys(tabA)).toEqual([]);
  });

  it('keeps a record written since it was listed', () => {
    const { tabA, session } = setup();
    session.edit({ metadata, content });
    const listed = session.record!;
    session.edit({ metadata: { ...metadata, title: 'Typed since' }, content });
    expect(discardDraft(tabA, listed)).toBe(false);
    expect(keys(tabA)).toHaveLength(1);
  });

  it('opens only a record the editor can take, without forking a refused one', () => {
    const { tabA, session } = setup();
    session.edit({ metadata, content });
    const id = session.record!.draft_id;
    expect(openDraft(tabA, id, (record) => record.base_version === 99)).toBeNull();
    expect(keys(tabA)).toHaveLength(1);
    expect(openDraft(tabA, id, (record) => record.base_version === 1)).not.toBeNull();
  });
});

describe('pending request', () => {
  it('is replayed exactly until it settles', () => {
    const { tabA, session } = setup();
    session.edit({ metadata, content });
    const first = session.beginSave(request)!;
    session.edit({ metadata, content });
    const replay = session.beginSave({ ...request, body: body({ request_key: 'k2' }) })!;
    expect(replay.request).toEqual(first.request);
    expect(stored(tabA, session).pending_request).toEqual(first.request);
    expect(session.settle(first.attemptId, saved)).toBe('ignored');
    expect(session.settle(replay.attemptId, saved)).toBe('saved');
  });

  it.each([
    ['a lost response', { status: null }],
    ['a server error', { status: 503 }],
    ['an ended session', { status: 401 }],
    [
      'the password gate',
      {
        status: 403,
        error: { code: 'forbidden', message: '', details: [{ field: 'must_change_password' }] }
      }
    ],
    [
      'a member mismatch',
      { status: 409, error: { code: 'conflict', message: '', details: [{ field: 'member' }] } }
    ]
  ])('survives %s', (_, outcome) => {
    const { tabA, session } = setup();
    const { attemptId } = session.beginSave(request)!;
    expect(session.settle(attemptId, outcome as never)).toBe('retained');
    expect(stored(tabA, session).pending_request).not.toBeNull();
  });

  it.each([400, 403, 404, 409])('is cleared by another %i, keeping the draft', (status) => {
    const { tabA, session } = setup();
    const { attemptId } = session.beginSave(request)!;
    expect(session.settle(attemptId, { status })).toBe('rejected');
    expect(stored(tabA, session).pending_request).toBeNull();
    expect(session.settle(attemptId, saved)).toBe('ignored');
  });

  it('removes a cleanly saved draft and moves to the revision that was created', () => {
    const create = {
      ...append,
      operation: 'create',
      document_id: null,
      base_version: null
    } as const;
    const { tabA, session } = setup(create);
    const { attemptId } = session.beginSave({ operation: 'create', target: '', body: body() })!;
    session.settle(attemptId, {
      status: 201,
      data: { document: { id: 'new' }, revision: { version: 1 } }
    });
    expect(keys(tabA)).toEqual([]);
    expect(session.record).toMatchObject({
      operation: 'append',
      document_id: 'new',
      source_document_id: null,
      base_version: 1,
      expected_version: 1
    });
  });

  it('keeps edits typed while the save was in flight', () => {
    const { tabA, session } = setup();
    const { attemptId } = session.beginSave(request)!;
    session.edit({ metadata, content });
    session.settle(attemptId, saved);
    expect(stored(tabA, session)).toMatchObject({
      base_version: 2,
      expected_version: 2,
      pending_request: null,
      content: { refreshContact: true }
    });
  });

  it('keeps a stale save’s unsaved job description', () => {
    const { tabA, session } = setup();
    const jd = { ...metadata, jdText: 'new text' };
    session.edit({ metadata: jd, content, expected_version: 3 });
    const { attemptId } = session.beginSave({
      ...request,
      body: body({ expected_version: 3 }),
      unsaved_jd_text: true
    })!;
    session.settle(attemptId, {
      status: 200,
      data: { document: { id: 'doc' }, revision: { version: 4 } }
    });
    expect(stored(tabA, session)).toMatchObject({
      base_version: 4,
      expected_version: 4,
      metadata: jd,
      content: {
        refreshContact: false,
        refreshIntroduction: false,
        sections: [{ refreshTitle: false, entries: [{ refresh: false }] }]
      }
    });
  });

  it('removes the recovered original after a clean save, unless its tab changed it', () => {
    for (const changed of [false, true]) {
      const { tabA, tabB, session } = setup();
      session.edit({ metadata, content });
      const fork = openDraft(tabB, session.record!.draft_id)!;
      if (changed) session.edit({ metadata, content });
      const { attemptId } = fork.beginSave(request)!;
      fork.settle(attemptId, saved);
      expect(keys(tabA)).toHaveLength(changed ? 1 : 0);
    }
  });

  it.each(['is still pending', 'was rejected'])(
    'keeps the recovered original once its tab starts a save that %s',
    (state) => {
      const { tabA, tabB, session } = setup();
      session.edit({ metadata, content });
      const fork = openDraft(tabB, session.record!.draft_id)!;
      const theirs = session.beginSave(request)!;
      if (state === 'was rejected') session.settle(theirs.attemptId, { status: 400 });
      const { attemptId } = fork.beginSave(request)!;
      fork.settle(attemptId, saved);
      expect(keys(tabA)).toEqual([draftPrefix('u1') + session.record!.draft_id]);
    }
  );

  it('after a clean save, starts no draft until something changes', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    const originalId = session.record!.draft_id;
    const fork = openDraft(tabB, originalId)!;
    const forkId = fork.record!.draft_id;
    const { attemptId } = fork.beginSave(request)!;
    fork.settle(attemptId, saved);
    expect(fork.record!.recovered_from).toBeUndefined();

    fork.edit({ metadata, content });
    expect(keys(tabA)).toEqual([]);

    fork.edit({ metadata: { ...metadata, title: 'next' }, content });
    expect(fork.record!.draft_id).not.toBe(forkId);
    expect(keys(tabA)).toHaveLength(1);
    expect(stored(tabA, fork).recovered_from).toBeUndefined();
    // Edits made after that keep the same draft.
    const nextId = fork.record!.draft_id;
    fork.edit({ metadata, content });
    expect(fork.record!.draft_id).toBe(nextId);
    expect(keys(tabA)).toHaveLength(1);
  });

  it('after a clean save, a second save cannot delete the original', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    const original = stored(tabA, session);
    const fork = openDraft(tabB, session.record!.draft_id)!;
    const first = fork.beginSave(request)!;
    fork.settle(first.attemptId, saved);
    const key = draftPrefix('u1') + original.draft_id;
    tabA.storage!.setItem(key, JSON.stringify(original));
    const second = fork.beginSave(request)!;
    fork.settle(second.attemptId, saved);
    expect(keys(tabA)).toEqual([key]);
  });

  it('ignores a response that arrives after discard', () => {
    const { tabA, session } = setup();
    const { attemptId } = session.beginSave(request)!;
    session.discard();
    expect(session.settle(attemptId, saved)).toBe('ignored');
    session.edit({ metadata, content });
    expect(session.beginSave(request)).toBeNull();
    expect(keys(tabA)).toEqual([]);
  });
});

describe('blocked or full storage', () => {
  it.each(['QuotaExceededError', 'SecurityError'])(
    'keeps the draft in memory and evicts nothing on %s',
    (name) => {
      const { storage, tabA, tabB, session } = setup();
      newDraft(tabB, append, { metadata, content }).edit({ metadata, content });
      const before = storage.snapshot();
      storage.fail('setItem', name);
      session.edit({ metadata: { ...metadata, title: 'kept' }, content });
      expect(session.autosaveUnavailable).toBe(true);
      expect(session.record!.metadata.title).toBe('kept');
      const { attemptId } = session.beginSave(request)!;
      expect(session.record!.pending_request).not.toBeNull();
      expect(storage.snapshot()).toEqual(before);
      expect(session.settle(attemptId, { status: null })).toBe('retained');

      storage.fail('setItem', null);
      session.edit({ metadata, content });
      expect(session.autosaveUnavailable).toBe(false);
      expect(keys(tabA)).toHaveLength(2);
    }
  );

  it('works with no storage at all', () => {
    const session = newDraft({ storage: null, userId: 'u1' }, append, { metadata, content });
    const { attemptId } = session.beginSave(request)!;
    expect(session.autosaveUnavailable).toBe(true);
    expect(session.settle(attemptId, saved)).toBe('saved');
    session.discard();
    expect(session.record).toBeNull();
  });

  it('survives storage that refuses every read', () => {
    const { storage, tabA, session } = setup();
    session.edit({ metadata, content });
    const id = session.record!.draft_id;
    storage.fail('getItem', 'SecurityError');
    session.edit({ metadata, content });
    expect(session.autosaveUnavailable).toBe(true);
    expect(session.record!.draft_generation).toBe(2);
    expect(scanDrafts(tabA, filter)).toEqual([]);
    expect(openDraft(tabA, id)).toBeNull();
    expect(newDraft(tabA, append, { metadata, content }).record!.signout_epoch).toBeNull();
    storage.fail('removeItem', 'SecurityError');
    expect(discardDraft(tabA, { ...session.record!, draft_id: id })).toBe(true);
    session.discard();
    expect(session.record).toBeNull();
  });

  it('does not swallow other errors', () => {
    const { storage, session } = setup();
    storage.fail('setItem', 'DataCloneError');
    expect(() => session.edit({ metadata, content })).toThrow();
  });
});

describe('copies of one create or copy request', () => {
  const copy: DraftSource = {
    operation: 'copy',
    document_id: null,
    source_document_id: 'doc',
    base_version: 1,
    expected_version: null
  };
  const sent = { operation: 'copy', target: 'doc', body: body() } as const;
  const created = { status: 201, data: { document: { id: 'new' }, revision: { version: 1 } } };

  // A save that was never answered, resumed twice.
  function resumedTwice(source = copy) {
    const context = setup(source);
    context.session.beginSave(sent);
    const first = openDraft(context.tabB, context.session.record!.draft_id)!;
    const second = openDraft(context.tabB, first.record!.draft_id)!;
    expect(keys(context.tabA)).toHaveLength(3);
    return { ...context, second };
  }

  it.each([
    { name: 'saved', outcome: created, left: 0 },
    { name: 'refused', outcome: { status: 400 }, left: 1 }
  ])('are removed once the request is $name', ({ outcome, left }) => {
    const { tabA, second } = resumedTwice();
    const { attemptId } = second.beginSave(sent)!;
    second.settle(attemptId, outcome);
    expect(keys(tabA)).toHaveLength(left);
  });

  it('are kept while the reply is unknown', () => {
    const { tabA, second } = resumedTwice();
    const { attemptId } = second.beginSave(sent)!;
    second.settle(attemptId, { status: null });
    expect(keys(tabA)).toHaveLength(3);
  });

  it('keep the one edited since the request was built', () => {
    const context = setup(copy);
    context.session.beginSave(sent);
    const resumed = openDraft(context.tabB, context.session.record!.draft_id)!;
    context.session.edit({ metadata: { ...metadata, title: 'Newer' }, content });
    const { attemptId } = resumed.beginSave(sent)!;
    resumed.settle(attemptId, created);
    expect(keys(context.tabA)).toEqual([draftPrefix('u1') + context.session.record!.draft_id]);
  });

  it('are all removed on Discard', () => {
    const { tabA, tabB, session, second } = resumedTwice();
    session.edit({ metadata: { ...metadata, title: 'Newer' }, content });
    second.discard();
    dropRequest(tabB, 'k1');
    expect(keys(tabA)).toEqual([]);
  });
});

describe('Discard my draft after a stale save', () => {
  it('removes the fork and the original it was recovered from', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    const fork = openDraft(tabB, session.record!.draft_id)!;
    expect(keys(tabA)).toHaveLength(2);
    fork.discardWithOriginal();
    expect(keys(tabA)).toEqual([]);
    expect(fork.record).toBeNull();
  });

  it('keeps an original its tab has written since Open', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    const originalId = session.record!.draft_id;
    const fork = openDraft(tabB, originalId)!;
    session.edit({ metadata: { ...metadata, title: 'later' }, content });
    fork.discardWithOriginal();
    expect(keys(tabA)).toEqual([draftPrefix('u1') + originalId]);
  });
});

describe('the job description an append was opened with', () => {
  it('is stored with the draft and carried to a fork, without counting as an edit', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content, opened_jd_text: 'Old' });
    const fork = openDraft(tabB, session.record!.draft_id)!;
    expect(stored(tabA, fork).opened_jd_text).toBe('Old');

    const { attemptId } = fork.beginSave(request)!;
    fork.settle(attemptId, saved);
    fork.edit({ metadata, content, opened_jd_text: 'New' });
    expect(keys(tabA)).toEqual([]);
  });
});

describe('recovering over another tab', () => {
  const copy: DraftSource = {
    ...append,
    operation: 'copy',
    document_id: null,
    source_document_id: 'doc'
  };
  const sent = { operation: 'copy', target: 'doc', body: body() } as const;

  it('keeps the original while its job description is not part of a save', () => {
    const { tabA, session } = setup();
    session.edit({ metadata: { ...metadata, jdText: 'Old notes' }, content });
    const original = session.record!.draft_id;
    const fork = openDraft(tabA, original)!;
    fork.keptJdText = 'Old notes';
    fork.edit({ metadata, content });
    fork.settle(fork.beginSave(request)!.attemptId, saved);
    expect(keys(tabA)).toEqual([draftPrefix('u1') + original]);
  });

  it('drops the original once that job description is saved', () => {
    const { tabA, session } = setup();
    session.edit({ metadata: { ...metadata, jdText: 'Old notes' }, content });
    const fork = openDraft(tabA, session.record!.draft_id)!;
    fork.keptJdText = 'Old notes';
    const withNotes = { ...request, body: body({ jd_text: 'Old notes' }) };
    fork.settle(fork.beginSave(withNotes)!.attemptId, saved);
    expect(keys(tabA)).toEqual([]);
  });

  it('resumes an unanswered copy', () => {
    const { tabA } = setup();
    const session = newDraft(tabA, copy, { metadata, content });
    session.beginSave(sent);
    expect(resumeUnconfirmed(tabA, 'doc', 1).session).not.toBeNull();
  });

  it('does not resume a copy another tab settles between the lookup and the fork', () => {
    const { storage, tabA } = setup();
    const session = newDraft(tabA, copy, { metadata, content });
    session.beginSave(sent);
    const id = session.record!.draft_id;
    const key = draftPrefix('u1') + id;
    const read = storage.getItem;
    let reads = 0;
    storage.getItem = (asked) => {
      const value = read(asked);
      if (asked === key && ++reads === 1) {
        const record = { ...JSON.parse(value!), operation: 'append', pending_request: null };
        storage.setItem(key, JSON.stringify({ ...record, document_id: 'new', base_version: 1 }));
      }
      return value;
    };
    expect(resumeUnconfirmed(tabA, 'doc', 1)).toEqual({ session: null, moved: true });
    expect(keys(tabA)).toEqual([key]);
  });
});

describe('theme overrides and template version', () => {
  const opened = {
    metadata,
    ...content,
    themeOverrides: { colors: { accent: '#1e3a5f' } },
    templateVersion: 1
  };

  it('round-trips both through a reload', () => {
    const { tabA, tabB, session } = setup();
    const themed = { ...content, themeOverrides: {}, templateVersion: 2 };
    session.edit({ metadata, content: themed });

    const reopened = openDraft(tabB, keys(tabA)[0].slice(draftPrefix('u1').length))!;

    expect(restoreDraft(opened, reopened.record!.content, metadata)).toEqual({
      metadata,
      ...themed
    });
  });

  it('keeps the opened values for a draft stored without them', () => {
    const { tabA, tabB, session } = setup();
    session.edit({ metadata, content });
    const reopened = openDraft(tabB, keys(tabA)[0].slice(draftPrefix('u1').length))!;
    const fresh = { metadata, ...content, themeOverrides: {} };

    const onFresh = restoreDraft(fresh, reopened.record!.content, metadata);

    expect(onFresh.themeOverrides).toEqual({});
    expect(onFresh.templateVersion).toBeUndefined();
    expect(restoreDraft(opened, reopened.record!.content, metadata)).toEqual(opened);
  });
});
