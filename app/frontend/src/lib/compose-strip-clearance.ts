import { useLayoutEffect, type RefObject } from "react";

/** Read by `globals.css`: stage-anchored overlays (the What's-new corner card)
 *  sit at least this far above the app stage's bottom edge. */
export const COMPOSE_STRIP_CLEARANCE_PROPERTY = "--rk-compose-strip-clearance";

/** Room for tile chrome between an in-tile dock and the status bar: the tile
 *  frame's border and the layout seam (7 px today). A strip docked in a tile
 *  that ends mid-stage leaves far more than this below it. */
const DOCK_SEAM_ALLOWANCE_PX = 16;

/** How far the strip's top edge sits above the stage's bottom edge, or 0 when
 *  the strip is not docked at the stage bottom. A strip docked inside a tile
 *  that ends mid-stage (a vertical split) is left alone: the corner card sits
 *  at the stage bottom, so lifting it above that strip would strand it
 *  mid-screen. Only the status bar and tile chrome may sit between a docked
 *  strip and the stage bottom. */
export function composeStripClearance(stage: Element, strip: Element): number {
  const stageRect = stage.getBoundingClientRect();
  const stripRect = strip.getBoundingClientRect();
  const statusBar = stage.querySelector(".rk-status-bar");
  const below = statusBar ? statusBar.getBoundingClientRect().height : 0;
  if (stageRect.bottom - stripRect.bottom > below + DOCK_SEAM_ALLOWANCE_PX) return 0;
  return Math.max(0, stageRect.bottom - stripRect.top);
}

/** Publishes the strip's clearance on the document root while the strip is
 *  mounted inside the app stage, re-measuring as the strip grows (textarea
 *  autogrow, attachments) or its dock moves (stage or tile resize). */
export function useComposeStripClearance(ref: RefObject<HTMLElement | null>): void {
  useLayoutEffect(() => {
    const strip = ref.current;
    const stage = strip?.closest(".rk-app-stage");
    if (!strip || !stage) return;
    const root = document.documentElement;
    const measure = () => {
      const clearance = composeStripClearance(stage, strip);
      if (clearance > 0) root.style.setProperty(COMPOSE_STRIP_CLEARANCE_PROPERTY, `${clearance}px`);
      else root.style.removeProperty(COMPOSE_STRIP_CLEARANCE_PROPERTY);
    };
    measure();
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(measure);
    for (const target of [strip, strip.parentElement, stage]) {
      if (target) observer?.observe(target, { box: "border-box" });
    }
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
      root.style.removeProperty(COMPOSE_STRIP_CLEARANCE_PROPERTY);
    };
  }, [ref]);
}
