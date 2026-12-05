import { useLayoutEffect, useSyncExternalStore } from "react";

const activeGuests = new Set<symbol>();
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

function hasGuest() {
  return activeGuests.size > 0;
}

export function useNativeGuestPresence() {
  return useSyncExternalStore(subscribe, hasGuest, () => false);
}

// Layout presence excludes transient occlusion so a dialog or menu does not
// shift the ticker and move the guest's bounds while it is parked.
export function useReportNativeGuest(active: boolean) {
  useLayoutEffect(() => {
    if (!active) return;
    const guest = Symbol();
    activeGuests.add(guest);
    if (activeGuests.size === 1) listeners.forEach((notify) => notify());
    return () => {
      activeGuests.delete(guest);
      if (!activeGuests.size) listeners.forEach((notify) => notify());
    };
  }, [active]);
}
