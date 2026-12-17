import { useNow } from "@/hooks/use-now";
import {
  getAgentLine,
  getModelParts,
  getOutputLine,
} from "@/components/sidebar/registers";
import type { WindowInfo } from "@/types";

/**
 * Tile-width thresholds (px) controlling the tty header telemetry fold ladder.
 * Segments drop from lowest to highest priority as a tile narrows in splits so
 * the right-side verb cluster and drag-to-snap spring air never collide.
 */
export const TTY_TELEMETRY_FOLD_WIDTHS = {
  model: 360,
  effort: 480,
  tps: 540,
  ctxBar: 640,
  tokens: 720,
  note: 840,
} as const;

/** Leaf clock subscriber for plain-shell idle durations so the 1s interval
 *  re-renders only this text node and never mounts on agent windows. */
function ShellOutputState({ win }: { win: WindowInfo }) {
  const nowSeconds = useNow();
  const outputLine = getOutputLine(win, nowSeconds);
  const colorClass = win.panes?.some((p) => p.commandRunning) ? "text-signal-blue" : "text-text-secondary";
  return (
    <span data-testid="tty-hdr-state" className={`shrink-0 tabular-nums ${colorClass}`}>
      {outputLine}
    </span>
  );
}

function HairlineDivider() {
  return <span aria-hidden="true" className="mx-0.5 h-[13px] w-px shrink-0 bg-border" />;
}

export type TtyHeaderTelemetryProps = {
  win: WindowInfo;
  /** Live tile width in pixels from `SurfaceLayout`; `0` / omitted = unconstrained. */
  tileWidth?: number;
};

/**
 * Passive left-side pane/agent telemetry strip for the desktop 35px `tty` tile
 * header (`state`, `mdl`, conditional `panes` / `note` chips). Context usage
 * renders on the right beside the split verbs via `<TtyUsagePopover>` to keep
 * Unified Row 2 and Split TTY tile headers symmetric.
 */
export function TtyHeaderTelemetry({ win, tileWidth }: TtyHeaderTelemetryProps) {
  const width = tileWidth !== undefined && tileWidth > 0 ? tileWidth : Number.POSITIVE_INFINITY;

  const agentLine = getAgentLine(win);
  const modelParts = getModelParts(win);

  const panes = win.panes ?? [];
  const activeIdx = panes.findIndex((p) => p.isActive);
  const paneOrdinal = panes.length > 1 ? `${(activeIdx >= 0 ? activeIdx : 0) + 1}/${panes.length}` : null;
  const note = win.note?.trim() || null;

  const showModel = modelParts !== null && width >= TTY_TELEMETRY_FOLD_WIDTHS.model;
  const showEffort = showModel && Boolean(modelParts.effortText) && width >= TTY_TELEMETRY_FOLD_WIDTHS.effort;
  const showNote = note !== null && width >= TTY_TELEMETRY_FOLD_WIDTHS.note;

  const agentColorClass = win.agentFailed
    ? "text-signal-red"
    : win.agentState === "active"
      ? "text-signal-blue"
      : win.agentState === "waiting"
        ? "text-signal-yellow"
        : "text-text-secondary";

  return (
    <span
      data-testid="tty-hdr-telemetry"
      className="inline-flex min-w-0 items-center gap-1.5 overflow-hidden"
    >
      <span aria-hidden="true" className="shrink-0 text-text-secondary/50">
        ·
      </span>
      {agentLine ? (
        <span data-testid="tty-hdr-state" className={`shrink-0 tabular-nums ${agentColorClass}`}>
          {agentLine}
        </span>
      ) : (
        <ShellOutputState win={win} />
      )}

      {showModel && modelParts && (
        <>
          <HairlineDivider />
          <span
            data-testid="tty-hdr-model"
            title={modelParts.titleText}
            className="inline-flex min-w-0 items-center gap-1"
          >
            <span aria-hidden="true" className="shrink-0 text-[10px] text-text-secondary/60">
              ✦
            </span>
            <span className="min-w-0 truncate text-text-primary">{modelParts.modelText}</span>
            {showEffort && modelParts.effortText && (
              <>
                <span aria-hidden="true" className="shrink-0 text-text-secondary/50">
                  ·
                </span>
                <span className="shrink-0 text-text-secondary">{modelParts.effortText}</span>
              </>
            )}
          </span>
        </>
      )}

      {paneOrdinal && (
        <span
          data-testid="tty-hdr-panes"
          title={`Active pane ${paneOrdinal.replace("/", " of ")}`}
          className="shrink-0 rounded bg-bg-card px-1.5 text-[10px] text-text-secondary tabular-nums"
        >
          {paneOrdinal}
        </span>
      )}

      {showNote && note && (
        <span
          data-testid="tty-hdr-note"
          title={note}
          className="max-w-[200px] shrink-0 truncate rounded border border-dashed border-border px-1.5 text-[10px] text-text-secondary"
        >
          {note}
        </span>
      )}
    </span>
  );
}

export function FolderGlyph({ cwdMissing }: { cwdMissing: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      aria-hidden="true"
      className={`h-3 w-3 shrink-0 ${cwdMissing ? "text-signal-red" : "text-text-secondary/60"}`}
    >
      <path
        d="M3 6.5A1.5 1.5 0 014.5 5h3.17a1.5 1.5 0 011.06.44l.83.83c.28.28.66.44 1.06.44H19.5A1.5 1.5 0 0121 8.2v9.3a1.5 1.5 0 01-1.5 1.5h-15A1.5 1.5 0 013 17.5v-11z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinejoin="round"
      />
    </svg>
  );
}
