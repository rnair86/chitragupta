// Explicit sign out and the draft tabs that must hear about it (rest-routes.md 10.7). An expired
// session never comes here, so its drafts stay for the next sign in.
import {
  discardPageDrafts,
  draftKeys,
  hasUnstoredDraft,
  ignoreBlocked,
  pageDrafts,
  signOutKey,
  type DraftStorage,
  type PageDrafts
} from './storage.ts';

export type AuthChannel = {
  postMessage(message: unknown): void;
  addEventListener(type: 'message', listener: (event: { data: unknown }) => void): void;
  close(): void;
};

export type AuthEnvironment = {
  createChannel: () => AuthChannel;
  // The window, for the storage event that backs up the broadcast.
  events: Pick<EventTarget, 'addEventListener' | 'removeEventListener'>;
};

const browserEnvironment = (): AuthEnvironment => ({
  createChannel: () => new BroadcastChannel('chitragupta.auth'),
  events: window
});

// Calls onSignOut when the member signs out in any tab. A tab with a draft calls its discard()
// there. Returns the unsubscribe.
export function watchSignOut(
  userId: string,
  onSignOut: () => void,
  environment: AuthEnvironment = browserEnvironment()
): () => void {
  const channel = environment.createChannel();
  channel.addEventListener('message', ({ data }) => {
    const message = data as { type?: unknown; userId?: unknown } | null;
    if (message?.type === 'signout' && message.userId === userId) onSignOut();
  });
  const onStorage = (event: Event) => {
    if ((event as StorageEvent).key === signOutKey(userId)) onSignOut();
  };
  environment.events.addEventListener('storage', onStorage);
  return () => {
    channel.close();
    environment.events.removeEventListener('storage', onStorage);
  };
}

export function hasUnsavedDrafts(
  storage: DraftStorage | null,
  userId: string,
  page: PageDrafts = pageDrafts
): boolean {
  if (hasUnstoredDraft(userId, page)) return true;
  if (!storage) return false;
  try {
    return draftKeys(storage, userId).length > 0;
  } catch (error) {
    ignoreBlocked(error);
    return false;
  }
}

// The broadcast only reaches open tabs sooner. The sweeps and the marker must run without it.
function broadcast(userId: string, environment: AuthEnvironment): void {
  try {
    const channel = environment.createChannel();
    channel.postMessage({ type: 'signout', userId });
    channel.close();
  } catch (error) {
    console.warn('Could not tell other tabs about the sign out', error);
  }
}

function attempt(action: () => void): void {
  try {
    action();
  } catch (error) {
    ignoreBlocked(error);
  }
}

// The order matters: tabs stop writing, the drafts go, the marker moves so a late write undoes
// itself, and a second sweep takes whatever landed in between.
export function signOutDrafts(
  storage: DraftStorage | null,
  userId: string,
  environment: AuthEnvironment = browserEnvironment(),
  page: PageDrafts = pageDrafts
): void {
  broadcast(userId, environment);
  discardPageDrafts(userId, page);
  if (!storage) return;
  const sweep = () =>
    attempt(() => draftKeys(storage, userId).forEach((key) => storage.removeItem(key)));
  sweep();
  attempt(() => {
    const previous = Number(storage.getItem(signOutKey(userId)) ?? 0);
    storage.setItem(signOutKey(userId), String(Math.max(Date.now(), previous + 1)));
  });
  sweep();
}
