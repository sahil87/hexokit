import { CliIcon } from "@/components/cli-icons";
import {
  statusDotState,
  EXECUTION_COLOR,
  type ExecutionStatus,
} from "@/components/pr-status-model";
import { dotLabel } from "@/components/status-dot-label";
import { resolveUnreadState, useWindowUnread } from "@/lib/tab-unread";
import type { WindowInfo } from "@/types";

export { dotLabel };

// 12 circular-clipped 4×4 lattice cells (corners omitted) with clockwise sweep
// delays precomputed around the lattice center (1.5, 1.5).
const LATTICE_4X4: readonly {
  gx: number;
  gy: number;
  cx: number;
  cy: number;
  workDelayMs: number;
  waitGlyph: boolean;
}[] = (
  [
    [1, 0],
    [2, 0],
    [0, 1],
    [1, 1],
    [2, 1],
    [3, 1],
    [0, 2],
    [1, 2],
    [2, 2],
    [3, 2],
    [1, 3],
    [2, 3],
  ] as const
).map(([gx, gy]) => {
  const ang = Math.atan2(gy - 1.5, gx - 1.5);
  const norm = ((ang + Math.PI / 2 + Math.PI * 2) % (Math.PI * 2)) / (Math.PI * 2);
  return {
    gx,
    gy,
    cx: 4.5 + gx * 5,
    cy: 4.5 + gy * 5,
    workDelayMs: Math.round(-(1 - norm) * 1000),
    waitGlyph: (gx === 1 || gx === 2) && (gy === 0 || gy === 1 || gy === 3),
  };
});

const FAIL_RIM_DOTS: readonly (readonly [number, number])[] = [
  [12, 4.5],
  [19.5, 12],
  [12, 19.5],
  [4.5, 12],
];

const FAIL_CROSS_DOTS: readonly (readonly [number, number])[] = [
  [6.5, 6.5],
  [17.5, 6.5],
  [12, 12],
  [6.5, 17.5],
  [17.5, 17.5],
];

function ExecutionMatrixBadge({
  execution,
  decorative,
}: {
  execution: Extract<ExecutionStatus, "working" | "waiting" | "failed">;
  decorative: boolean;
}) {
  return (
    <span
      aria-hidden="true"
      data-testid={decorative ? undefined : "status-matrix"}
      data-execution={execution}
      className={`absolute -right-[3.5px] -bottom-[3px] w-[12.5px] h-[12.5px] rounded-full inline-flex items-center justify-center pointer-events-none ${EXECUTION_COLOR[execution]}`}
    >
      <svg
        width="10.5"
        height="10.5"
        viewBox="0 0 24 24"
        fill="currentColor"
        className="block"
      >
        {execution === "working" &&
          LATTICE_4X4.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={1.75}
              className="rk-dm-work"
              style={{ animationDelay: `${d.workDelayMs}ms` }}
            />
          ))}
        {execution === "waiting" &&
          LATTICE_4X4.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={1.75}
              className={d.waitGlyph ? "rk-dm-wait-hi" : undefined}
              opacity={d.waitGlyph ? undefined : 0.15}
            />
          ))}
        {execution === "failed" && (
          <>
            {FAIL_RIM_DOTS.map(([cx, cy]) => (
              <circle key={`rim-${cx}-${cy}`} cx={cx} cy={cy} r={1.55} opacity={0.14} />
            ))}
            {FAIL_CROSS_DOTS.map(([cx, cy]) => (
              <circle key={`x-${cx}-${cy}`} cx={cx} cy={cy} r={2} />
            ))}
          </>
        )}
      </svg>
    </span>
  );
}

/**
 * Unified CLI icon + Tier-1 Execution badge (`working` · `waiting` · `failed` ·
 * `idle` · `unknown`), reused across the sidebar window row, workspace session
 * tiles, PANE panel header, desktop status bar, tty tile header, and watched
 * table.
 *
 * Tier-2 Attention (`unread`) never occludes Execution on the icon — list rows
 * render the aligned rightmost green unread dot + bold title independently,
 * while `StatusDot`'s `aria-label` reflects both axes.
 */
export function StatusDot({
  win,
  server,
  unread,
  isSelected,
  decorative = false,
}: {
  win: WindowInfo;
  server?: string;
  unread?: boolean;
  isSelected?: boolean;
  /** Render with NO accessible identity (no `role`, no `aria-label`) — for
   *  hidden measurement copies (the status bar's probe row). */
  decorative?: boolean;
}) {
  useWindowUnread(server, win.windowId);
  const isUnread = decorative
    ? (unread ?? false)
    : resolveUnreadState(server, win, isSelected, unread);
  const state = statusDotState(win, { unread: isUnread });
  const label = dotLabel(win, state);

  const badgeExecution =
    state.execution === "working" ||
    state.execution === "waiting" ||
    state.execution === "failed"
      ? state.execution
      : null;

  const iconClass = [
    state.execution === "unknown"
      ? "opacity-45"
      : state.cli === "terminal" && state.execution === "idle"
        ? "opacity-60"
        : "",
    badgeExecution ? "rk-cli-badge-cutout" : "",
  ]
    .filter(Boolean)
    .join(" ");

  const common = decorative
    ? { "aria-hidden": true as const }
    : {
        role: "img" as const,
        "aria-label": label,
      };

  return (
    <span
      {...common}
      data-execution={decorative ? undefined : state.execution}
      className="relative inline-flex items-center justify-center w-[15px] h-[15px] rounded-full shrink-0 text-text-secondary"
    >
      <CliIcon
        cli={state.cli}
        size={14}
        decorative={decorative}
        className={iconClass}
      />
      {badgeExecution && (
        <ExecutionMatrixBadge execution={badgeExecution} decorative={decorative} />
      )}
    </span>
  );
}
