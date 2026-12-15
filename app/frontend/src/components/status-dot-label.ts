import type { StatusDotState } from "@/components/pr-status-model";
import type { WindowInfo } from "@/types";

/**
 * Shared accessible-label resolver for `StatusDot`, kept in its own module so
 * both `status-dot.tsx` and consumers (`sidebar/row-flyout-card.test.tsx`) can
 * import it without forming an import cycle. `status-dot.tsx` re-exports
 * `dotLabel` to keep its public surface stable.
 *
 * Format: `<cli> — <execution>[<duration>][, unread]`
 *   - `execution === "waiting"`: `waiting` (or `waiting <agentIdleDuration>`
 *     when `win.agentIdleDuration` is populated on a rest state)
 *   - `execution === "failed"`: `failed`
 *   - `execution === "working"`: `working`
 *   - `execution === "unknown"`: `unknown`
 *   - `execution === "idle"`: `idle`
 *   - `state.unread === true`: appends `, unread` independently of execution.
 */

function executionWord(win: WindowInfo, state: StatusDotState): string {
  switch (state.execution) {
    case "waiting": {
      const dur =
        win.agentIdleDuration && (win.agentState === "waiting" || win.agentState === "idle")
          ? ` ${win.agentIdleDuration}`
          : "";
      return `waiting${dur}`;
    }
    case "failed":
      return "failed";
    case "working":
      return "working";
    case "unknown":
      return "unknown";
    case "idle":
      return "idle";
  }
}

export function dotLabel(win: WindowInfo, state: StatusDotState): string {
  const exec = executionWord(win, state);
  return `${state.cli} — ${exec}${state.unread ? ", unread" : ""}`;
}
