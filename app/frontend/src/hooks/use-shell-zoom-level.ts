import { useEffect, useState } from "react";
import { getShellZoomLevel, onShellZoomChange } from "@/lib/shell";

export function useShellZoomLevel(): number | undefined {
  const [level, setLevel] = useState<number>();
  useEffect(() => {
    let active = false;
    let receivedLevel: number | undefined;
    const unsubscribe = onShellZoomChange((next) => {
      receivedLevel = next;
      if (active) setLevel(next);
    });
    if (unsubscribe === null) {
      setLevel(undefined);
      return;
    }
    active = true;
    if (receivedLevel !== undefined) setLevel(receivedLevel);
    void getShellZoomLevel().then((initial) => {
      // An event received during the initial read is newer than its reply.
      if (active && receivedLevel === undefined) setLevel(initial);
    });
    return () => {
      active = false;
      unsubscribe();
    };
  }, []);
  return level;
}
