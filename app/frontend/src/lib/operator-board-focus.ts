import { useSyncExternalStore } from "react";

type OperatorBoardFocus = { server: string; windowId: string };
let pending: OperatorBoardFocus | null = null;
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

function getSnapshot() {
  return pending;
}

export function requestOperatorBoardFocus(target: OperatorBoardFocus): OperatorBoardFocus {
  pending = { ...target };
  for (const listener of listeners) listener();
  return pending;
}

export function clearOperatorBoardFocus(request: OperatorBoardFocus): void {
  if (pending !== request) return;
  pending = null;
  for (const listener of listeners) listener();
}

export function useOperatorBoardFocus() {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
