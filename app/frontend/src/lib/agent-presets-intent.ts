/**
 * One-shot preset-management actions layered over a named preset address.
 * The section takes the intent on mount, and live while it is already open.
 * Nothing here writes — the section's own forms and confirm do.
 */
export type PresetsIntent = {
  action: "duplicate" | "rename" | "delete";
  name: string;
};

let pending: PresetsIntent | null = null;
const listeners = new Set<() => void>();

export function requestPresetsIntent(intent: PresetsIntent): void {
  pending = intent;
  for (const l of [...listeners]) l();
}

/** A mounted editor can only consume an intent for its own place. */
export function takePresetsIntent(name?: string): PresetsIntent | null {
  if (name !== undefined && pending?.name !== name) return null;
  const taken = pending;
  pending = null;
  return taken;
}

/** Settings may leave the place before the Agents panel has loaded. */
export function discardPresetsIntentOutside(name: string | undefined): void {
  if (pending?.name !== name) pending = null;
}

/** Called after an intent is requested; returns an unsubscribe. */
export function onPresetsIntent(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Test seam. */
export function resetPresetsIntent(): void {
  pending = null;
  listeners.clear();
}
