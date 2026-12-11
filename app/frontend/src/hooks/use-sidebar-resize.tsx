import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { SIDEBAR_WIDTH_BOUNDS, useChromeDispatch, useChromeState } from "@/contexts/chrome-context";
import { useOccludes } from "./use-occludes";

const { min: SIDEBAR_MIN_WIDTH, max: SIDEBAR_MAX_WIDTH } = SIDEBAR_WIDTH_BOUNDS;

export interface SidebarResizeState {
  isDragging: boolean;
  handleDragStart: (startX: number, capture?: { el: HTMLElement; pointerId: number }) => void;
  handleCornerResizeStart: (e: React.PointerEvent<HTMLDivElement>) => void;
  sidebarResizeHandle: ReactNode;
}

/**
 * Shared desktop sidebar drag-resize state and handle for `AppShell` and
 * `BoardPage`. Captures the pointer on the divider element and registers
 * transient overlay occlusion while dragging so neither `<iframe>` tiles nor
 * native Electron `WebContentsView` web tiles can swallow pointer events
 * mid-gesture.
 */
export function useSidebarResize(): SidebarResizeState {
  const { sidebarWidth } = useChromeState();
  const { setSidebarWidth, persistSidebarWidth } = useChromeDispatch();
  const [isDragging, setIsDragging] = useState(false);
  const dragLastWidthRef = useRef<number>(sidebarWidth);
  const cleanupRef = useRef<(() => void) | null>(null);

  useOccludes("transient", isDragging);

  const handleDragStart = useCallback(
    (startX: number, capture?: { el: HTMLElement; pointerId: number }) => {
      cleanupRef.current?.();
      setIsDragging(true);
      document.body.style.cursor = "col-resize";
      const startWidth = sidebarWidth;
      dragLastWidthRef.current = startWidth;

      const handlePointerMove = (e: PointerEvent) => {
        const next = startWidth + (e.clientX - startX);
        dragLastWidthRef.current = next;
        setSidebarWidth(next);
      };

      const releaseListeners = () => {
        if (capture && capture.el.hasPointerCapture?.(capture.pointerId)) {
          capture.el.releasePointerCapture(capture.pointerId);
        }
        document.body.style.cursor = "";
        document.removeEventListener("pointermove", handlePointerMove);
        document.removeEventListener("pointerup", handleEnd);
        document.removeEventListener("pointercancel", handleEnd);
        cleanupRef.current = null;
      };

      const handleEnd = () => {
        releaseListeners();
        setIsDragging(false);
        persistSidebarWidth(dragLastWidthRef.current);
      };

      cleanupRef.current = releaseListeners;
      document.addEventListener("pointermove", handlePointerMove);
      document.addEventListener("pointerup", handleEnd);
      document.addEventListener("pointercancel", handleEnd);
    },
    [sidebarWidth, setSidebarWidth, persistSidebarWidth],
  );

  useEffect(() => {
    return () => {
      cleanupRef.current?.();
    };
  }, []);

  const handleDragHandlePointerDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      e.preventDefault();
      e.currentTarget.setPointerCapture?.(e.pointerId);
      handleDragStart(e.clientX, { el: e.currentTarget, pointerId: e.pointerId });
    },
    [handleDragStart],
  );

  const handleCornerResizeStart = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      handleDragStart(e.clientX);
    },
    [handleDragStart],
  );

  const sidebarResizeHandle = useMemo(
    () => (
      <div
        className={`rk-divider absolute top-0 bottom-0 left-[3px] w-3.5 -translate-x-1/2 cursor-col-resize ${isDragging ? "rk-sash-lit" : ""}`}
        onPointerDown={handleDragHandlePointerDown}
        style={{ touchAction: "none" }}
        role="separator"
        aria-orientation="vertical"
        aria-label="Resize sidebar"
        aria-valuenow={sidebarWidth}
        aria-valuemin={SIDEBAR_MIN_WIDTH}
        aria-valuemax={SIDEBAR_MAX_WIDTH}
      >
        <span aria-hidden="true" className="rk-sash rk-sash-v pointer-events-none" />
        <span aria-hidden="true" className="rk-grips rk-grips-v pointer-events-none">
          <i />
          <i />
          <i />
        </span>
      </div>
    ),
    [isDragging, handleDragHandlePointerDown, sidebarWidth],
  );

  return {
    isDragging,
    handleDragStart,
    handleCornerResizeStart,
    sidebarResizeHandle,
  };
}
