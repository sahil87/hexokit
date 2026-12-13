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
import { FolderGlyph } from "./tty-header-telemetry";

const fieldClass = "inline-flex min-w-0 items-center gap-1 rounded px-1 h-6 hover:bg-bg-card hover:text-text-primary";

export function TerminalHeading({ win, server }: { win: WindowInfo; server: string }) {
  const { copiedKey, copy } = useCopyFeedback<"branch" | "folder">();
  const pane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0];
  const branch = pane?.gitBranch;
  const cwd = activePaneCwd(win);
  const deleted = pane?.cwdMissing === true;
  const folder = cwd.split("/").filter(Boolean).pop() ?? cwd;

  return (
    <div data-testid="minimal-terminal-heading" className="flex min-w-0 items-center gap-1.5 font-mono text-xs text-text-secondary">
      <StatusDot win={win} server={server} isSelected />
      <span className="max-w-[16ch] truncate text-text-primary">{resolveWindowCliDisplayName(win)}</span>
      {branch && (
        <Tip label={branch} note="Copy git branch">
          <button type="button" aria-label="Copy git branch" className={fieldClass} onClick={() => copy("branch", branch)}>
            <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" className="h-3.5 w-3.5 shrink-0" aria-hidden="true">
              <circle cx="4" cy="3" r="2" /><circle cx="4" cy="13" r="2" /><circle cx="12" cy="3" r="2" />
              <path d="M4 5v6m8-6c0 4-8 2-8 6" />
            </svg>
            <span className="truncate">{copiedKey === "branch" ? "Copied ✓" : branch}</span>
          </button>
        </Tip>
      )}
      {(cwd || deleted) && (
        <Tip label={cwd || "Working directory no longer exists"} note={deleted ? "Directory deleted" : "Copy full path"}>
          <button
            type="button"
            aria-label={deleted ? "Working directory deleted" : "Copy working directory path"}
            className={fieldClass}
            disabled={!cwd}
            onClick={() => copy("folder", cwd)}
          >
            <FolderGlyph cwdMissing={deleted} />
            <span className="truncate">{copiedKey === "folder" ? "Copied ✓" : folder}</span>
            {deleted && <span className="text-signal-red">deleted</span>}
          </button>
        </Tip>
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
        <span className="flex-1">Find in terminal</span>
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
      <span className="flex-1">Copy pane ID</span>
      <span className="text-text-secondary">{paneId}</span>
    </button>
  );
}
