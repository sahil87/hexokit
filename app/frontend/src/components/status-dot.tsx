import { useId } from "react";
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

// Thickened 6-segment HexoKit ring for `working` (H2 — open center, high
// contrast clockwise logo-chase at 8.5px).
const WORKING_HEX_SEGMENTS: readonly { points: string; delayMs: number }[] = [
  "46,7.8 60,32 49,32 40.5,17.2",
  "60,32 46,56.2 40.5,46.8 49,32",
  "46,56.2 18,56.2 23.5,46.8 40.5,46.8",
  "18,56.2 4,32 15,32 23.5,46.8",
  "4,32 18,7.8 23.5,17.2 15,32",
  "18,7.8 46,7.8 40.5,17.2 23.5,17.2",
].map((points, i) => ({
  points,
  delayMs: Math.round(-((6 - i) / 6) * 1000),
}));

// Exact 9-polygon HexoKit brand mark geometry (logo-spinner.tsx) for `waiting`
// and `failed` (H1 — 6 outer bevel segments + 3 inner isometric cube faces).
const LOGO_RING_SEGMENTS: readonly string[] = [
  "44,11.2 56,32 47.5,32 39.5,17.2",
  "56,32 44,52.8 39.5,46.8 47.5,32",
  "44,52.8 20,52.8 24.5,46.8 39.5,46.8",
  "20,52.8 8,32 16.5,32 24.5,46.8",
  "8,32 20,11.2 24.5,17.2 16.5,32",
  "20,11.2 44,11.2 39.5,17.2 24.5,17.2",
];

const LOGO_INNER_FACES: readonly { points: string; waitOpacity: number }[] = [
  { points: "24.5,17.2 39.5,17.2 47.5,32 32,32", waitOpacity: 0.95 },
  { points: "47.5,32 39.5,46.8 24.5,46.8 32,32", waitOpacity: 0.72 },
  { points: "24.5,46.8 16.5,32 24.5,17.2 32,32", waitOpacity: 0.5 },
];

function ExecutionHexBadge({
  execution,
  decorative,
}: {
  execution: Extract<ExecutionStatus, "working" | "waiting" | "failed">;
  decorative: boolean;
}) {
  const failMaskId = useId();
  const viewBox = execution === "working" ? "4 4 56 56" : "6 9 52 46";

  return (
    <span
      aria-hidden="true"
      data-testid={decorative ? undefined : "status-matrix"}
      data-execution={execution}
      className={`absolute -right-[3px] -bottom-[3px] w-[9.5px] h-[9.5px] rounded-full inline-flex items-center justify-center pointer-events-none ${EXECUTION_COLOR[execution]}`}
    >
      <svg
        width="8.5"
        height="8.5"
        viewBox={viewBox}
        fill="currentColor"
        className="block rk-hex-glow"
      >
        {execution === "working" &&
          WORKING_HEX_SEGMENTS.map((seg, i) => (
            <polygon
              key={i}
              points={seg.points}
              className="rk-hex-work"
              style={{ animationDelay: `${seg.delayMs}ms` }}
            />
          ))}
        {execution === "waiting" && (
          <>
            {LOGO_INNER_FACES.map((face, i) => (
              <polygon
                key={`face-${i}`}
                points={face.points}
                className="rk-hex-wait"
                opacity={face.waitOpacity}
              />
            ))}
            {LOGO_RING_SEGMENTS.map((points, i) => (
              <polygon key={`ring-${i}`} points={points} className="rk-hex-wait" />
            ))}
          </>
        )}
        {execution === "failed" && (
          <>
            <defs>
              <mask id={failMaskId}>
                <rect width="64" height="64" fill="white" />
                <path
                  d="M22 22 L42 42 M42 22 L22 42"
                  stroke="black"
                  strokeWidth="7.5"
                  strokeLinecap="round"
                />
              </mask>
            </defs>
            <g mask={`url(#${failMaskId})`}>
              {LOGO_INNER_FACES.map((face, i) => (
                <polygon key={`face-${i}`} points={face.points} opacity={0.85} />
              ))}
              {LOGO_RING_SEGMENTS.map((points, i) => (
                <polygon key={`ring-${i}`} points={points} />
              ))}
            </g>
          </>
        )}
      </svg>
    </span>
  );
}

/**
 * Unified CLI icon + Tier-1 Execution hexagon badge (`working` · `waiting` ·
 * `failed` · `idle` · `unknown`), reused across the sidebar window row,
 * workspace session tiles, PANE panel header, desktop status bar, tty tile
 * header, and watched table.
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
        <ExecutionHexBadge execution={badgeExecution} decorative={decorative} />
      )}
    </span>
  );
}
