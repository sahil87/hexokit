import { forwardRef, useCallback, useImperativeHandle, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent } from "react";
import type { ShellServer } from "@/lib/shell";
import { Tip } from "@/components/tip";
import { useTheme } from "@/contexts/theme-context";
import { hostColorInk, hostColorOutline } from "@/lib/host-colors";
import { deriveUIColors } from "@/themes";
import type { CssVarStyle } from "@/lib/shell-strip";
import {
  COMPACT_SQUARE_PITCH_PX,
  DRAG_THRESHOLD_PX,
  dragTarget,
  shellHostMenuRows,
  slotWhileDragging,
  SQUARE_PITCH_PX,
  squareDigit,
} from "@/lib/shell-strip";
import type { HostMenuFocus } from "./host-menu";

/**
 * The host squares of the desktop-shell titlebar strip: one fixed 18×18 square
 * per shell host, in shell list order (= the ⌥⌘1–9 / Alt+1–9 accelerator
 * order), plus the trailing `+` square. Geometry never changes — the active
 * host is a ring, a waiting background host an amber corner dot, digits sit
 * inside the square's own box — so hover, the key-hint chord and drag only
 * ever move a square by its own transform.
 *
 * Every square is a no-drag island (the rest of the band drags the window).
 * Click switches a background host; on the selected host it toggles the color
 * and host-actions popover. Right-click opens nothing. Shift+F10 / ContextMenu
 * opens actions only on the selected square. Hovering previews the host in the
 * nameplate. With the shell's optional `reorder` invoker a pointer drag (4px threshold, pointer capture)
 * or ⌥←/⌥→ reorders — each gesture reports ONE `onReorder`; without it the
 * squares neither drag nor reorder and click still switches.
 *
 * Keys on a focused square (roving tabindex, seated on the active square):
 * ←/→ and Home/End move focus, Enter/Space activate the native button click,
 * digits 1–9 switch to the Nth host, ⌥←/⌥→ reorder, Escape releases focus.
 */

export interface HostSquaresHandle {
  /** Seat focus on the active square. */
  focusActive: () => void;
  /** Whether keyboard focus is on one of the squares. */
  hasFocus: () => boolean;
}

export interface HostSquaresProps {
  servers: ShellServer[];
  platform: string;
  /** This view's own host color (live — a Settings pick repaints at once),
   *  overriding the projected one for the active square. */
  selfColor: string | null;
  canReorder: boolean;
  /** Subset of host indices to render directly when folded in `SidebarHead`. */
  visibleIndices?: number[];
  /** Number of hosts folded behind the `●+N` menu trigger (`> 0` renders it). */
  hiddenCount?: number;
  /** Compact SidebarHead geometry (16px squares, 6px gap, 3px active ring spread). */
  compactGap?: boolean;
  /** Show accelerator digits inside squares (e.g. while ⌥⌘/Alt is held). */
  hintsOn?: boolean;
  onSwitch: (id: string) => void;
  onHover: (id: string | null) => void;
  /** One committed reorder: move host `id` from `from` to `to`. */
  onReorder: (id: string, from: number, to: number) => void;
  onOpenMenu: (focus: HostMenuFocus, anchor: HTMLElement) => void;
  onOpenActions: (anchor: HTMLElement) => void;
  onDraggingChange: (dragging: boolean) => void;
  /** Escape on a square: give focus back to where it was. */
  onRelease: () => void;
}

interface DragState {
  id: string;
  fromSlot: number;
  toSlot: number;
  offset: number;
}

export const HostSquares = forwardRef<HostSquaresHandle, HostSquaresProps>(function HostSquares(
  {
    servers,
    platform,
    selfColor,
    canReorder,
    visibleIndices,
    hiddenCount = 0,
    compactGap = false,
    hintsOn = false,
    onSwitch,
    onHover,
    onReorder,
    onOpenMenu,
    onOpenActions,
    onDraggingChange,
    onRelease,
  },
  ref,
) {
  const rows = shellHostMenuRows(servers, platform);
  const displayEntries = (visibleIndices ?? rows.map((_, i) => i))
    .filter((i) => i >= 0 && i < rows.length)
    .map((index) => ({ row: rows[index], index }));
  const { theme } = useTheme();
  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;
  const containerRef = useRef<HTMLDivElement>(null);
  const [seatId, setSeatId] = useState<string | null>(null);
  const [drag, setDrag] = useState<DragState | null>(null);
  // The gesture in flight, kept in a ref: pointermove must read the latest
  // values without waiting for a render.
  const gestureRef = useRef<{
    id: string;
    fromSlot: number;
    toSlot: number;
    startX: number;
    moved: boolean;
  } | null>(null);
  const suppressClickRef = useRef(false);

  const activeId = rows.find((r) => r.active)?.id ?? rows[0]?.id ?? null;
  const seat = seatId !== null && displayEntries.some((e) => e.row.id === seatId)
    ? seatId
    : (displayEntries.some((e) => e.row.id === activeId) ? activeId : displayEntries[0]?.row.id ?? null);

  const squareEl = useCallback((id: string): HTMLElement | null => {
    const container = containerRef.current;
    if (!container) return null;
    for (const el of container.querySelectorAll<HTMLElement>("[data-host-id]")) {
      if (el.dataset.hostId === id) return el;
    }
    return null;
  }, []);

  const focusSquare = useCallback(
    (id: string) => {
      setSeatId(id);
      squareEl(id)?.focus();
    },
    [squareEl],
  );

  useImperativeHandle(
    ref,
    () => ({
      focusActive: () => {
        if (activeId !== null) focusSquare(activeId);
      },
      hasFocus: () => {
        const container = containerRef.current;
        return container !== null && container.contains(document.activeElement);
      },
    }),
    [activeId, focusSquare],
  );

  const endGesture = useCallback(
    (commit: boolean) => {
      const gesture = gestureRef.current;
      gestureRef.current = null;
      if (!gesture?.moved) return;
      suppressClickRef.current = true;
      setDrag(null);
      onDraggingChange(false);
      if (commit && gesture.toSlot !== gesture.fromSlot) {
        const fromReal = displayEntries[gesture.fromSlot]?.index;
        const toReal = displayEntries[gesture.toSlot]?.index;
        if (fromReal !== undefined && toReal !== undefined && fromReal !== toReal) {
          onReorder(gesture.id, fromReal, toReal);
        }
      }
    },
    [displayEntries, onDraggingChange, onReorder],
  );

  const onPointerDown = (e: PointerEvent<HTMLButtonElement>, id: string, slotIndex: number) => {
    if (!canReorder || e.button !== 0) return;
    suppressClickRef.current = false;
    gestureRef.current = { id, fromSlot: slotIndex, toSlot: slotIndex, startX: e.clientX, moved: false };
    // Capture keeps move/up on this square when the pointer leaves it mid-drag
    // (absent in jsdom, where there is no real pointer).
    e.currentTarget.setPointerCapture?.(e.pointerId);
  };

  const dragPitch = compactGap ? COMPACT_SQUARE_PITCH_PX : SQUARE_PITCH_PX;

  const onPointerMove = (e: PointerEvent<HTMLButtonElement>) => {
    const gesture = gestureRef.current;
    if (!gesture) return;
    const dx = e.clientX - gesture.startX;
    if (!gesture.moved) {
      if (Math.abs(dx) < DRAG_THRESHOLD_PX) return;
      gesture.moved = true;
      onDraggingChange(true);
    }
    const { to, offset } = dragTarget(gesture.fromSlot, dx, displayEntries.length, dragPitch);
    gesture.toSlot = to;
    setDrag({ id: gesture.id, fromSlot: gesture.fromSlot, toSlot: to, offset });
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const target = e.target;
    if (!(target instanceof Element)) return;
    const square = target.closest<HTMLElement>("[data-host-id]");
    const id = square?.dataset.hostId;
    if (!square || id === undefined) return; // the `+` / `●+N` controls have no roving keys
    const displaySlot = displayEntries.findIndex((entry) => entry.row.id === id);
    if (displaySlot < 0) return;
    const realIndex = displayEntries[displaySlot].index;

    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onRelease();
      return;
    }
    if ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu") {
      e.preventDefault();
      if (displayEntries[displaySlot].row.active) onOpenActions(square);
      return;
    }
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      // ⌘/Ctrl-modified arrows are not square navigation — ⌥⌘←/→ is the
      // shell's host-cycling accelerator, which only fires if the page leaves
      // the key unhandled.
      if (e.metaKey || e.ctrlKey) return;
      e.preventDefault();
      const delta = e.key === "ArrowRight" ? 1 : -1;
      const nextDisplay = displaySlot + delta;
      if (nextDisplay < 0 || nextDisplay >= displayEntries.length) return; // no wrap; edges swallow the key
      if (e.altKey) {
        if (canReorder) {
          const nextReal = displayEntries[nextDisplay].index;
          onReorder(id, realIndex, nextReal);
          // The keyed element moves with the optimistic reorder, and a moved
          // DOM node can drop focus — re-seat it once the new order commits.
          setSeatId(id);
          requestAnimationFrame(() => squareEl(id)?.focus());
        }
        return;
      }
      focusSquare(displayEntries[nextDisplay].row.id);
      return;
    }
    if (e.key === "Home" || e.key === "End") {
      e.preventDefault();
      focusSquare(displayEntries[e.key === "Home" ? 0 : displayEntries.length - 1].row.id);
      return;
    }
    if (/^Digit[1-9]$/.test(e.code) && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
      const n = Number(e.code.slice(5));
      const row = rows[n - 1];
      if (!row) return;
      e.preventDefault();
      e.stopPropagation();
      onSwitch(row.id);
    }
  };

  const containerStyle: CssVarStyle = { "--rk-strip-bg": chrome };

  return (
    <div
      ref={containerRef}
      role="toolbar"
      aria-label="Hosts"
      data-testid="shell-host-squares"
      data-hints={hintsOn ? "on" : "off"}
      data-dragging={drag !== null ? "true" : "false"}
      style={containerStyle}
      className={`rk-shell-no-drag rk-host-squares flex flex-none items-center ${compactGap ? "rk-host-squares-compact gap-[6px]" : "gap-[7px]"}`}
      onKeyDown={onKeyDown}
      onPointerLeave={() => onHover(null)}
    >
      {displayEntries.map(({ row, index: realIndex }, displaySlot) => {
        const dragging = drag !== null && drag.id === row.id;
        const slot = drag ? slotWhileDragging(displaySlot, drag.fromSlot, drag.toSlot) : displaySlot;
        const digitSlot = drag ? (displayEntries[slot]?.index ?? realIndex) : realIndex;
        const digit = squareDigit(digitSlot);
        const color = row.active ? (selfColor ?? row.accentColor) : row.accentColor;
        const style: CssVarStyle = {};
        if (color !== null) {
          style.backgroundColor = color;
          style.color = hostColorInk(color);
          const outline = hostColorOutline(color, chrome);
          if (outline !== null) style["--rk-sq-outline"] = outline;
        }
        if (drag) {
          style.transform = dragging
            ? `translateX(${drag.offset}px)`
            : slot !== displaySlot
              ? `translateX(${(slot - displaySlot) * dragPitch}px)`
              : undefined;
        }
        const label = row.active
          ? `${row.name}, current host — color and host options`
          : row.waiting !== null
            ? `${row.name}, ${row.waiting} waiting`
            : row.name;
        return (
          <Tip key={row.id} label={row.active ? "Color & host options" : undefined}>
          <button
            type="button"
            data-testid="shell-host-square"
            data-host-id={row.id}
            aria-label={label}
            aria-current={row.active ? "true" : undefined}
            tabIndex={seat === row.id ? 0 : -1}
            style={style}
            className={[
              "rk-strip-sq",
              color === null ? "rk-strip-sq-uncolored" : "",
              row.active ? "rk-strip-sq-on" : "",
              dragging ? "rk-strip-sq-lifted" : "",
            ]
              .filter(Boolean)
              .join(" ")}
            onClick={(e) => {
              if (suppressClickRef.current) {
                suppressClickRef.current = false;
                e.preventDefault();
                return;
              }
              if (row.active) onOpenActions(e.currentTarget);
              else onSwitch(row.id);
            }}
            onPointerDown={(e) => onPointerDown(e, row.id, displaySlot)}
            onPointerMove={onPointerMove}
            onPointerUp={() => endGesture(true)}
            onPointerCancel={() => endGesture(false)}
            onPointerEnter={() => {
              if (gestureRef.current === null) onHover(row.id);
            }}
            onFocus={() => setSeatId(row.id)}
            onContextMenu={(e) => e.preventDefault()}
            data-host-actions-anchor={row.active ? "" : undefined}
          >
            {digit !== null && (
              <span aria-hidden="true" className="rk-strip-digit">
                {digit}
              </span>
            )}
            {row.waiting !== null && (
              <i aria-hidden="true" data-testid="shell-host-waiting-dot" className="rk-strip-sq-dot" />
            )}
          </button>
          </Tip>
        );
      })}
      {hiddenCount > 0 && (
        <Tip label={`${hiddenCount} more host${hiddenCount === 1 ? "" : "s"}`}>
          <button
            type="button"
            data-testid="shell-host-more"
            aria-label={`${hiddenCount} more hosts`}
            aria-haspopup="menu"
            className="rk-strip-sq-more"
            onClick={(e) => onOpenMenu({ kind: "add" }, e.currentTarget)}
            data-host-menu-anchor=""
          >
            ●+{hiddenCount}
          </button>
        </Tip>
      )}
      <button
        type="button"
        data-testid="shell-host-add"
        aria-label="Host menu"
        aria-haspopup="menu"
        className="rk-strip-sq rk-strip-sq-add"
        onClick={(e) => onOpenMenu({ kind: "add" }, e.currentTarget)}
        data-host-menu-anchor=""
      >
        +
      </button>
    </div>
  );
});
