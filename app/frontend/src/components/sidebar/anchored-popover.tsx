import { useLayoutEffect, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { SWATCH_POPOVER_WIDTH, SwatchPopover, type SwatchPopoverProps } from "@/components/swatch-popover";

/** Minimum gap between a popover and every viewport edge. */
export const POPOVER_VIEWPORT_MARGIN = 4;

/** Gap between the anchor and the popover. */
const ANCHOR_GAP = 4;

type Rect = { top: number; bottom: number; left: number; right: number };
type Size = { width: number; height: number };

/** Which anchor edge the popover lines up with: `end` = right edges, `start` = left edges. */
export type PopoverAlign = "start" | "end";

/**
 * Fixed-position placement for a popover anchored to an element: below the
 * anchor, flipping above when it would not fit below, lined up with the
 * anchor's `align` edge. Sidebar popovers are wider than most of their anchors
 * (a workspace tile, a row in a narrow sidebar), so the horizontal offset is
 * clamped to keep the whole popover inside the viewport.
 */
export function placeAnchoredPopover(
  anchor: Rect,
  size: Size,
  viewport: Size,
  align: PopoverAlign = "end",
): { top: number; left: number } {
  const m = POPOVER_VIEWPORT_MARGIN;
  const width = Math.min(size.width, viewport.width - 2 * m);
  const preferredLeft = align === "end" ? anchor.right - width : anchor.left;
  const left = Math.max(m, Math.min(preferredLeft, viewport.width - width - m));
  const below = anchor.bottom + ANCHOR_GAP;
  const fitsBelow = below + size.height <= viewport.height - m;
  const top = fitsBelow ? below : Math.max(m, anchor.top - size.height - ANCHOR_GAP);
  return { top, left };
}

/**
 * Resolves `placeAnchoredPopover` for a portalled popover while `open`. The
 * portal escapes the sidebar lists' overflow clip; `size` is the popover's
 * width and its (estimated or measured) height.
 */
export function useAnchoredPopoverPos(
  open: boolean,
  anchorRef: RefObject<HTMLElement | null>,
  size: Size,
  align: PopoverAlign = "end",
): { top: number; left: number } | null {
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const { width, height } = size;
  useLayoutEffect(() => {
    const anchor = anchorRef.current;
    if (!open || !anchor) {
      setPos(null);
      return;
    }
    setPos(
      placeAnchoredPopover(
        anchor.getBoundingClientRect(),
        { width, height },
        { width: window.innerWidth, height: window.innerHeight },
        align,
      ),
    );
  }, [open, anchorRef, width, height, align]);
  return pos;
}

/** Height used to choose below/above before the popover has been measured. */
const SWATCH_POPOVER_APPROX_HEIGHT = 240;

/**
 * A SwatchPopover portalled to `document.body` at a fixed position anchored to
 * `anchorRef` — the one mount every sidebar row, header, and tile picker uses,
 * so none of them can be clipped by the sidebar's scroller or the viewport.
 * The popover's real height is measured on mount and replaces the estimate in
 * the below/above choice before paint.
 */
export function AnchoredSwatchPopover({
  anchorRef,
  align = "end",
  ...popoverProps
}: SwatchPopoverProps & { anchorRef: RefObject<HTMLElement | null>; align?: PopoverAlign }) {
  const [measuredHeight, setMeasuredHeight] = useState<number>();
  const pos = useAnchoredPopoverPos(
    true,
    anchorRef,
    { width: SWATCH_POPOVER_WIDTH, height: measuredHeight ?? SWATCH_POPOVER_APPROX_HEIGHT },
    align,
  );
  const wrapperRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const height = wrapperRef.current?.offsetHeight;
    if (height) setMeasuredHeight(height);
  }, [pos != null]);

  if (!pos) return null;
  return createPortal(
    <div ref={wrapperRef} style={{ position: "fixed", top: pos.top, left: pos.left, zIndex: 100 }}>
      <SwatchPopover {...popoverProps} />
    </div>,
    document.body,
  );
}
