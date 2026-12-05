import { useSyncExternalStore } from "react";
import { canUseShellPrefs, getShellAppViewerSnapshot, hasShellViewerSeed, onShellAppViewerChange, seedShellViewerPrefs, setShellViewerPref } from "./shell";
import { cacheViewerPrefs, readViewerSeed } from "./viewer-prefs-cache";
import type { AppViewerSnapshot, ViewerPrefs, ViewerPrefKey, ViewerPrefValue } from "./viewer-prefs";

type Snapshot = {
  confirmed: ViewerPrefs | null;
  effective: ViewerPrefs;
  broadcastCount: number;
  zoomLevel: number | undefined;
};

type Edit = {
  projection: ViewerPrefs;
  send: () => Promise<boolean>;
};

const EMPTY: Snapshot = { confirmed: null, effective: {}, broadcastCount: 0, zoomLevel: undefined };
let snapshot = EMPTY;
let confirmed: ViewerPrefs | null = null;
let zoomLevel: number | undefined;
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
  snapshot = { confirmed, effective, broadcastCount, zoomLevel };
  for (const listener of listeners) listener();
}

function receive(prefs: AppViewerSnapshot): void {
  zoomLevel = prefs.zoomLevel;
  if (prefs.viewer !== null) {
    confirmed = prefs.viewer;
    cacheViewerPrefs(prefs.viewer);
  }
  publish();
}

function viewerPrefsMatch(a: ViewerPrefs, b: ViewerPrefs): boolean {
  return a.sidebarOpen === b.sidebarOpen && a.sidebarWidth === b.sidebarWidth &&
    a.terminalFontSize === b.terminalFontSize;
}

async function sendEdit(key: ViewerPrefKey, edit: Edit): Promise<void> {
  // Main sends the confirmed snapshot before acknowledging a write. Keep the
  // latest local edit visible while earlier broadcasts are still in flight.
  await edit.send();
  if (edits.get(key) === edit) {
    edits.delete(key);
    publish();
  }
}

function connect(): () => void {
  if (!canUseShellPrefs()) return () => {};
  probing = true;
  maySupportViewer = hasShellViewerSeed();
  let active = true;
  const cached = readViewerSeed();
  const dispose = onShellAppViewerChange((prefs) => {
    if (!active) return;
    if (prefs.viewer !== null) {
      if (probing) seedProjection = cached;
      // A View-menu zoom must not override a sidebar dismissal in this view.
      if (zoomLevel === prefs.zoomLevel || confirmed === null || !viewerPrefsMatch(confirmed, prefs.viewer)) {
        broadcastCount++;
      }
    }
    receive(prefs);
  });
  void getShellAppViewerSnapshot().then((initial) => {
    if (!active) return;
    probing = false;
    // A broadcast received during get is already newer than the reply.
    const current = confirmed ?? initial?.viewer ?? null;
    zoomLevel ??= initial?.zoomLevel;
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
    receive({ viewer: current, zoomLevel });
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

function subscribeViewerPrefs(listener: () => void): () => void {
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
    zoomLevel = undefined;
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

export function writeViewerPref<K extends ViewerPrefKey>(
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

/** Automatic drawer dismissals are transient once the shell reports viewer prefs. */
export function writeBrowserViewerPref(useLocal: () => void): void {
  if (confirmed !== null) return;
  if (probing && maySupportViewer) pendingBrowserDismissal = useLocal;
  else useLocal();
}
