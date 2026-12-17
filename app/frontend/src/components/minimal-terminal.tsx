import { useEffect, useRef, useState, type ChangeEvent, type KeyboardEvent, type RefObject } from "react";
import {
  autoUpdate,
  flip,
  FloatingPortal,
  offset,
  shift,
  useClick,
  useDismiss,
  useFloating,
  useInteractions,
  useRole,
} from "@floating-ui/react";
import { DetailsPopover } from "./details-popover";
import {
  CONTEXT_HIGH_PERCENT,
  CONTEXT_WARN_PERCENT,
  getContextParts,
  getModelParts,
} from "./sidebar/registers";
import { useActionChord } from "@/hooks/use-action-chord";
import { useCopyFeedback } from "@/hooks/use-copy-feedback";
import { useOccludes } from "@/hooks/use-occludes";
import { activePaneCwd } from "@/lib/open-in-app";
import { EXPORT_EVENT, type ExportAction } from "@/lib/terminal-export";
import { TERMINAL_FIND_OPEN_EVENT } from "@/lib/terminal-find";
import type { WindowInfo } from "@/types";
import { resolveWindowCliDisplayName } from "./cli-icons";
import { controlClass } from "./control";
import { MENU_ROW_KBD_CLASS } from "./controls";
import { StatusDot } from "./status-dot";
import { Tip } from "./tip";
import { ExportGlyph, FindGlyph } from "./top-bar-icons";
import { FolderGlyph, TTY_TELEMETRY_FOLD_WIDTHS } from "./tty-header-telemetry";
import { VERB_BUTTON_BASE } from "./pane-segment";

const fieldClass = "inline-flex h-[30px] min-w-0 items-center gap-[7px]";
const copyFieldClass = `${fieldClass} rounded px-1 hover:bg-bg-card hover:text-accent`;
// Sibling `paneActions` (PaneSegment + CopyLink + PopOut + ▾) sit outside
// `TerminalHeading` whereas split `tileWidth` includes right-side tile verbs.
// Adding this offset aligns solo Row 2 with `TTY_TELEMETRY_FOLD_WIDTHS`.
const ROW2_RIGHT_ACTIONS_OFFSET_PX = 148;

export interface TerminalHeadingRename {
  editing: boolean;
  draft: string;
  inputRef: RefObject<HTMLInputElement | null>;
  startEdit: () => void;
  onChange: (e: ChangeEvent<HTMLInputElement>) => void;
  onBlur: () => void;
  onKeyDown: (e: KeyboardEvent<HTMLInputElement>) => void;
}

function AgentDetailsContent({ win }: { win: WindowInfo }) {
  const name = resolveWindowCliDisplayName(win);
  const model = getModelParts(win);
  const usage = getContextParts(win);
  const speed = usage?.tpsText?.replace("t/s", " t/s");
  return (
    <>
      <div className="mb-2 border-b border-border pb-2 font-sans text-sm font-semibold">
        {win.name} <span className="font-normal text-text-secondary">· {name}</span>
      </div>
      <dl className="grid grid-cols-[1fr_auto] gap-2 text-right [&_dt]:text-left [&_dt]:font-sans [&_dt]:text-text-secondary">
        {model && <><dt>Model</dt><dd className="max-w-[18ch] break-all">{model.modelText}</dd></>}
        {model?.effortText && <><dt>Reasoning effort</dt><dd className="capitalize">{model.effortText}</dd></>}
        {usage?.percentText && <><dt>Context used</dt><dd className={usage.percentColor}>{usage.percentText}</dd></>}
        {usage && <><dt>Tokens</dt><dd>{usage.tokensText.replace("/", " / ")}</dd></>}
        {speed && <><dt>Speed</dt><dd className="text-accent">{speed.replace("t/s", "tok/s")}</dd></>}
      </dl>
    </>
  );
}

/**
 * Right-aligned context usage pill (`[bar] pct · tokens · t/s`) + Agent details
 * popover, shared by Unified Row 2 (`TerminalHeading`) and Split TTY tile
 * headers (`SurfaceLayout`) so both TTY bars keep identical right-side anatomy
 * and responsive folding.
 */
export function TtyUsagePopover({
  win,
  tileWidth,
  hasRightActions = false,
  compact = false,
}: {
  win: WindowInfo;
  tileWidth?: number;
  /** Render a trailing hairline divider before adjacent right-side action controls. */
  hasRightActions?: boolean;
  /** Compact split-tile styling (adds data-no-tile-drag and compact padding/type). */
  compact?: boolean;
}) {
  const pane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0];
  const name = resolveWindowCliDisplayName(win);
  const usage = getContextParts(win);
  if (!usage) return null;

  const width = tileWidth !== undefined && tileWidth > 0 ? tileWidth : Number.POSITIVE_INFINITY;
  const ctxPct =
    usage.percent !== undefined ? Math.max(0, Math.min(100, usage.percent)) : undefined;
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
  // When capacity is unknown (`percentText` absent), keep `tokensText` at every
  // width so the context trigger never renders blank.
  const showTokens = !usage.percentText || width >= TTY_TELEMETRY_FOLD_WIDTHS.tokens;
  const showTps = Boolean(usage.tpsText) && width >= TTY_TELEMETRY_FOLD_WIDTHS.tps;
  const hasPrimary = Boolean(usage.percentText || showTokens);
  if (!hasPrimary && !showTps) return null;

  const popoverKey = `${pane?.paneId ?? win.windowId}-usage`;
  return (
    <div
      className={
        compact
          ? `flex shrink-0 items-center${hasRightActions ? " border-r border-border pr-1.5 mr-0.5" : ""}`
          : `ml-auto flex shrink-0 items-center${hasRightActions ? " border-r border-border pr-[14px]" : ""}`
      }
    >
      <DetailsPopover
        key={popoverKey}
        label="Agent details"
        name={name}
        triggerTestId="tty-hdr-ctx"
        noTileDrag={compact}
        triggerAriaLabel={`Agent usage details: ${name}`}
        triggerClassName={
          compact
            ? "rk-shell-no-drag inline-flex shrink-0 min-w-[24px] items-center justify-center gap-1.5 whitespace-nowrap rounded px-1 py-0.5 text-[11px] tabular-nums text-text-secondary transition-colors hover:bg-bg-card hover:text-text-primary"
            : "rk-shell-no-drag inline-flex shrink-0 min-w-[24px] items-center justify-center gap-1.5 whitespace-nowrap rounded px-1.5 py-0.5 text-xs tabular-nums text-text-secondary transition-colors hover:bg-bg-card hover:text-text-primary"
        }
        trigger={
          <>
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
            {usage.percentText && (
              <span className={ctxPctColor} title="Context used">
                {usage.percentText}
              </span>
            )}
            {showTokens && (
              <>
                {usage.percentText && (
                  <span aria-hidden="true" className="text-text-secondary/50">
                    ·
                  </span>
                )}
                <span
                  data-testid="tty-hdr-ctx-tokens"
                  className="text-text-secondary"
                  title={usage.titleText}
                >
                  {usage.tokensText}
                </span>
              </>
            )}
            {showTps && usage.tpsText && (
              <>
                {hasPrimary && (
                  <span aria-hidden="true" className="text-text-secondary/50">
                    ·
                  </span>
                )}
                <span data-testid="tty-hdr-ctx-tps" title="Tokens per second">
                  {usage.tpsText}
                </span>
              </>
            )}
          </>
        }
      >
        <AgentDetailsContent win={win} />
      </DetailsPopover>
    </div>
  );
}

export function TerminalHeading({
  win,
  server,
  rename,
  showTelemetry = true,
  hasRightActions = false,
}: {
  win: WindowInfo;
  server: string;
  rename?: TerminalHeadingRename;
  /** Promote agent telemetry ([CLI · model] + usage) into Row 2 (solo local tty only). */
  showTelemetry?: boolean;
  /** True when right-side controls (e.g. paneActions) follow the usage pill so a divider separates them. */
  hasRightActions?: boolean;
}) {
  const { copiedKey, copy } = useCopyFeedback<"branch" | "folder">();
  const headingRef = useRef<HTMLDivElement>(null);
  const [headingWidth, setHeadingWidth] = useState(0);
  useEffect(() => {
    const el = headingRef.current;
    if (!el) return;
    const measure = () => setHeadingWidth(Math.round(el.clientWidth));
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const pane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0];
  const branch = pane?.gitBranch;
  const cwd = activePaneCwd(win);
  const deleted = pane?.cwdMissing === true;
  const folder = cwd.split("/").filter(Boolean).pop() ?? cwd;

  const name = resolveWindowCliDisplayName(win);
  const model = getModelParts(win);
  const usage = getContextParts(win);
  const hasDetails = Boolean(model || usage);
  const usageWidth =
    headingWidth > 0 ? headingWidth + (hasRightActions ? ROW2_RIGHT_ACTIONS_OFFSET_PX : 0) : undefined;

  const chipLabel = model ? `${name} · ${model.displayText}` : name;
  const chipClass =
    "rk-terminal-model rk-shell-no-drag inline-flex h-[22px] max-w-[34ch] shrink-0 items-center gap-1.5 rounded border border-border bg-bg-primary/40 px-1.5 text-[11px] leading-none text-text-secondary";

  const handleStartRename = () => {
    if (rename) rename.startEdit();
    else document.dispatchEvent(new CustomEvent("window-heading:rename"));
  };

  const popoverKey = pane?.paneId ?? win.windowId;
  const renameChord = useActionChord("rename-window");

  return (
    <div
      ref={headingRef}
      role="group"
      aria-label={`Tab: ${win.name}`}
      data-testid="minimal-terminal-heading"
      className="rk-terminal-heading flex min-w-0 flex-1 items-center gap-[14px] font-mono text-[13px] leading-[18px] text-text-primary [&_svg]:size-4"
    >
      {/* StatusDot stays pinned outside the button/input swap so neither the
          icon nor the tab name text shifts horizontally when renaming. */}
      <div className="inline-flex h-[30px] min-w-0 shrink items-center gap-[7px]">
        <span className="inline-flex shrink-0 items-center" data-testid="minimal-terminal-status-dot">
          <StatusDot win={win} server={server} isSelected />
        </span>
        {rename?.editing ? (
          <input
            ref={rename.inputRef}
            type="text"
            value={rename.draft}
            onChange={rename.onChange}
            onBlur={rename.onBlur}
            onKeyDown={rename.onKeyDown}
            aria-label="Tab name"
            style={{ width: `${Math.max(rename.draft.length + 1, 3)}ch` }}
            className="min-w-0 border-b border-accent-green bg-transparent px-0 py-0 text-left font-mono text-[13px] font-semibold leading-[18px] text-text-primary outline-none"
          />
        ) : (
          <Tip label="Click to rename" kbd={renameChord}>
            <button
              type="button"
              onClick={handleStartRename}
              aria-label={`Rename tab ${win.name}`}
              className="inline-flex min-w-0 max-w-[24ch] items-center rounded-t border-b border-transparent px-0 py-0 text-left font-mono text-[13px] font-semibold leading-[18px] text-text-primary hover:bg-bg-card"
            >
              <span className="truncate">{win.name}</span>
            </button>
          </Tip>
        )}
      </div>

      {showTelemetry && (
        hasDetails ? (
          <DetailsPopover
            key={`${popoverKey}-chip`}
            label="Agent details"
            name={name}
            triggerClassName={`${chipClass} cursor-pointer transition-colors hover:border-accent-green hover:bg-bg-card hover:text-text-primary`}
            trigger={<span className="truncate">{chipLabel}</span>}
          >
            <AgentDetailsContent win={win} />
          </DetailsPopover>
        ) : (
          <span className={chipClass}>
            <span className="truncate">{chipLabel}</span>
          </span>
        )
      )}

      {branch && (
        <Tip label={branch} note="Copy git branch">
          <button type="button" aria-label="Copy git branch" className={copyFieldClass} onClick={() => copy("branch", branch)}>
            <span aria-hidden="true" className="text-[16px] text-text-secondary">⑂</span>
            <span className="max-w-[22ch] truncate">{copiedKey === "branch" ? "Copied ✓" : branch}</span>
          </button>
        </Tip>
      )}
      {(cwd || deleted) && (
        <Tip label={cwd || "Working directory no longer exists"} note={deleted ? "Directory deleted" : "Copy full path"}>
          <button
            type="button"
            aria-label={deleted ? "Working directory deleted" : "Copy working directory path"}
            className={copyFieldClass}
            disabled={!cwd}
            onClick={() => copy("folder", cwd)}
          >
            <FolderGlyph cwdMissing={deleted} />
            <span className={`max-w-[22ch] truncate ${deleted ? "text-signal-red" : ""}`}>{copiedKey === "folder" ? "Copied ✓" : folder}</span>
            {deleted && <span className="text-signal-red">deleted</span>}
          </button>
        </Tip>
      )}

      {showTelemetry && <TtyUsagePopover win={win} tileWidth={usageWidth} hasRightActions={hasRightActions} />}
    </div>
  );
}

const agentChatExportsByAction: [ExportAction, string][] = [
  ["chat-md", "Download chat transcript (.md)"],
  ["chat-bundle", "Export chat bundle (.tar.gz)"],
];

/**
 * Shared TTY surface overflow chevron (`▾`) mounted at the right end of BOTH
 * Unified Row 2 (solo tty) and Split TTY tile headers. Holds strictly the
 * extra pane-scoped TTY actions (`Find in terminal`, plus top-level agent chat
 * exports when `canExportChat` is true) with zero duplication of controls
 * already visible on the TTY bar. Returns `null` on non-primary / foreign
 * split TTY tiles (`canFindAndExport === false`).
 */
export function TtyOverflowMenu({
  canExportChat = false,
  canFindAndExport = true,
  onFind,
  onExport,
}: {
  canExportChat?: boolean;
  canFindAndExport?: boolean;
  onFind?: () => void;
  onExport?: (action: ExportAction) => void;
}) {
  const [open, setOpen] = useState(false);
  const shortcut = useActionChord("terminal-find");
  const { refs, floatingStyles, context } = useFloating({
    open,
    onOpenChange: setOpen,
    placement: "bottom-end",
    strategy: "fixed",
    middleware: [offset(6), flip(), shift({ padding: 8 })],
    whileElementsMounted: autoUpdate,
  });
  const { getReferenceProps, getFloatingProps } = useInteractions([
    useClick(context),
    useDismiss(context),
    useRole(context, { role: "menu" }),
  ]);
  useOccludes("transient", open);

  if (!canFindAndExport) return null;

  const triggerFind = () => {
    setOpen(false);
    if (onFind) onFind();
    else document.dispatchEvent(new CustomEvent(TERMINAL_FIND_OPEN_EVENT));
  };

  const triggerExport = (action: ExportAction) => {
    setOpen(false);
    if (onExport) onExport(action);
    else document.dispatchEvent(new CustomEvent(EXPORT_EVENT, { detail: { action } }));
  };

  return (
    <>
      <Tip label={open ? undefined : "More terminal actions"}>
        <button
          ref={refs.setReference}
          type="button"
          data-no-tile-drag
          aria-label="More terminal actions"
          aria-haspopup="menu"
          aria-expanded={open}
          className={controlClass({
            variant: "toggle",
            base: VERB_BUTTON_BASE,
            rest: "text-text-secondary hover:bg-bg-card hover:text-text-primary",
            ringed: true,
            pressed: open,
          })}
          {...getReferenceProps()}
        >
          <svg
            width="12"
            height="12"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2.2"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <polyline points="6 9 12 15 18 9" />
          </svg>
        </button>
      </Tip>
      {open && (
        <FloatingPortal>
          <div
            ref={refs.setFloating}
            style={floatingStyles}
            {...getFloatingProps()}
            role="menu"
            aria-label="More terminal actions"
            data-testid="tty-overflow-menu"
            className="rk-shell-no-drag z-50 min-w-[230px] rounded-md border border-border bg-bg-primary py-1.5 font-mono text-xs text-text-primary shadow-lg"
          >
            <button
              type="button"
              role="menuitem"
              tabIndex={-1}
              className={controlClass({ variant: "menu-row" })}
              onClick={triggerFind}
            >
              <FindGlyph />
              <span className="flex-1 whitespace-nowrap">Find in terminal</span>
              {shortcut && <kbd aria-hidden="true" className={MENU_ROW_KBD_CLASS}>{shortcut}</kbd>}
            </button>
            {canExportChat && (
              <>
                <div aria-hidden="true" className="my-1 h-px bg-border" />
                {agentChatExportsByAction.map(([action, label]) => (
                  <button
                    key={action}
                    type="button"
                    role="menuitem"
                    tabIndex={-1}
                    className={controlClass({ variant: "menu-row" })}
                    onClick={() => triggerExport(action)}
                  >
                    <ExportGlyph />
                    <span className="flex-1 whitespace-nowrap">{label}</span>
                  </button>
                ))}
              </>
            )}
          </div>
        </FloatingPortal>
      )}
    </>
  );
}
