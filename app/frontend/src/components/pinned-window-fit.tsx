import { useRef, useState, type ComponentProps, type Ref } from "react";
import type { Terminal } from "@xterm/xterm";
import { fitWindow } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";
import { Control } from "@/components/control";
import { TerminalClient } from "@/components/terminal-client";
import { Tip } from "@/components/tip";
import { useToast } from "@/components/toast";
import type { WindowInfo } from "@/types";

const TMUX_STATUS_LINES = 1;
const FIT_LABEL = "Remove the size pin so this tab follows its viewers";

export type WindowGeometry = Pick<WindowInfo, "width" | "height" | "sizePinned">;

type Grid = {
  cols: number;
  rows: number;
  rowsWithoutNotice: number;
};

export async function requestWindowFit(
  server: string,
  windowId: string,
  addToast: ReturnType<typeof useToast>["addToast"],
) {
  try {
    await fitWindow(server, windowId);
  } catch (error) {
    addToast(error instanceof Error ? error.message : "Failed to fit tab", "error");
  }
}

export function buildFitWindowActions(
  window: Pick<WindowInfo, "windowId" | "sizePinned"> | null,
  onFit: (windowId: string) => void,
): PaletteAction[] {
  if (!window?.sizePinned) return [];
  return [{
    id: "window-fit-size",
    label: "Tab: Fit to Viewers",
    onSelect: () => onFit(window.windowId),
  }];
}

export function PinnedWindowFit({
  server,
  windowId,
  window,
  grid,
  rowRef,
}: {
  server: string;
  windowId: string;
  window: WindowGeometry | null;
  grid: Grid | null;
  rowRef?: Ref<HTMLDivElement>;
}) {
  const { addToast } = useToast();
  const [pending, setPending] = useState(false);
  if (!window?.sizePinned || !window.width || !window.height || !grid ||
      (window.width === grid.cols && window.height === grid.rowsWithoutNotice - TMUX_STATUS_LINES)) {
    return null;
  }

  const fit = async () => {
    setPending(true);
    try {
      await requestWindowFit(server, windowId, addToast);
    } finally {
      setPending(false);
    }
  };

  return (
    <div ref={rowRef} className="flex shrink-0 items-center gap-1.5 whitespace-nowrap px-1 font-mono text-xs text-text-secondary">
      <span className="shrink-0">Pinned {window.width}×{window.height}</span>
      <span className="min-w-0 flex-1 truncate">· this view {grid.cols}×{grid.rows}</span>
      <span aria-hidden="true">·</span>
      <Tip label={FIT_LABEL}>
        <Control
          variant="icon"
          box="height"
          className="min-w-10 shrink-0 px-2 text-text-primary"
          aria-label={FIT_LABEL}
          disabled={pending}
          onClick={fit}
        >
          Fit
        </Control>
      </Tip>
    </div>
  );
}

export function TerminalFitTile({
  pinnedWindow,
  ...terminalProps
}: Omit<ComponentProps<typeof TerminalClient>, "onGridChange"> & {
  pinnedWindow: WindowGeometry | null;
}) {
  const noticeRef = useRef<HTMLDivElement>(null);
  const [grid, setGrid] = useState<Grid | null>(null);

  const handleGridChange = (terminal: Terminal) => {
    const viewport = terminal.element?.parentElement;
    if (!viewport?.clientHeight || !viewport.clientWidth) return;
    const { cols, rows } = terminal;
    let rowsWithoutNotice = rows;
    if (noticeRef.current) {
      // Use the full tile height to keep the notice stable as it reserves space.
      // The rendered screen spans exactly `rows` cells vertically.
      const screenHeight = terminal.element?.querySelector(".xterm-screen")?.getBoundingClientRect().height;
      if (screenHeight) {
        const rowHeight = screenHeight / rows;
        rowsWithoutNotice = Math.floor((viewport.clientHeight + noticeRef.current.offsetHeight) / rowHeight);
      }
    }
    setGrid((previous) =>
      previous?.cols === cols && previous.rows === rows && previous.rowsWithoutNotice === rowsWithoutNotice
        ? previous
        : { cols, rows, rowsWithoutNotice },
    );
  };

  return (
    <div className="flex-1 min-h-0 py-0.5 px-1 flex flex-col">
      <PinnedWindowFit
        key={terminalProps.windowId}
        server={terminalProps.server}
        windowId={terminalProps.windowId}
        window={pinnedWindow}
        grid={grid}
        rowRef={noticeRef}
      />
      <TerminalClient {...terminalProps} onGridChange={handleGridChange} />
    </div>
  );
}
