import { useLayoutEffect } from "react";
import { MODAL_LAYER_SELECTOR } from "@/hooks/use-focus-trap";

/**
 * While mounted, makes everything inside the nearest enclosing modal layer
 * (e.g. the Settings overlay) `inert` except the subtree at `ref` — so an
 * inline confirm nested in that layer contains pointer as well as keyboard
 * focus. Surfaces outside the layer (the command palette) are untouched, and
 * every attribute this hook added is removed on unmount.
 */
export function useInertOutside(ref: React.RefObject<HTMLElement | null>): void {
  useLayoutEffect(() => {
    const node = ref.current;
    const layer = node?.parentElement?.closest<HTMLElement>(MODAL_LAYER_SELECTOR);
    if (!node || !layer) return;
    const added: HTMLElement[] = [];
    for (let el: HTMLElement = node; el !== layer && el.parentElement; el = el.parentElement) {
      for (const sibling of Array.from(el.parentElement.children)) {
        if (sibling !== el && sibling instanceof HTMLElement && !sibling.hasAttribute("inert")) {
          sibling.setAttribute("inert", "");
          added.push(sibling);
        }
      }
    }
    return () => {
      for (const element of added) element.removeAttribute("inert");
    };
  }, [ref]);
}
