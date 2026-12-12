import type { StatusDotState } from "@/components/pr-status-model";
import type { WindowInfo } from "@/types";

/**
 * Shared accessible-label resolver for `StatusDot`, kept in its own module so
 * both `status-dot.tsx` and consumers (`sidebar/row-flyout-card.test.tsx`) can
 * import it without forming an import cycle. `status-dot.tsx` re-exports
 * `dotLabel` and `WatchedFlag` to keep its public surface stable.
 *
 * Format: `<cli> — <status>[ — watched[(operator stale)]]`
 *   - `status === "waiting"`: `waiting` (or `waiting <agentIdleDuration>` when
 *     `win.agentIdleDuration` is populated on a rest state)
 *   - `status === "working"`: `working`
 *   - `status === "unread"`: `completed (unread)`
 *   - `status === "none"`: `idle`
 */

/**
 * The watched-by-operator overlay flag. `stale` is consumed verbatim from the
 * server-derived `ProjectSession.operatorStale` — never recomputed here.
 */
export type WatchedFlag = { stale: boolean };

function statusWord(win: WindowInfo, state: StatusDotState): string {
  if (state.status === "waiting" || state.waiting) {
    const dur =
      win.agentIdleDuration && (win.agentState === "waiting" || win.agentState === "idle")
        ? ` ${win.agentIdleDuration}`
        : "";
    return `waiting${dur}`;
  }
  switch (state.status) {
    case "working":
      return "working";
    case "unread":
      return "completed (unread)";
    case "none":
      return "idle";
  }
}

export function dotLabel(
  win: WindowInfo,
  state: StatusDotState,
  watched?: WatchedFlag,
): string {
  let label = `${state.cli} — ${statusWord(win, state)}`;
  if (watched) {
    label = `${label} — watched${watched.stale ? " (operator stale)" : ""}`;
  }
  return label;
}
