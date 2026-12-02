import { useEffect, useState } from "react";
import { getDaemonAutostart, type DaemonAutostartResponse } from "@/api/client";

/** Mount-time read of GET /api/daemon/autostart. Autostart changes only
 *  out-of-band through the CLI, so there is no refresh or polling. `null`
 *  until it resolves, and stays `null` when the fetch rejects (an older daemon
 *  404s the route) so callers render nothing. */
export function useDaemonAutostart(): DaemonAutostartResponse | null {
  const [autostart, setAutostart] = useState<DaemonAutostartResponse | null>(null);
  useEffect(() => {
    let cancelled = false;
    getDaemonAutostart().then(
      (res) => {
        if (!cancelled) setAutostart(res);
      },
      () => {},
    );
    return () => {
      cancelled = true;
    };
  }, []);
  return autostart;
}
