import type { ChangeEvent, KeyboardEvent, RefObject } from "react";
import { DetailsPopover } from "./details-popover";
import { getContextParts, getModelParts } from "./sidebar/registers";
import { useActionChord } from "@/hooks/use-action-chord";
import { useCopyFeedback } from "@/hooks/use-copy-feedback";
import { copyToClipboard } from "@/lib/clipboard";
import { activePaneCwd } from "@/lib/open-in-app";
import { EXPORT_EVENT, type ExportAction } from "@/lib/terminal-export";
import { TERMINAL_FIND_OPEN_EVENT } from "@/lib/terminal-find";
import type { WindowInfo } from "@/types";
import { resolveWindowCliDisplayName } from "./cli-icons";
import { controlClass } from "./control";
import { MENU_ROW_KBD_CLASS } from "./controls";
import { StatusDot } from "./status-dot";
import { Tip } from "./tip";
import { useToast } from "./toast";
import { ExportGlyph, FindGlyph } from "./top-bar-icons";
import { MenuDisclosure } from "./top-bar-overflow-menu";
import { CopyIcon } from "./tmux-commands-dialog";
import { FolderGlyph } from "./tty-header-telemetry";

const fieldClass = "inline-flex h-[30px] min-w-0 items-center gap-[7px]";
const copyFieldClass = `${fieldClass} rounded px-1 hover:bg-bg-card hover:text-accent`;

export interface TerminalHeadingRename {
  editing: boolean;
  draft: string;
  inputRef: RefObject<HTMLInputElement | null>;
  startEdit: () => void;
  onChange: (e: ChangeEvent<HTMLInputElement>) => void;
  onBlur: () => void;
  onKeyDown: (e: KeyboardEvent<HTMLInputElement>) => void;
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
  const pane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0];
  const branch = pane?.gitBranch;
  const cwd = activePaneCwd(win);
  const deleted = pane?.cwdMissing === true;
  const folder = cwd.split("/").filter(Boolean).pop() ?? cwd;

  const name = resolveWindowCliDisplayName(win);
  const model = getModelParts(win);
  const usage = getContextParts(win);
  const speed = usage?.tpsText?.replace("t/s", " t/s");
  const hasDetails = Boolean(model || usage);

  const chipLabel = model ? `${name} · ${model.modelText}` : name;
  const chipClass =
    "rk-terminal-model rk-shell-no-drag inline-flex h-[22px] max-w-[26ch] shrink-0 items-center gap-1.5 rounded border border-border bg-bg-primary/40 px-1.5 text-[11px] leading-none text-text-secondary";

  const agentDetailsContent = (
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

  const handleStartRename = () => {
    if (rename) rename.startEdit();
    else document.dispatchEvent(new CustomEvent("window-heading:rename"));
  };

  const popoverKey = pane?.paneId ?? win.windowId;

  return (
    <div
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
          <Tip label="Click to rename">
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
            {agentDetailsContent}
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

      {showTelemetry && (usage?.percentText || speed) && (
        <div
          className={`ml-auto flex shrink-0 items-center${
            hasRightActions ? " border-r border-border pr-[14px]" : ""
          }`}
        >
          <DetailsPopover
            key={`${popoverKey}-usage`}
            label="Agent details"
            name={name}
            triggerAriaLabel={`Agent usage details: ${name}`}
            triggerClassName="rk-shell-no-drag inline-flex items-center gap-[7px] whitespace-nowrap rounded px-1.5 py-0.5 text-xs tabular-nums text-text-secondary transition-colors hover:bg-bg-card hover:text-text-primary"
            trigger={
              <>
                {usage?.percentText && <span className={usage.percentColor} title="Context used">{usage.percentText}</span>}
                {usage?.percentText && speed && <span aria-hidden="true">·</span>}
                {speed && <span title="Tokens per second">{speed}</span>}
              </>
            }
          >
            {agentDetailsContent}
          </DetailsPopover>
        </div>
      )}
    </div>
  );
}

const exportsByAction: [ExportAction, string][] = [
  ["snapshot", "Download snapshot (.html)"],
  ["transcript", "Download transcript (.txt)"],
  ["copy-visible", "Copy visible screen"],
  ["history", "Download pane history"],
];

/** Use the same primary terminal and actions as the keyboard and palette. */
export function TerminalMenuRows({ altScreen }: { altScreen: boolean }) {
  const shortcut = useActionChord("terminal-find");
  return (
    <>
      <button
        type="button"
        role="menuitem"
        tabIndex={-1}
        className={controlClass({ variant: "menu-row" })}
        onClick={() => document.dispatchEvent(new CustomEvent(TERMINAL_FIND_OPEN_EVENT))}
      >
        <FindGlyph />
        <span className="flex-1 whitespace-nowrap">Find in terminal</span>
        {shortcut && <kbd aria-hidden="true" className={MENU_ROW_KBD_CLASS}>{shortcut}</kbd>}
      </button>
      <MenuDisclosure label="Export terminal output" icon={<ExportGlyph />}>
        {exportsByAction.map(([action, label]) => {
          const disabled = action === "history" && altScreen;
          return (
            <button
              key={action}
              type="button"
              role="menuitem"
              tabIndex={-1}
              disabled={disabled}
              className={controlClass({ variant: "menu-row", disabled })}
              onClick={() => document.dispatchEvent(new CustomEvent(EXPORT_EVENT, { detail: { action } }))}
            >
              {label}{disabled && " (no scrollback on alternate screen)"}
            </button>
          );
        })}
      </MenuDisclosure>
    </>
  );
}

export function RenameTabMenuRow() {
  const shortcut = useActionChord("window-rename");
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      className={controlClass({ variant: "menu-row" })}
      onClick={() => document.dispatchEvent(new CustomEvent("window-heading:rename"))}
    >
      <span className="w-[14px] shrink-0 text-center text-[11px]" aria-hidden="true">✎</span>
      <span className="flex-1 whitespace-nowrap">Rename tab</span>
      {shortcut && <kbd aria-hidden="true" className={MENU_ROW_KBD_CLASS}>{shortcut}</kbd>}
    </button>
  );
}

export function CopyPaneRow({ paneId }: { paneId: string }) {
  const { addToast } = useToast();
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      className={controlClass({ variant: "menu-row" })}
      onClick={async () => addToast(await copyToClipboard(paneId) ? "Pane ID copied" : "Copy failed — clipboard unavailable")}
    >
      <CopyIcon />
      <span className="flex-1">Copy pane ID</span>
      <span className="text-text-secondary">{paneId}</span>
    </button>
  );
}
