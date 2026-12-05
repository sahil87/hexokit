import { useEffect, useState, useSyncExternalStore } from "react";
import { KEYBINDINGS_STORAGE_KEY, readStoredOverrides, writeStoredOverrides } from "./keybindings";
import { MACROS_STORAGE_KEY, migrateLegacyMacros, readStoredMacros, sameMacroAction, writeStoredMacros, type MacroAction } from "./macros";
import { getViewerPrefsSnapshot, persistViewerShortcuts, subscribeViewerPrefs, useViewerPrefs } from "./viewer-prefs-store";
import type { ViewerShortcuts } from "./viewer-prefs";

const EMPTY_SHORTCUTS: ViewerShortcuts = { overrides: {}, macros: [] };
const localListeners = new Set<(shortcuts: ViewerShortcuts) => void>();
const workingListeners = new Set<() => void>();

function readLocalShortcuts(): ViewerShortcuts {
  return { overrides: readStoredOverrides(), macros: readStoredMacros() };
}

export function readShortcuts(): ViewerShortcuts {
  const { confirmed, effective } = getViewerPrefsSnapshot();
  return workingCopy ?? effective.shortcuts ?? (confirmed === null ? readLocalShortcuts() : EMPTY_SHORTCUTS);
}

type ShortcutChange = {
  next: ViewerShortcuts;
  changed: readonly (keyof ViewerShortcuts)[];
};

type ShortcutEdit = {
  apply: (current: ViewerShortcuts) => ShortcutChange | undefined;
  creates?: MacroAction;
  requires?: MacroAction;
  onSettled?: (accepted: boolean) => void;
};

let workingCopy: ViewerShortcuts | undefined;
let pending: ShortcutEdit[] = [];
let needsInitialReplay = false;
let writing = false;
let stopWatchingPrefs: (() => void) | undefined;

function setWorkingCopy(value: ViewerShortcuts | undefined): void {
  if (workingCopy === value) return;
  workingCopy = value;
  for (const notify of workingListeners) notify();
}

function subscribeWorkingCopy(listener: () => void): () => void {
  workingListeners.add(listener);
  return () => { workingListeners.delete(listener); };
}

function saveLocalShortcuts({ next, changed }: ShortcutChange): void {
  if (changed.includes("overrides")) writeStoredOverrides(next.overrides);
  if (changed.includes("macros")) writeStoredMacros(next.macros);
  for (const notify of localListeners) notify(next);
}

/** Only startup and refusal replay operations. Ordinary writes send the working copy whole. */
function replayPending(refused: readonly ShortcutEdit[] = []): void {
  const { confirmed } = getViewerPrefsSnapshot();
  let current = confirmed === null ? readLocalShortcuts() : confirmed.shortcuts ?? EMPTY_SHORTCUTS;
  const failedMacros = new Set(refused.flatMap(({ creates }) => creates ? [creates] : []));
  const edits = pending;
  pending = [];
  for (const edit of edits) {
    const { creates, requires } = edit;
    // A matching ID alone can refer to another host's creation after replay.
    const canApply = !requires || (!failedMacros.has(requires) &&
      current.macros.some((macro) => sameMacroAction(macro, requires)));
    const change = canApply ? edit.apply(current) : undefined;
    if (!change) {
      if (creates) failedMacros.add(creates);
      if (edit.onSettled) queueMicrotask(() => edit.onSettled?.(false));
    } else {
      current = change.next;
      if (confirmed === null) {
        saveLocalShortcuts(change);
        if (edit.onSettled) queueMicrotask(() => edit.onSettled?.(true));
      } else {
        pending.push(edit);
      }
    }
  }
  setWorkingCopy(pending.length > 0 ? current : undefined);
}

function flush(): void {
  if (writing || getViewerPrefsSnapshot().shortcutsLoading) return;
  if (needsInitialReplay) {
    needsInitialReplay = false;
    replayPending();
  }
  if (workingCopy === undefined) {
    stopWatchingPrefs?.();
    stopWatchingPrefs = undefined;
    return;
  }

  const batch = pending;
  pending = [];
  writing = true;
  void persistViewerShortcuts(workingCopy).then((accepted) => {
    if (!accepted) replayPending(batch);
    if (pending.length === 0) setWorkingCopy(undefined);
    writing = false;
    for (const edit of batch) edit.onSettled?.(accepted);
    flush();
  });
}

export function editShortcuts(edit: ShortcutEdit): void {
  const change = edit.apply(readShortcuts());
  if (!change) {
    edit.onSettled?.(false);
    return;
  }
  const { confirmed, shortcutsLoading } = getViewerPrefsSnapshot();
  if (confirmed === null && !shortcutsLoading) {
    saveLocalShortcuts(change);
    edit.onSettled?.(true);
    return;
  }
  pending.push(edit);
  needsInitialReplay ||= shortcutsLoading;
  setWorkingCopy(change.next);
  // Keep the app subscription alive until the last edit settles.
  stopWatchingPrefs ??= subscribeViewerPrefs(() => queueMicrotask(flush));
  flush();
}

export function useShortcuts(): ViewerShortcuts {
  const { confirmed, effective } = useViewerPrefs();
  const working = useSyncExternalStore(subscribeWorkingCopy, () => workingCopy, () => undefined);
  const [local, setLocal] = useState(readLocalShortcuts);

  useEffect(() => {
    migrateLegacyMacros();
    localListeners.add(setLocal);
    function onStorage(event: StorageEvent) {
      if (getViewerPrefsSnapshot().confirmed !== null) return;
      if (event.key === KEYBINDINGS_STORAGE_KEY || event.key === MACROS_STORAGE_KEY) {
        setLocal(readLocalShortcuts());
      }
    }
    window.addEventListener("storage", onStorage);
    setLocal(readLocalShortcuts());
    return () => {
      localListeners.delete(setLocal);
      window.removeEventListener("storage", onStorage);
    };
  }, []);

  // The per-origin snapshot also supplies the first paint before capability
  // detection. In shell mode the cache's storage events cannot replace it.
  return working ?? effective.shortcuts ?? (confirmed === null ? local : EMPTY_SHORTCUTS);
}
