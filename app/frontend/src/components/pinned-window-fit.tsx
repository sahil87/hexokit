import { useState, type ComponentProps } from "react";
import { fitWindow } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";
import { Control } from "@/components/control";
import { TerminalClient } from "@/components/terminal-client";
import { Tip } from "@/components/tip";
import { useToast } from "@/components/toast";
import type { WindowInfo } from "@/types";

const FIT_TOOLTIP = "Remove the size pin so this tab follows its viewers";

export type WindowGeometry = Pick<WindowInfo, "width" | "height" | "sizePinned">;

type Grid = {
  cols: number;
  rows: number;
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
}: {
  server: string;
  windowId: string;
  window: WindowGeometry | null;
  grid: Grid | null;
}) {
  const { addToast } = useToast();
  const [pending, setPending] = useState(false);
  const { sizePinned, width = 0, height = 0 } = window ?? {};
  if (sizePinned !== true || !(width > 0 && height > 0)) {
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
    <div className="@container/fit flex shrink-0 items-center justify-end whitespace-nowrap font-mono text-xs text-text-secondary">
      {/* The pinned label gets first claim on the text space left by Fit. */}
      <div className="flex min-w-0 flex-1 items-center pl-1 @max-[5rem]/fit:hidden">
        <span className="max-w-full shrink-0 truncate">Pinned {width}×{height}</span>
        {grid && <span className="min-w-0 flex-1 truncate indent-1.5">· this view {grid.cols}×{grid.rows}</span>}
      </div>
      <span className="shrink-0 px-1.5 @max-[10rem]/fit:hidden" aria-hidden="true">·</span>
      <Tip label={FIT_TOOLTIP}>
        <Control
          variant="icon"
          box="height"
          className="mr-1 w-10 max-w-full shrink-0 overflow-hidden text-text-primary @max-[3rem]/fit:mr-0"
          aria-label="Fit to viewers"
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
  const [grid, setGrid] = useState<Grid | null>(null);

  const onGridChange = (cols: number, rows: number) => {
    setGrid((previous) =>
      previous?.cols === cols && previous.rows === rows ? previous : { cols, rows },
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
      />
      <TerminalClient {...terminalProps} onGridChange={onGridChange} />
    </div>
  );
}
