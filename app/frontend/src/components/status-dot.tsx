import { CliIcon } from "@/components/cli-icons";
import { statusDotState, PIP_COLOR } from "@/components/pr-status-model";
import { dotLabel } from "@/components/status-dot-label";
import type { WatchedFlag } from "@/components/status-dot-label";
import { resolveUnreadState, useWindowUnread } from "@/lib/tab-unread";
import type { WindowInfo } from "@/types";

export { dotLabel };
export type { WatchedFlag };

/**
 * Unified CLI icon + 4-state bottom-right presence pip (`none` · `working` ·
 * `waiting` · `unread`), reused across the sidebar window row, workspace
 * session tiles, PANE panel header, desktop status bar, tty tile header, and
 * watched table.
 *
 *   - CLI / Terminal Icon (`14px` inside a `15px` slot): official
 *     `@lobehub/icons` glyph for the window's active agent CLI (`claude`,
 *     `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`, `amp`,
 *     `goose`, `kilocode`, `qwen`, `cursor`), generic `agent` fallback, or
 *     `terminal` (`>_`) when no agent is running.
 *   - 4-State Bottom-Right Presence Pip (`6px` with `1.5px` chrome cutout ring):
 *       `none`    → no pip rendered (icon only; zero dot clutter at rest)
 *       `working` → solid blue pip (`bg-signal-blue`)
 *       `waiting` → solid yellow pip (`bg-signal-yellow`) + `.rk-waiting-halo`
 *                   pulsing ring (static 2px yellow ring under reduced motion)
 *       `unread`  → solid green pip (`bg-accent-green`) when an agent turn
 *                   completed in the background; clears to `none` once read
 *   - Watched Underbar: optional `1px` neutral bar (`text-text-secondary`)
 *     beneath the icon when `watched` is passed (`opacity-50` + dashed when
 *     `watched.stale` is true).
 */
export function StatusDot({
  win,
  server,
  unread,
  isSelected,
  watched,
  decorative = false,
}: {
  win: WindowInfo;
  server?: string;
  unread?: boolean;
  isSelected?: boolean;
  watched?: WatchedFlag;
  /** Render with NO accessible identity (no `role`, no `aria-label`) — for
   *  hidden measurement copies (the status bar's probe row). */
  decorative?: boolean;
}) {
  useWindowUnread(server, win.windowId);
  const isUnread = decorative
    ? (unread ?? false)
    : resolveUnreadState(server, win, isSelected, unread);
  const state = statusDotState(win, { unread: isUnread });
  const label = dotLabel(win, state, watched);
  const halo = state.waiting ? " rk-waiting-halo" : "";

  const common = decorative
    ? { "aria-hidden": true as const }
    : {
        role: "img" as const,
        "aria-label": label,
      };

  const dot = (
    <span
      {...common}
      className={`relative inline-flex items-center justify-center w-[15px] h-[15px] rounded-full shrink-0 text-text-secondary${halo}`}
    >
      <CliIcon
        cli={state.cli}
        size={14}
        decorative={decorative}
        className={state.cli === "terminal" && state.status === "none" ? "opacity-60" : ""}
      />
      {state.status !== "none" && (
        <span
          aria-hidden="true"
          data-testid={decorative ? undefined : "status-pip"}
          data-status={state.status}
          className={`absolute -right-[2px] -bottom-[1px] w-[6px] h-[6px] rounded-full ring-[1.5px] ring-bg-chrome pointer-events-none ${PIP_COLOR[state.status]}`}
        />
      )}
    </span>
  );

  if (!watched) return dot;

  return (
    <span className="relative inline-flex items-center justify-center shrink-0">
      {dot}
      <span
        aria-hidden="true"
        data-testid="status-dot-watched-bar"
        data-stale={watched.stale ? "true" : undefined}
        className={`absolute left-0 right-0 h-px text-text-secondary rk-watched-underbar${
          watched.stale ? " rk-watched-underbar-stale opacity-50" : ""
        } -bottom-[4px]`}
      />
    </span>
  );
}
