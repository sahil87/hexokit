/** Format elapsed seconds as Ns (<60), Nm (60-3599), or Nh (>=3600) using floor division. */
export function formatDuration(seconds: number): string {
  if (seconds < 0) return "0s";
  if (seconds < 60) return `${Math.floor(seconds)}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`;
  return `${Math.floor(seconds / 3600)}h`;
}

/** Format a unix-seconds instant as `YYYY-MM-DD HH:MM` in the viewer's time
 *  zone (24-hour, zero-padded). Fixed-shape on purpose — no locale input, so
 *  the same instant and zone always render the same text. */
export function formatLocalDateTime(unixSeconds: number): string {
  const date = new Date(unixSeconds * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}` +
    ` ${pad(date.getHours())}:${pad(date.getMinutes())}`
  );
}

/** Parse fabChange folder name into 4-char ID and slug. */
export function parseFabChange(fabChange: string): { id: string; slug: string } | null {
  if (!fabChange) return null;
  // Format: "260313-txna-rich-sidebar-window-status"
  // id = substring(7, 11) → "txna"
  // slug = everything after second dash
  const secondDash = fabChange.indexOf("-", fabChange.indexOf("-") + 1);
  if (secondDash < 0 || fabChange.length < 11) return null;
  return {
    id: fabChange.substring(7, 11),
    slug: fabChange.substring(secondDash + 1),
  };
}

/** Abbreviate a leading `/home/{user}`, `/Users/{user}`, or `/root` prefix
 *  (each at a segment boundary — followed by `/` or end-of-string) to `~` for
 *  display. Unrecognized shapes pass through unchanged — the backend
 *  cannot know the client's `$HOME`, so the standard prefixes are the honest
 *  heuristic. A bare home dir (`/home/u`, `/root`) abbreviates to `~`. The sole
 *  home-substitution owner in the frontend — display consumers (the session
 *  card's facts line, the PANE panel's `cwd` row) delegate here. */
export function abbreviateHomePath(path: string): string {
  const m = /^\/(?:(?:home|Users)\/[^/]+|root)(?=\/|$)/.exec(path);
  return m ? `~${path.slice(m[0].length)}` : path;
}

// `getWindowDuration` was removed with Row Minimalism (260706-y1ar): the window
// row no longer renders a duration, and it was its only caller. The PANE panel
// composes its own `output`/`agent` register durations directly from
// `activityTimestamp` / `agentIdleDuration` (see status-panel.tsx). `formatDuration`
// remains — still used there and by the backend-parity duration formatting.
