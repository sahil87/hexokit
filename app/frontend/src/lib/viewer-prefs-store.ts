import { useSyncExternalStore } from "react";
import { canUseShellPrefs, getShellViewerPrefs, hasShellViewerSeed, onShellViewerPrefsChange, seedShellViewerPrefs, setShellViewerPref } from "./shell";
import { cacheViewerPrefs, readViewerSeed } from "./viewer-prefs-cache";
import { sameViewerShortcuts, type ViewerPrefs, type ViewerPrefKey, type ViewerPrefValue, type ViewerShortcuts } from "./viewer-prefs";

type Snapshot = {
  confirmed: ViewerPrefs | null;
  effective: ViewerPrefs;
  broadcastCount: number;
  shortcutsLoading: boolean;
};

type Edit = {
  projection: ViewerPrefs;
  send: () => Promise<boolean>;
};

const EMPTY: Snapshot = { confirmed: null, effective: {}, broadcastCount: 0, shortcutsLoading: false };
let snapshot = EMPTY;
let confirmed: ViewerPrefs | null = null;
let broadcastCount = 0;
let probing = false;
let maySupportViewer = false;
let seedProjection: ViewerPrefs = {};
let disconnect: (() => void) | undefined;
const listeners = new Set<() => void>();
const edits = new Map<ViewerPrefKey, Edit>();
let pendingBrowserDismissal: (() => void) | undefined;

export function getViewerPrefsSnapshot(): Snapshot {
  return snapshot;
}

function publish(): void {
  const effective = { ...seedProjection, ...confirmed };
  for (const edit of edits.values()) Object.assign(effective, edit.projection);
  snapshot = {
    confirmed, effective, broadcastCount,
    shortcutsLoading: (probing && (maySupportViewer || confirmed !== null)) ||
      (seedProjection.shortcuts !== undefined && confirmed?.shortcuts === undefined),
  };
  for (const listener of listeners) listener();
}

function receive(prefs: ViewerPrefs): void {
  const previousShortcuts = confirmed?.shortcuts;
  const shortcutsChanged = !sameViewerShortcuts(previousShortcuts, prefs.shortcuts);
  confirmed = !shortcutsChanged && previousShortcuts ? { ...prefs, shortcuts: previousShortcuts } : prefs;
  cacheViewerPrefs(prefs, shortcutsChanged);
  publish();
}

async function sendEdit(key: ViewerPrefKey, edit: Edit): Promise<boolean> {
  // Main sends the confirmed snapshot before acknowledging a write. Keep the
  // latest local edit visible while earlier broadcasts are still in flight.
  const accepted = await edit.send();
  if (edits.get(key) === edit) {
    edits.delete(key);
    publish();
  }
  return accepted;
}

function connect(): () => void {
  if (!canUseShellPrefs()) return () => {};
  probing = true;
  maySupportViewer = hasShellViewerSeed();
  publish();
  let active = true;
  const cached = readViewerSeed();
  const dispose = onShellViewerPrefsChange((prefs) => {
    if (!active) return;
    if (probing) seedProjection = cached;
    broadcastCount++;
    receive(prefs);
  });
  void getShellViewerPrefs().then((initial) => {
    if (!active) return;
    probing = false;
    // A broadcast received during get is already newer than the reply.
    const current = confirmed ?? initial;
    if (current === null) {
      edits.clear();
      pendingBrowserDismissal?.();
      pendingBrowserDismissal = undefined;
      publish();
      return;
    }
    pendingBrowserDismissal = undefined;
    const seed = Object.fromEntries(
      Object.entries(cached).filter(([key]) => !Object.hasOwn(current, key)),
    );
    seedProjection = seed;
    receive(current);
    if (Object.keys(seed).length > 0) {
      void seedShellViewerPrefs(seed).then(() => {
        if (!active) return;
        seedProjection = {};
        publish();
      });
    }
    for (const [key, edit] of edits) void sendEdit(key, edit);
  });
  return () => {
    active = false;
    dispose();
  };
}

export function subscribeViewerPrefs(listener: () => void): () => void {
  listeners.add(listener);
  disconnect ??= connect();
  return () => {
    listeners.delete(listener);
    if (listeners.size !== 0) return;
    disconnect?.();
    disconnect = undefined;
    probing = false;
    maySupportViewer = false;
    confirmed = null;
    broadcastCount = 0;
    snapshot = EMPTY;
    seedProjection = {};
    edits.clear();
    pendingBrowserDismissal = undefined;
  };
}

export function useViewerPrefs(): Snapshot {
  return useSyncExternalStore(subscribeViewerPrefs, getViewerPrefsSnapshot, () => EMPTY);
}

export function writeViewerPref<K extends Exclude<ViewerPrefKey, "shortcuts">>(
  key: K,
  value: ViewerPrefValue<K>,
  useLocal: () => void,
): void {
  if (key === "sidebarOpen") pendingBrowserDismissal = undefined;
  if (confirmed === null) {
    // Persist the legacy value immediately even while capability detection is pending.
    useLocal();
    if (!probing) return;
  }
  const projection: ViewerPrefs = {};
  projection[key] = value;
  const edit = { projection, send: () => setShellViewerPref(key, value) };
  edits.set(key, edit);
  publish();
  if (!probing) void sendEdit(key, edit);
}

export async function persistViewerShortcuts(shortcuts: ViewerShortcuts): Promise<boolean> {
  const previous = confirmed?.shortcuts;
  const accepted = await setShellViewerPref("shortcuts", shortcuts);
  // Main normally broadcasts before acknowledging. If the acknowledgement
  // arrives first, it also confirms this write. Keep any newer shortcut snapshot.
  if (accepted && confirmed && confirmed.shortcuts === previous) {
    receive({ ...confirmed, shortcuts });
  }
  return accepted;
}

/** Automatic drawer dismissals are transient once the shell reports viewer prefs. */
export function writeBrowserViewerPref(useLocal: () => void): void {
  if (confirmed !== null) return;
  if (probing && maySupportViewer) pendingBrowserDismissal = useLocal;
  else useLocal();
}
