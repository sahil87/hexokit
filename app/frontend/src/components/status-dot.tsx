import { useId } from "react";
import { CliIcon } from "@/components/cli-icons";
import {
  statusDotState,
  EXECUTION_COLOR,
  type ExecutionStatus,
} from "@/components/pr-status-model";
import { dotLabel } from "@/components/status-dot-label";
import { resolveUnreadState, useWindowUnread } from "@/lib/tab-unread";
import {
  useStatusBadgeStyle,
  type StatusBadgeStyle,
} from "@/lib/status-badge-style";
import type { WindowInfo } from "@/types";

export { dotLabel };

// H1: Exact 9-polygon HexoKit brand mark geometry (logo-spinner.tsx) —
// 6 outer bevel segments + 3 inner isometric cube faces.
const LOGO_RING_SEGMENTS: readonly { points: string; delayMs: number }[] = [
  "44,11.2 56,32 47.5,32 39.5,17.2",
  "56,32 44,52.8 39.5,46.8 47.5,32",
  "44,52.8 20,52.8 24.5,46.8 39.5,46.8",
  "20,52.8 8,32 16.5,32 24.5,46.8",
  "8,32 20,11.2 24.5,17.2 16.5,32",
  "20,11.2 44,11.2 39.5,17.2 24.5,17.2",
].map((points, i) => ({
  points,
  delayMs: Math.round(-((6 - i) / 6) * 1000),
}));

const LOGO_INNER_FACES: readonly {
  points: string;
  workOpacity: number;
  waitOpacity: number;
}[] = [
  { points: "24.5,17.2 39.5,17.2 47.5,32 32,32", workOpacity: 0.62, waitOpacity: 0.95 },
  { points: "47.5,32 39.5,46.8 24.5,46.8 32,32", workOpacity: 0.44, waitOpacity: 0.72 },
  { points: "24.5,46.8 16.5,32 24.5,17.2 32,32", workOpacity: 0.28, waitOpacity: 0.5 },
];

// V1: 12 circular-clipped 4×4 LED lattice cells (corners omitted).
const LATTICE_4X4: readonly {
  gx: number;
  gy: number;
  cx: number;
  cy: number;
  delayMs: number;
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
    delayMs: Math.round(-(1 - norm) * 950),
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

// V4: 9 chunky 3×3 LED lattice cells.
const LATTICE_3X3: readonly {
  gx: number;
  gy: number;
  cx: number;
  cy: number;
  delayMs: number;
  isCenter: boolean;
  waitGlyph: boolean;
  failX: boolean;
}[] = (
  [
    [0, 0],
    [1, 0],
    [2, 0],
    [0, 1],
    [1, 1],
    [2, 1],
    [0, 2],
    [1, 2],
    [2, 2],
  ] as const
).map(([gx, gy]) => {
  const ang = Math.atan2(gy - 1, gx - 1);
  const norm = ((ang + Math.PI / 2 + Math.PI * 2) % (Math.PI * 2)) / (Math.PI * 2);
  return {
    gx,
    gy,
    cx: 4.5 + gx * 7.5,
    cy: 4.5 + gy * 7.5,
    delayMs: Math.round(-(1 - norm) * 950),
    isCenter: gx === 1 && gy === 1,
    waitGlyph: gx === 1,
    failX: gx === gy || gx + gy === 2,
  };
});

export type BadgedExecution = Extract<ExecutionStatus, "working" | "waiting" | "failed">;

/** Pure execution badge SVG shared by `StatusDot` and the Settings → Appearance
 *  style preview buttons (`hex` = H1 default, `matrix4` = V1 4×4, `matrix3` = V4 3×3). */
export function ExecutionBadgeSvg({
  execution,
  style,
  size = 8.5,
}: {
  execution: BadgedExecution;
  style: StatusBadgeStyle;
  size?: number;
}) {
  const failMaskId = useId();

  if (style === "matrix4") {
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="currentColor"
        className="block rk-hex-glow"
        aria-hidden="true"
      >
        {execution === "working" &&
          LATTICE_4X4.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={2.05}
              className="rk-hex-work"
              style={{ animationDelay: `${d.delayMs}ms` }}
            />
          ))}
        {execution === "waiting" &&
          LATTICE_4X4.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={2.05}
              className={d.waitGlyph ? "rk-hex-wait" : undefined}
              opacity={d.waitGlyph ? undefined : 0.3}
            />
          ))}
        {execution === "failed" && (
          <>
            {FAIL_RIM_DOTS.map(([cx, cy]) => (
              <circle key={`rim-${cx}-${cy}`} cx={cx} cy={cy} r={1.75} opacity={0.32} />
            ))}
            {FAIL_CROSS_DOTS.map(([cx, cy]) => (
              <circle key={`x-${cx}-${cy}`} cx={cx} cy={cy} r={2.35} />
            ))}
          </>
        )}
      </svg>
    );
  }

  if (style === "matrix3") {
    return (
      <svg
        width={size}
        height={size}
        viewBox="0 0 24 24"
        fill="currentColor"
        className="block rk-hex-glow"
        aria-hidden="true"
      >
        {execution === "working" &&
          LATTICE_3X3.map((d) =>
            d.isCenter ? (
              <circle key={`${d.gx}-${d.gy}`} cx={d.cx} cy={d.cy} r={2.5} opacity={0.55} />
            ) : (
              <circle
                key={`${d.gx}-${d.gy}`}
                cx={d.cx}
                cy={d.cy}
                r={2.8}
                className="rk-hex-work"
                style={{ animationDelay: `${d.delayMs}ms` }}
              />
            ),
          )}
        {execution === "waiting" &&
          LATTICE_3X3.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={d.waitGlyph ? 2.9 : 2.4}
              className={d.waitGlyph ? "rk-hex-wait" : undefined}
              opacity={d.waitGlyph ? undefined : 0.24}
            />
          ))}
        {execution === "failed" &&
          LATTICE_3X3.map((d) => (
            <circle
              key={`${d.gx}-${d.gy}`}
              cx={d.cx}
              cy={d.cy}
              r={d.failX ? 2.95 : 2.2}
              opacity={d.failX ? undefined : 0.22}
            />
          ))}
      </svg>
    );
  }

  return (
    <svg
      width={size}
      height={size}
      viewBox="6 9 52 46"
      fill="currentColor"
      className="block rk-hex-glow"
      aria-hidden="true"
    >
      {execution === "working" && (
        <>
          {LOGO_INNER_FACES.map((face, i) => (
            <polygon key={`face-${i}`} points={face.points} opacity={face.workOpacity} />
          ))}
          {LOGO_RING_SEGMENTS.map((seg, i) => (
            <polygon
              key={`ring-${i}`}
              points={seg.points}
              className="rk-hex-work"
              style={{ animationDelay: `${seg.delayMs}ms` }}
            />
          ))}
        </>
      )}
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
          {LOGO_RING_SEGMENTS.map((seg, i) => (
            <polygon key={`ring-${i}`} points={seg.points} className="rk-hex-wait" />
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
            {LOGO_RING_SEGMENTS.map((seg, i) => (
              <polygon key={`ring-${i}`} points={seg.points} />
            ))}
          </g>
        </>
      )}
    </svg>
  );
}

function ExecutionBadge({
  execution,
  badgeStyle,
  decorative,
}: {
  execution: BadgedExecution;
  badgeStyle: StatusBadgeStyle;
  decorative: boolean;
}) {
  return (
    <span
      aria-hidden="true"
      data-testid={decorative ? undefined : "status-matrix"}
      data-execution={execution}
      data-badge-style={badgeStyle}
      className={`absolute -right-[3px] -bottom-[3px] w-[9.5px] h-[9.5px] rounded-full inline-flex items-center justify-center pointer-events-none ${EXECUTION_COLOR[execution]}`}
    >
      <ExecutionBadgeSvg execution={execution} style={badgeStyle} />
    </span>
  );
}

/**
 * Unified CLI icon + Tier-1 Execution badge (`working` · `waiting` · `failed` ·
 * `idle` · `unknown`), reused across the sidebar window row, workspace session
 * tiles, PANE panel header, desktop status bar, tty tile header, and watched
 * table. Visual style follows Settings → Appearance (`hex` = H1 default,
 * `matrix4` = V1 4×4 LED matrix, `matrix3` = V4 3×3 LED matrix).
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
  const [badgeStyle] = useStatusBadgeStyle();
  const isUnread = decorative
    ? (unread ?? false)
    : resolveUnreadState(server, win, isSelected, unread);
  const state = statusDotState(win, { unread: isUnread });
  const label = dotLabel(win, state);

  const badgeExecution: BadgedExecution | null =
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
        <ExecutionBadge
          execution={badgeExecution}
          badgeStyle={badgeStyle}
          decorative={decorative}
        />
      )}
    </span>
  );
}
