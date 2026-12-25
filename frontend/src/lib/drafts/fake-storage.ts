// Test double for localStorage that can be told to refuse a method. Imported by tests only.
import type { DraftStorage } from './storage.ts';

type Method = 'getItem' | 'setItem' | 'removeItem';

export function fakeStorage() {
  const items = new Map<string, string>();
  const failures = new Map<Method, string>();
  const hooks: { afterSet?: (key: string) => void } = {};
  const guard = (method: Method) => {
    const name = failures.get(method);
    if (name) throw new DOMException(method, name);
  };
  const storage = {
    get length() {
      return items.size;
    },
    key: (index: number): string | null => [...items.keys()][index] ?? null,
    getItem(key: string) {
      guard('getItem');
      return items.get(key) ?? null;
    },
    setItem(key: string, value: string) {
      guard('setItem');
      items.set(key, value);
      hooks.afterSet?.(key);
    },
    removeItem(key: string) {
      guard('removeItem');
      items.delete(key);
    }
  } satisfies DraftStorage;
  return Object.assign(storage, {
    hooks,
    fail(method: Method, name: string | null) {
      if (name) failures.set(method, name);
      else failures.delete(method);
    },
    snapshot: () => Object.fromEntries(items)
  });
}
