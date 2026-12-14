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
const copyFieldClass = `${fieldClass} rounded hover:bg-bg-card hover:text-accent`;

export function TerminalHeading({ win, server }: { win: WindowInfo; server: string }) {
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
  const identity = (
    <>
      <StatusDot win={win} server={server} isSelected />
      <span className="max-w-[16ch] truncate font-semibold">{name}</span>
      {model && (
        <span className="rk-terminal-model max-w-[24ch] truncate text-xs text-text-secondary">
          · {model.modelText}
        </span>
      )}
    </>
  );

  return (
    <div
      role="group"
      aria-label={`Tab: ${win.name}`}
      data-testid="minimal-terminal-heading"
      className="rk-terminal-heading flex min-w-0 flex-1 items-center gap-[22px] font-mono text-[13px] leading-[18px] text-text-primary [&_svg]:size-4"
    >
      {model || usage ? (
        <DetailsPopover key={pane?.paneId ?? win.windowId} label="Agent details" name={name} trigger={identity}>
          <div className="mb-2 border-b border-border pb-2 font-sans text-sm font-semibold">{name}</div>
          <dl className="grid grid-cols-[1fr_auto] gap-2 text-right [&_dt]:text-left [&_dt]:font-sans [&_dt]:text-text-secondary">
            {model && <><dt>Model</dt><dd className="max-w-[18ch] break-all">{model.modelText}</dd></>}
            {model?.effortText && <><dt>Reasoning effort</dt><dd className="capitalize">{model.effortText}</dd></>}
            {usage?.percentText && <><dt>Context used</dt><dd className={usage.percentColor}>{usage.percentText}</dd></>}
            {usage && <><dt>Tokens</dt><dd>{usage.tokensText.replace("/", " / ")}</dd></>}
            {speed && <><dt>Speed</dt><dd className="text-accent">{speed.replace("t/s", "tok/s")}</dd></>}
          </dl>
        </DetailsPopover>
      ) : <span className={`${fieldClass} shrink-0`}>{identity}</span>}
      {branch && (
        <Tip label={branch} note="Copy git branch">
          <button type="button" aria-label="Copy git branch" className={copyFieldClass} onClick={() => copy("branch", branch)}>
            <span aria-hidden="true" className="text-[16px] text-text-secondary">⑂</span>
            <span className="max-w-[26ch] truncate">{copiedKey === "branch" ? "Copied ✓" : branch}</span>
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
            <span className={`max-w-[26ch] truncate ${deleted ? "text-signal-red" : ""}`}>{copiedKey === "folder" ? "Copied ✓" : folder}</span>
            {deleted && <span className="text-signal-red">deleted</span>}
          </button>
        </Tip>
      )}
      {(usage?.percentText || speed) && (
        <div className="ml-auto flex shrink-0 gap-[7px] whitespace-nowrap border-r border-border pr-[17px] text-xs tabular-nums text-text-secondary">
          {usage?.percentText && <span className={usage.percentColor} title="Context used">{usage.percentText}</span>}
          {usage?.percentText && speed && <span aria-hidden="true">·</span>}
          {speed && <span title="Tokens per second">{speed}</span>}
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
