import { describe, expect, it } from 'vitest';
import { fakeStorage } from './fake-storage.ts';
import { hasUnsavedDrafts, signOutDrafts, watchSignOut, type AuthEnvironment } from './signout.ts';
import {
  draftKeys,
  newDraft,
  signOutKey,
  type StoredContent,
  type DraftSource
} from './storage.ts';

const metadata = { title: 'T', company: '', role: '', jdText: '' };
const content: StoredContent = {
  refreshContact: false,
  refreshIntroduction: false,
  sections: []
};
const source: DraftSource = {
  operation: 'create',
  document_id: null,
  source_document_id: null,
  base_version: null,
  expected_version: null
};

// Channels deliver to every other open channel, synchronously.
function fakeEnvironment() {
  const channels = new Set<(data: unknown) => void>();
  const events = new EventTarget();
  const environment: AuthEnvironment = {
    events,
    createChannel: () => {
      let listener: ((data: unknown) => void) | null = null;
      return {
        postMessage: (data) => [...channels].forEach((deliver) => deliver(data)),
        addEventListener: (_, handler) => {
          listener = (data) => handler({ data });
          channels.add(listener);
        },
        close: () => {
          if (listener) channels.delete(listener);
        }
      };
    }
  };
  const storageEvent = (key: string) =>
    events.dispatchEvent(Object.assign(new Event('storage'), { key }));
  return { environment, storageEvent };
}

function setup() {
  const storage = fakeStorage();
  const tab = { storage, userId: 'u1', writerTabId: 'tab-a' };
  const session = newDraft(tab, source, { metadata, content });
  session.edit({ metadata, content });
  const other = newDraft({ ...tab, userId: 'u11' }, source, { metadata, content });
  other.edit({ metadata, content });
  return { storage, tab, session, ...fakeEnvironment() };
}

describe('hasUnsavedDrafts', () => {
  it('sees only this member’s draft keys', () => {
    const { storage } = setup();
    expect(hasUnsavedDrafts(storage, 'u1')).toBe(true);
    expect(hasUnsavedDrafts(storage, 'u2')).toBe(false);
    expect(hasUnsavedDrafts(null, 'u1')).toBe(false);
    storage.key = () => {
      throw new DOMException('key', 'SecurityError');
    };
    expect(hasUnsavedDrafts(storage, 'u1')).toBe(false);
  });
});

describe('signOutDrafts', () => {
  it('removes this member’s drafts, leaves another’s and moves the marker forward', () => {
    const { storage, environment } = setup();
    signOutDrafts(storage, 'u1', environment);
    expect(draftKeys(storage, 'u1')).toEqual([]);
    expect(draftKeys(storage, 'u11')).toHaveLength(1);
    const first = Number(storage.getItem(signOutKey('u1')));
    signOutDrafts(storage, 'u1', environment);
    expect(Number(storage.getItem(signOutKey('u1')))).toBeGreaterThan(first);
  });

  it('clears a listening tab before touching storage', () => {
    const { storage, session, environment } = setup();
    let keysAtSignal = 0;
    watchSignOut(
      'u1',
      () => {
        keysAtSignal = draftKeys(storage, 'u1').length;
        session.discard();
      },
      environment
    );
    signOutDrafts(storage, 'u1', environment);
    expect(keysAtSignal).toBe(1);
    expect(session.record).toBeNull();
  });

  it('still leaves no draft when writing the marker throws QuotaExceededError', () => {
    const { storage, session, environment } = setup();
    watchSignOut('u1', () => session.discard(), environment);
    storage.fail('setItem', 'QuotaExceededError');
    signOutDrafts(storage, 'u1', environment);
    storage.fail('setItem', null);
    session.edit({ metadata, content });
    expect(session.record).toBeNull();
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('removes a key the sweep could not see yet, once the writing tab hears', () => {
    // Chromium shares localStorage between tabs late, so a sweep can miss a fresh write.
    const { storage, session, environment } = setup();
    const unseen = storage.key;
    storage.key = () => null;
    watchSignOut('u1', () => session.discard(), environment);
    signOutDrafts(storage, 'u1', environment);
    storage.key = unseen;
    expect(session.record).toBeNull();
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('removes its own missed key when it notices the sign out itself', () => {
    const { storage, session, environment } = setup();
    const unseen = storage.key;
    storage.key = () => null;
    signOutDrafts(storage, 'u1', environment);
    storage.key = unseen;
    session.edit({ metadata, content });
    expect(session.record).toBeNull();
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('stops a tab that missed the broadcast from writing afterwards', () => {
    const { storage, session, environment } = setup();
    signOutDrafts(storage, 'u1', environment);
    session.edit({ metadata, content });
    expect(session.record).toBeNull();
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('undoes a write that a sign out overtook', () => {
    const { storage, session, environment } = setup();
    storage.hooks.afterSet = (key) => {
      if (!key.startsWith('chitragupta.draft.u1.')) return;
      storage.hooks.afterSet = undefined;
      signOutDrafts(storage, 'u1', environment);
      // The write lands after both sweeps.
      storage.setItem(key, '{}');
    };
    session.edit({ metadata, content });
    expect(session.record).toBeNull();
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('ignores a save response that arrives after sign out', () => {
    const { storage, session, environment } = setup();
    const { attemptId } = session.beginSave({
      operation: 'create',
      target: '',
      body: {} as never
    })!;
    signOutDrafts(storage, 'u1', environment);
    expect(session.settle(attemptId, { status: 400 })).toBe('ignored');
    expect(draftKeys(storage, 'u1')).toEqual([]);
  });

  it('still signals other tabs when storage is blocked', () => {
    const { storage, session, environment } = setup();
    watchSignOut('u1', () => session.discard(), environment);
    signOutDrafts(null, 'u1', environment);
    expect(session.record).toBeNull();
    storage.fail('getItem', 'SecurityError');
    storage.fail('removeItem', 'SecurityError');
    expect(() => signOutDrafts(storage, 'u1', environment)).not.toThrow();
  });
});

describe('watchSignOut', () => {
  it('reacts to this member’s signal or marker only, until unsubscribed', () => {
    const { environment, storageEvent } = setup();
    let calls = 0;
    const stop = watchSignOut('u1', () => calls++, environment);
    const sender = environment.createChannel();
    sender.postMessage(null);
    sender.postMessage({ type: 'signout', userId: 'u2' });
    storageEvent(signOutKey('u2'));
    expect(calls).toBe(0);
    storageEvent(signOutKey('u1'));
    sender.postMessage({ type: 'signout', userId: 'u1' });
    expect(calls).toBe(2);
    stop();
    storageEvent(signOutKey('u1'));
    sender.postMessage({ type: 'signout', userId: 'u1' });
    expect(calls).toBe(2);
  });
});
