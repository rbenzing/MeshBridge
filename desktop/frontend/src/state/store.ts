// Minimal external store (docs/ux/07 §4.1): module singletons read in components with useStore.
import { useCallback, useSyncExternalStore } from 'react';

export type Store<T> = {
  get: () => T;
  set: (update: (value: T) => T) => void;
  subscribe: (listener: () => void) => () => void;
};

export function createStore<T>(initial: T): Store<T> {
  let value = initial;
  const listeners = new Set<() => void>();
  return {
    get: () => value,
    set: (update) => {
      const next = update(value);
      if (Object.is(next, value)) return;
      value = next;
      for (const l of [...listeners]) l();
    },
    subscribe: (listener) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

/** Re-renders when the selected part changes; the selector must return a stable value for unchanged state. */
export function useStore<T, S>(store: Store<T>, select: (value: T) => S): S {
  const get = useCallback(() => select(store.get()), [store, select]);
  return useSyncExternalStore(store.subscribe, get, get);
}
