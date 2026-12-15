import type { StatusDotState } from "@/components/pr-status-model";
import type { WindowInfo } from "@/types";

/**
 * Shared accessible-label resolver for `StatusDot`, kept in its own module so
 * both `status-dot.tsx` and consumers (`sidebar/row-flyout-card.test.tsx`) can
 * import it without forming an import cycle. `status-dot.tsx` re-exports
 * `dotLabel` to keep its public surface stable.
 *
 * Format: `<cli> — <status>`
 *   - `status === "waiting"`: `waiting` (or `waiting <agentIdleDuration>` when
 *     `win.agentIdleDuration` is populated on a rest state)
 *   - `status === "working"`: `working`
 *   - `status === "unread"`: `completed (unread)`
 *   - `status === "none"`: `idle`
 */

function statusWord(win: WindowInfo, state: StatusDotState): string {
  if (state.status === "waiting" || state.waiting) {
    const dur =
      win.agentIdleDuration && (win.agentState === "waiting" || win.agentState === "idle")
        ? ` ${win.agentIdleDuration}`
        : "";
    return `waiting${dur}`;
  }
  switch (state.status) {
    case "failed":
      return "failed";
    case "working":
      return "working";
    case "unread":
      return "completed (unread)";
    case "none":
      return state.cli !== "terminal" && !win.agentState ? "unknown" : "idle";
  }
}

export function dotLabel(win: WindowInfo, state: StatusDotState): string {
  return `${state.cli} — ${statusWord(win, state)}`;
}
