export type RedirectTarget =
  | { to: "dashboard" }
  | { to: "window"; session: string; windowId: string };

/** Compute the fallback for a previously viewed tab that has been closed. */
export function computeKillRedirect(params: {
  sessionName: string;
  /** Surviving windows of the last-seen group, in index order. */
  currentSessionWindows: { windowId: string }[] | null;
  rawWindowExists: boolean;
  optimisticallyKilled: boolean;
  isConnected: boolean;
}): RedirectTarget | null {
  const { sessionName, currentSessionWindows, rawWindowExists, optimisticallyKilled, isConnected } = params;

  if (!isConnected || (rawWindowExists && !optimisticallyKilled)) return null;

  const firstSurvivor = currentSessionWindows?.[0];
  return firstSurvivor
    ? { to: "window", session: sessionName, windowId: firstSurvivor.windowId }
    : { to: "dashboard" };
}
