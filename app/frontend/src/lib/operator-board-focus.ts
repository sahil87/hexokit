import { useSyncExternalStore } from "react";
import { count as overlayCount, subscribe as subscribeOverlayPresence } from "./overlay-presence";

type OperatorBoardFocus = { server: string; windowId: string };
let pending: OperatorBoardFocus | null = null;
let stopWatchingFocus: (() => void) | undefined;
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

function getSnapshot() {
  return pending;
}

export function requestOperatorBoardFocus(target: OperatorBoardFocus): OperatorBoardFocus {
  stopWatchingFocus?.();
  const request = { ...target };
  const controller = new AbortController();
  const cancel = () => clearOperatorBoardFocus(request);
  const options = { capture: true, signal: controller.signal };
  document.addEventListener("pointerdown", cancel, options);
  document.addEventListener("keydown", cancel, options);
  document.addEventListener("focusin", cancel, options);

  // The drawer and palette launching the handoff can still be closing.
  let modals = overlayCount("modal");
  const unsubscribe = subscribeOverlayPresence(() => {
    const next = overlayCount("modal");
    if (next > modals) cancel();
    modals = next;
  });
  stopWatchingFocus = () => {
    controller.abort();
    unsubscribe();
  };
  pending = request;
  for (const listener of listeners) listener();
  return request;
}

export function clearOperatorBoardFocus(request: OperatorBoardFocus): boolean {
  if (pending !== request) return false;
  pending = null;
  stopWatchingFocus?.();
  stopWatchingFocus = undefined;
  for (const listener of listeners) listener();
  return true;
}

export function useOperatorBoardFocus() {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
