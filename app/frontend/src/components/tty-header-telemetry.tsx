import { useNow } from "@/hooks/use-now";
import { abbreviateHomePath } from "@/lib/format";
import {
  CONTEXT_HIGH_PERCENT,
  CONTEXT_WARN_PERCENT,
  getAgentLine,
  getContextParts,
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
  ctxBar: 660,
  tokens: 720,
  cwd: 780,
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
 * Passive Hybrid pane/agent telemetry strip for the desktop 35px `tty` tile
 * header. Displays strictly pane-scoped telemetry (`state`, `mdl`, `ctx`, and
 * conditional `panes` / `note` chips) with native `title` tooltips and no
 * interactive buttons so the header remains drag-safe.
 */
export function TtyHeaderTelemetry({ win, tileWidth }: TtyHeaderTelemetryProps) {
  const width = tileWidth !== undefined && tileWidth > 0 ? tileWidth : Number.POSITIVE_INFINITY;

  const agentLine = getAgentLine(win);
  const modelParts = getModelParts(win);
  const contextParts = getContextParts(win);

  const panes = win.panes ?? [];
  const activeIdx = panes.findIndex((p) => p.isActive);
  const paneOrdinal = panes.length > 1 ? `${(activeIdx >= 0 ? activeIdx : 0) + 1}/${panes.length}` : null;
  const note = win.note?.trim() || null;

  const showModel = modelParts !== null && width >= TTY_TELEMETRY_FOLD_WIDTHS.model;
  const showEffort = showModel && Boolean(modelParts.effortText) && width >= TTY_TELEMETRY_FOLD_WIDTHS.effort;
  const showNote = note !== null && width >= TTY_TELEMETRY_FOLD_WIDTHS.note;

  const ctxPct =
    contextParts?.percent !== undefined
      ? Math.max(0, Math.min(100, contextParts.percent))
      : undefined;
  const ctxTier =
    ctxPct !== undefined && ctxPct >= CONTEXT_HIGH_PERCENT
      ? "high"
      : ctxPct !== undefined && ctxPct >= CONTEXT_WARN_PERCENT
        ? "warn"
        : "ok";
  const ctxPctColor =
    ctxTier === "high"
      ? "text-signal-red"
      : ctxTier === "warn"
        ? "text-signal-yellow"
        : "text-text-secondary";
  const ctxBarFill =
    ctxTier === "high"
      ? "bg-signal-red"
      : ctxTier === "warn"
        ? "bg-signal-yellow"
        : "bg-text-secondary";

  const showCtxBar = ctxPct !== undefined && width >= TTY_TELEMETRY_FOLD_WIDTHS.ctxBar;
  // When capacity is unknown (`percentText` absent), keep `tokensText` even on narrow widths
  // so the context segment never renders empty beside a dangling divider.
  const showCtxTokens =
    contextParts !== null &&
    (!contextParts.percentText || width >= TTY_TELEMETRY_FOLD_WIDTHS.tokens);
  const showCtxTps =
    contextParts !== null &&
    Boolean(contextParts.tpsText) &&
    width >= TTY_TELEMETRY_FOLD_WIDTHS.tps;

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

      {contextParts && (
        <>
          <HairlineDivider />
          <span
            data-testid="tty-hdr-ctx"
            title={contextParts.titleText}
            className="inline-flex shrink-0 items-center gap-1.5 tabular-nums"
          >
            {showCtxBar && ctxPct !== undefined && (
              <span
                aria-hidden="true"
                data-testid="tty-hdr-ctx-bar"
                className="inline-flex h-[5px] w-[28px] shrink-0 overflow-hidden rounded-[3px] border border-border bg-bg-inset"
              >
                <span
                  className={`h-full rounded-[2px] ${ctxBarFill}`}
                  style={{ width: `${ctxPct}%` }}
                />
              </span>
            )}
            {contextParts.percentText && (
              <span className={ctxPctColor}>{contextParts.percentText}</span>
            )}
            {showCtxTokens && (
              <>
                {contextParts.percentText && (
                  <span aria-hidden="true" className="text-text-secondary/50">
                    ·
                  </span>
                )}
                <span data-testid="tty-hdr-ctx-tokens" className="text-text-secondary">
                  {contextParts.tokensText}
                </span>
              </>
            )}
            {showCtxTps && contextParts.tpsText && (
              <>
                <span aria-hidden="true" className="text-text-secondary/50">
                  ·
                </span>
                <span data-testid="tty-hdr-ctx-tps" className="text-text-secondary">
                  {contextParts.tpsText}
                </span>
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

/**
 * Right-aligned passive short-form `cwd` readout for the desktop 35px `tty`
 * tile header (mounted after the `flex-1` drag spacer and before right-side
 * verbs). Uses PANE's basename-first `abbreviateHomePath` split (`dir="rtl"`
 * head-truncating dim parent + non-truncating basename) with a 12px folder SVG.
 * Normal paths fold below `TTY_TELEMETRY_FOLD_WIDTHS.cwd` (680px); deleted
 * worktrees stay visible in `text-signal-red` at every width.
 */
export function TtyHeaderCwd({ win, tileWidth }: TtyHeaderTelemetryProps) {
  const width = tileWidth !== undefined && tileWidth > 0 ? tileWidth : Number.POSITIVE_INFINITY;
  const panes = win.panes ?? [];
  const activePane = panes.find((p) => p.isActive) ?? panes[0];
  const rawCwd = (activePane?.cwd || win.worktreePath || "").trim();
  const cwdMissing = activePane?.cwdMissing === true;

  if (!rawCwd && !cwdMissing) return null;
  if (!cwdMissing && width < TTY_TELEMETRY_FOLD_WIDTHS.cwd) return null;

  const abbrev = rawCwd ? abbreviateHomePath(rawCwd) : "";
  const splitAt = abbrev.lastIndexOf("/");
  const cwdParent = splitAt > 0 ? abbrev.slice(0, splitAt + 1) : "";
  const cwdBase = splitAt > 0 ? abbrev.slice(splitAt + 1) : abbrev;
  const titleText = cwdMissing
    ? rawCwd
      ? `${rawCwd} (no longer exists)`
      : "Working directory no longer exists"
    : rawCwd;

  return (
    <>
      <span
        data-testid="tty-hdr-cwd"
        title={titleText}
        className="inline-flex min-w-0 max-w-[240px] shrink items-center gap-1 overflow-hidden text-[10.5px]"
      >
        <FolderGlyph cwdMissing={cwdMissing} />
        {cwdParent && (
          <span
            data-testid="tty-hdr-cwd-parent"
            dir="rtl"
            className={`min-w-0 truncate ${cwdMissing ? "text-signal-red" : "text-text-secondary/70"}`}
          >
            <bdi dir="ltr">{cwdParent}</bdi>
          </span>
        )}
        {cwdBase && (
          <span
            data-testid="tty-hdr-cwd-base"
            className={`shrink-0 ${cwdMissing ? "text-signal-red" : "text-text-secondary"}`}
          >
            {cwdBase}
          </span>
        )}
        {cwdMissing && (
          <span
            data-testid="tty-hdr-cwd-deleted"
            className="shrink-0 rounded bg-signal-red/15 px-1 text-[10px] text-signal-red"
          >
            deleted
          </span>
        )}
      </span>
      <span aria-hidden="true" className="mx-0.5 h-3.5 w-px shrink-0 bg-border" />
    </>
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
