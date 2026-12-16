export type RedirectTarget =
  | { to: "dashboard" }
  | { to: "window"; session: string; windowId: string };

/** Compute the fallback for a previously viewed tab that has been closed. */
export function computeKillRedirect(params: {
  sessionName: string;
  /** Surviving windows of the last-seen group, in index order. */
  currentSessionWindows: { windowId: string }[] | null;
  /** Surviving sibling groups in effective display order; consulted when the
   *  last-seen group has no surviving tabs left. */
  siblingSessions?: {
    name: string;
    windows: { windowId: string; isActiveWindow?: boolean }[];
  }[];
  rawWindowExists: boolean;
  optimisticallyKilled: boolean;
  isConnected: boolean;
}): RedirectTarget | null {
  const {
    sessionName,
    currentSessionWindows,
    siblingSessions,
    rawWindowExists,
    optimisticallyKilled,
    isConnected,
  } = params;

  if (!isConnected || (rawWindowExists && !optimisticallyKilled)) return null;

  const firstSurvivor = currentSessionWindows?.[0];
  if (firstSurvivor) {
    return { to: "window", session: sessionName, windowId: firstSurvivor.windowId };
  }

  if (siblingSessions) {
    for (const sibling of siblingSessions) {
      if (sibling.name === sessionName || sibling.windows.length === 0) continue;
      const active = sibling.windows.find((w) => w.isActiveWindow);
      const chosen = active ?? sibling.windows[0];
      if (chosen) {
        return { to: "window", session: sibling.name, windowId: chosen.windowId };
      }
    }
  }

  return { to: "dashboard" };
}
