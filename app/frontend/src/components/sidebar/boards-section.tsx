import { useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import { useBoards, useBuiltinBoardSummaries } from "@/hooks/use-boards";
import { useBoardListReorder } from "@/hooks/use-board-list-reorder";
import { usePinActions } from "@/hooks/use-pin-actions";
import { pinWindow } from "@/api/boards";
import { writeLastPinnedBoard } from "@/lib/last-pinned-board";
import { parseDragSelectionKeys } from "@/lib/selection";
import { batchToast, executeSelectionBatch } from "@/lib/palette/selection";
import { builtinBoard } from "@/lib/builtin-boards";
import { computeRoleBoardToggleTarget, type RoleBoardName } from "@/lib/role-board-toggle";
import { chordHintFor } from "@/lib/keybindings";
import { useKeybindings } from "@/hooks/use-keybindings";
import { useActiveBoardName } from "@/hooks/use-active-board";
import { Tip, TipGroup } from "@/components/tip";
import { useToast } from "@/components/toast";
import { PinIcon } from "@/components/pin-icon";
import { WaitingBadge } from "@/components/waiting-badge";
import { ConductorIcon, HeadsetIcon } from "./icons";
import { CollapsiblePanel } from "./collapsible-panel";

/** Marker MIME the window-row drag start (sidebar/index.tsx) sets alongside
 *  its generic application/json payload, so foreign drop targets (these board
 *  rows) can gate on `dataTransfer.types` during dragover — payload data stays
 *  sealed until drop, and application/json is too generic to gate on. Mirrors
 *  the dedicated-MIME convention of the reorder hooks. */
export const WINDOW_DRAG_MIME = "application/x-window-drag";

function boardRowClass(active: boolean) {
  return `w-full flex items-center justify-between gap-2 pl-5 pr-2 py-px text-left transition-colors min-h-[24px] coarse:min-h-[36px] ${
    active
      ? "bg-bg-chrome-raised text-text-primary font-medium"
      : "text-text-secondary hover:text-text-primary hover:bg-bg-chrome-raised"
  }`;
}

function fleetPillClass(active: boolean) {
  return `w-full flex items-center justify-between gap-1 px-1.5 py-0.5 rounded border text-left transition-colors min-h-[26px] coarse:min-h-[36px] ${
    active
      ? "bg-accent-green/15 border-accent-green text-text-primary font-medium"
      : "bg-bg-card border-border text-text-secondary hover:text-text-primary hover:bg-bg-chrome-raised"
  }`;
}

function fleetDotClass(memberCount: number, activeCount = 0, waitingCount = 0) {
  if (waitingCount > 0) {
    return "w-[7px] h-[7px] rounded-full shrink-0 bg-signal-yellow rk-waiting-halo";
  }
  if (activeCount > 0) {
    return "w-[7px] h-[7px] rounded-full shrink-0 bg-accent-green";
  }
  if (memberCount > 0) {
    return "w-[7px] h-[7px] rounded-full shrink-0 bg-text-secondary";
  }
  return "w-[7px] h-[7px] rounded-full shrink-0 border border-dashed border-text-secondary/60";
}

/**
 * Always-on 2-column command strip for the built-in `Conductors` and
 * `Operators` role boards, rendered as the first desktop row of `Sidebar`
 * (`33px` tall so the `border-t-[3px]` of the section below aligns with the
 * `>_ Terminal` tile header's `h-[35px] border-b-[3px]`) so collapsing or
 * hiding `BoardsSection` never hides the fleet views.
 */
export function FleetStrip() {
  const builtins = useBuiltinBoardSummaries();
  const navigate = useNavigate();
  const activeBoardName = useActiveBoardName();
  const { bindings, host } = useKeybindings();

  return (
    <TipGroup>
      <ul
        data-testid="fleet-strip"
        className="grid grid-cols-2 gap-1 px-1.5 h-[33px] coarse:h-auto coarse:py-1 items-center shrink-0"
      >
        {builtins.map((board) => {
          const { name, label, memberCount } = board;
          const activeCount = "activeCount" in board && typeof board.activeCount === "number" ? board.activeCount : 0;
          const waitingCount = "waitingCount" in board && typeof board.waitingCount === "number" ? board.waitingCount : 0;
          const isActive = activeBoardName !== null && builtinBoard(activeBoardName)?.name === name;
          const chord = chordHintFor(`board-switch-${name}`, bindings, host.platform);
          return (
            <li key={name} className="min-w-0">
              <Tip label={label} kbd={chord}>
                <button
                  type="button"
                  onClick={() => navigate(computeRoleBoardToggleTarget(name as RoleBoardName, activeBoardName))}
                  aria-current={isActive ? "page" : undefined}
                  aria-label={`${label}, ${memberCount} ${memberCount === 1 ? "member" : "members"}`}
                  className={fleetPillClass(isActive)}
                >
                  <span className="flex items-center gap-1 min-w-0">
                    <span
                      data-testid={`fleet-dot-${name}`}
                      aria-hidden="true"
                      className={fleetDotClass(memberCount, activeCount, waitingCount)}
                    />
                    <span
                      aria-hidden="true"
                      className={`shrink-0 inline-flex ${name === "conductors" ? "text-signal-purple" : ""}`}
                    >
                      {name === "conductors" ? <ConductorIcon /> : <HeadsetIcon />}
                    </span>
                    <span className="truncate text-xs">{label}</span>
                  </span>
                  <span className="flex items-center gap-1 shrink-0">
                    {waitingCount > 0 ? <WaitingBadge count={waitingCount} /> : null}
                    <span className="text-xs text-text-secondary shrink-0 tabular-nums">{memberCount}</span>
                  </span>
                </button>
              </Tip>
            </li>
          );
        })}
      </ul>
    </TipGroup>
  );
}

export function BoardsSection({
  onSidebarResizeStart,
}: {
  onSidebarResizeStart?: (e: React.PointerEvent<HTMLDivElement>) => void;
} = {}) {
  const { boards } = useBoards();
  const { addToast } = useToast();
  const { orderedBoards, getTileProps, isDragging, draggingName } = useBoardListReorder(
    boards,
    addToast,
  );
  const navigate = useNavigate();
  const activeBoardName = useActiveBoardName();
  const { pin } = usePinActions();
  // Board name currently highlighted as the window-drag drop target (drag-to-
  // pin), or null. Local hover feedback only — set on marker-gated dragover,
  // cleared on dragleave/drop.
  const [windowDropTarget, setWindowDropTarget] = useState<string | null>(null);

  const isHintMode = boards.length === 0;

  return (
    <CollapsiblePanel
      title="Boards"
      storageKey="hexokit-panel-boards"
      defaultOpen
      resizable
      minHeight={48}
      autoHeightWhenUnset
      onCornerPointerDown={onSidebarResizeStart}
      contentClassName=""
      headerRight={
        // The shared PinIcon visually links the window-row pin affordance to
        // where pins land; leads the count and stays in zero-board hint mode.
        <span className="flex items-center gap-1.5 text-text-secondary">
          <PinIcon />
          {boards.length > 0 ? <span className="text-xs">{boards.length}</span> : null}
        </span>
      }
    >
      {isHintMode ? (
        <div className="pl-5 pr-2 py-2 text-xs text-text-secondary">
          Pin a tab to start a board
        </div>
      ) : (
        <ul className="flex flex-col">
          {orderedBoards.map((b) => {
            const isActive = b.name === activeBoardName;
            const drag = getTileProps(b.name);
            const isDragSource = isDragging && draggingName === b.name;
            const isWindowDropTarget = windowDropTarget === b.name;
            // Full-bleed rows: the former 12px `ml-3` list indent lives in the
            // button's left padding (pl-5 = 12 + the old px-2's 8), so the
            // active/hover fills span the sidebar edge-to-edge while the board
            // name keeps its x-position.
            return (
              <li key={b.name}>
                <button
                  type="button"
                  draggable={drag.draggable}
                  onDragStart={drag.onDragStart}
                  onDragOver={(e) => {
                    // Window drag (drag-to-pin): accept with a copy cursor (pin
                    // LINKS the window — dual presence, not a move) and ring
                    // the row. Otherwise fall through to board-list reorder.
                    if (!e.dataTransfer.types.includes(WINDOW_DRAG_MIME)) {
                      drag.onDragOver(e);
                      return;
                    }
                    e.preventDefault();
                    e.dataTransfer.dropEffect = "copy";
                    setWindowDropTarget(b.name);
                  }}
                  onDragEnd={drag.onDragEnd}
                  onDragLeave={() => {
                    setWindowDropTarget((prev) => (prev === b.name ? null : prev));
                  }}
                  onDrop={(e) => {
                    if (!e.dataTransfer.types.includes(WINDOW_DRAG_MIME)) {
                      drag.onDrop(e);
                      return;
                    }
                    e.preventDefault();
                    setWindowDropTarget(null);
                    // Payload shape mirrors the window drag start's JSON. No
                    // client-side gating (cross-server, already-pinned): the
                    // backend's re-stamp/no-op semantics decide, matching the
                    // popover path.
                    let parsed: unknown;
                    try {
                      parsed = JSON.parse(e.dataTransfer.getData("application/json"));
                    } catch {
                      return; // malformed payload — ignore, mirroring handleDrop
                    }
                    // JSON.parse can legally yield null/primitives — narrow
                    // before reading properties so those are ignored too.
                    if (
                      typeof parsed === "object" &&
                      parsed !== null &&
                      "server" in parsed &&
                      typeof parsed.server === "string" &&
                      "windowId" in parsed &&
                      typeof parsed.windowId === "string"
                    ) {
                      const keys = parseDragSelectionKeys("keys" in parsed ? parsed.keys : undefined);
                      if (keys !== null) {
                        void executeSelectionBatch(keys, ({ server, windowId }) =>
                          pinWindow(server, windowId, b.name),
                        ).then((result) => {
                          if (result.failedKeys.length < keys.length) writeLastPinnedBoard(b.name);
                          const { message, failed } = batchToast(
                            { success: "Pinned", failure: "Pinned", noun: "tab", qualifier: ` to ${b.name}` },
                            keys.length,
                            result,
                          );
                          addToast(message, failed ? "error" : undefined);
                        });
                        return;
                      }
                      pin(parsed.server, parsed.windowId, b.name);
                    }
                  }}
                  onClick={() => navigate({ to: "/board/$name", params: { name: b.name } })}
                  aria-current={isActive ? "page" : undefined}
                  className={`${boardRowClass(isActive)}${isDragSource ? " opacity-50" : ""}`}
                  // Drop-target ring mirrors the session cross-move highlight
                  // in session-row.tsx (isSessionDropTarget).
                  style={
                    isWindowDropTarget
                      ? { boxShadow: "inset 0 0 0 2px var(--color-accent)", borderRadius: "4px" }
                      : undefined
                  }
                >
                  <span className="truncate text-xs">{b.name}</span>
                  <span className="text-xs text-text-secondary shrink-0">{b.pinCount}</span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </CollapsiblePanel>
  );
}
