type Listener = (value?: string) => void;

const subscribers = new Map<string, Set<Listener>>();

/** Native storage events only reach other documents. Publish writes within this view here. */
export function notifyLocalStorageKey(key: string, value?: string): void {
  subscribers.get(key)?.forEach((listener) => listener(value));
}

/** An update without a value tells the listener to reread storage. */
export function subscribeLocalStorageKey(key: string, listener: Listener): () => void {
  const listeners = subscribers.get(key) ?? new Set<Listener>();
  subscribers.set(key, listeners);
  listeners.add(listener);

  const onStorage = (event: StorageEvent) => {
    if (event.key === key) listener();
  };
  if (typeof window !== "undefined") window.addEventListener("storage", onStorage);

  return () => {
    if (listeners.delete(listener) && listeners.size === 0) subscribers.delete(key);
    if (typeof window !== "undefined") window.removeEventListener("storage", onStorage);
  };
}
