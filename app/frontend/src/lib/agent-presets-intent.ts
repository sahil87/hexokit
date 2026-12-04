/**
 * One-shot actions in Settings > Agents. A mounted section can take its
 * intent immediately, or take it when navigation opens the tab.
 */
export type PresetsIntent = {
  action: "duplicate" | "rename" | "delete";
  name: string;
};

export type AgentSettingsIntent = PresetsIntent | { action: "refresh-models" };

let pending: AgentSettingsIntent | null = null;
const listeners = new Set<() => void>();

export function requestPresetsIntent(intent: AgentSettingsIntent): void {
  pending = intent;
  for (const l of [...listeners]) l();
}

/** A mounted editor can only consume an intent for its own place. */
export function takePresetsIntent(name?: string): PresetsIntent | null {
  if (!pending || pending.action === "refresh-models" || (name !== undefined && pending.name !== name)) return null;
  const taken = pending;
  pending = null;
  return taken;
}

export function takeModelsRefreshIntent(): boolean {
  if (pending?.action !== "refresh-models") return false;
  pending = null;
  return true;
}

/** Settings may leave the place before the Agents panel has loaded. */
export function discardPresetsIntentOutside(name: string | undefined, onAgentsTab = false): void {
  if (!pending) return;
  if (pending.action === "refresh-models" ? !onAgentsTab : pending.name !== name) pending = null;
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
