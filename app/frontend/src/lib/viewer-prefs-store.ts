import { useSyncExternalStore } from "react";
import {
  canUseShellPrefs,
  getShellViewerPrefs,
  hasShellViewerSeed,
  onShellDesktopViewerChange,
  onShellViewerPrefsChange,
  seedShellViewerPrefs,
  setShellViewerPref,
} from "./shell";
import { cacheViewerPrefs, readViewerSeed } from "./viewer-prefs-cache";
import type { ViewerPrefs, ViewerPrefKey, ViewerPrefValue } from "./viewer-prefs";

type Snapshot = {
  confirmed: ViewerPrefs | null;
  effective: ViewerPrefs;
  sidebarOpenRevision: number;
  sharesNotificationsAndOpacity: boolean;
};

type Edit = {
  projection: ViewerPrefs;
  send: () => Promise<boolean>;
};

const EMPTY: Snapshot = {
  confirmed: null,
  effective: {},
  sidebarOpenRevision: 0,
  sharesNotificationsAndOpacity: false,
};
let snapshot = EMPTY;
let confirmed: ViewerPrefs | null = null;
let sidebarOpenRevision = 0;
let sharesNotificationsAndOpacity = false;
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
  snapshot = { confirmed, effective, sidebarOpenRevision, sharesNotificationsAndOpacity };
  for (const listener of listeners) listener();
}

function receive(prefs: ViewerPrefs): void {
  const { shellNotifications, quakeOpacity, ...legacy } = prefs;
  confirmed = sharesNotificationsAndOpacity ? prefs : legacy;
  cacheViewerPrefs(confirmed);
  publish();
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
  const disposeDesktopViewer = onShellDesktopViewerChange((prefs) => {
    if (sharesNotificationsAndOpacity) onChange(prefs);
  });
  sharesNotificationsAndOpacity = disposeDesktopViewer !== null;
  const cached = readViewerSeed(sharesNotificationsAndOpacity);
  function onChange(prefs: ViewerPrefs): void {
    if (!active) return;
    if (probing) seedProjection = cached;
    if (confirmed !== null && confirmed.sidebarOpen !== prefs.sidebarOpen) sidebarOpenRevision++;
    receive(prefs);
  }
  const dispose = onShellViewerPrefsChange(onChange);
  if (sharesNotificationsAndOpacity) publish();
  void getShellViewerPrefs().then((initial) => {
    if (!active) return;
    probing = false;
    // A broadcast received during get is already newer than the reply.
    const current = confirmed ?? initial;
    if (current === null) {
      for (const key of edits.keys()) {
        if (key !== "quakeOpacity") edits.delete(key);
      }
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
    for (const [key, edit] of edits) {
      if (key !== "quakeOpacity") void sendEdit(key, edit);
    }
  });
  return () => {
    active = false;
    dispose();
    disposeDesktopViewer?.();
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
    sidebarOpenRevision = 0;
    sharesNotificationsAndOpacity = false;
    snapshot = EMPTY;
    seedProjection = {};
    edits.clear();
    pendingBrowserDismissal = undefined;
  };
}

export function useViewerPrefs(): Snapshot {
  return useSyncExternalStore(subscribeViewerPrefs, getViewerPrefsSnapshot, () => EMPTY);
}

export function writeViewerPref<K extends Exclude<ViewerPrefKey, "shellNotifications">>(
  key: K,
  value: ViewerPrefValue<K>,
  useLocal: () => void,
): void {
  if (key === "sidebarOpen") pendingBrowserDismissal = undefined;
  if (key === "quakeOpacity") {
    if (!sharesNotificationsAndOpacity) {
      useLocal();
      return;
    }
  } else if (confirmed === null) {
    // Persist the legacy value immediately even while capability detection is pending.
    useLocal();
    if (!probing) return;
  }
  const projection: ViewerPrefs = {};
  projection[key] = value;
  const edit = { projection, send: () => setShellViewerPref(key, value) };
  edits.set(key, edit);
  publish();
  if (!probing || key === "quakeOpacity") void sendEdit(key, edit);
}

/** Automatic drawer dismissals are transient once the shell reports viewer prefs. */
export function writeBrowserViewerPref(useLocal: () => void): void {
  if (confirmed !== null) return;
  if (probing && maySupportViewer) pendingBrowserDismissal = useLocal;
  else useLocal();
}
