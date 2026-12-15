import { useEffect, useState } from "react";
import { getDaemonAutostart, type DaemonAutostartResponse } from "@/api/client";

type AutostartListener = (next: DaemonAutostartResponse) => void;
const listeners = new Set<AutostartListener>();

/** Push a freshly mutated autostart response to every mounted consumer (the
 *  Settings row and the Host system card) without polling. */
export function notifyDaemonAutostart(next: DaemonAutostartResponse): void {
  for (const listener of listeners) {
    listener(next);
  }
}

/** Mount-time read of GET /api/daemon/autostart, staying in sync with any
 *  in-page mutation via `notifyDaemonAutostart`. `null` until it resolves, and
 *  stays `null` when the fetch rejects (an older daemon 404s the route) so
 *  callers render nothing. */
export function useDaemonAutostart(): DaemonAutostartResponse | null {
  const [autostart, setAutostart] = useState<DaemonAutostartResponse | null>(null);
  useEffect(() => {
    let cancelled = false;
    const onUpdate: AutostartListener = (next) => {
      if (!cancelled) setAutostart(next);
    };
    listeners.add(onUpdate);
    getDaemonAutostart().then(
      (res) => {
        if (!cancelled) setAutostart(res);
      },
      () => {},
    );
    return () => {
      cancelled = true;
      listeners.delete(onUpdate);
    };
  }, []);
  return autostart;
}
