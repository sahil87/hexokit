import { useEffect, useRef } from "react";
import { findMatches, shouldSuppressChord } from "@/lib/keybindings";
import { useKeybindings } from "@/hooks/use-keybindings";

/** A handler map keyed by binding actionId. `undefined` entries (or missing
 *  keys) mean "this mount has no context for that action" — the chord falls
 *  through untouched. */
export type KeybindingHandlers = Record<string, (() => void) | undefined>;

/** Hold-capable chord lifecycle callbacks keyed by binding actionId. */
export type KeybindingHoldHandler = {
  onHoldStart: (e: KeyboardEvent) => void;
  onHoldRelease: () => void;
};

export type KeybindingHoldHandlers = Record<string, KeybindingHoldHandler | undefined>;

/**
 * The app-wide keybinding dispatch seam (260730-g40a): ONE window-level
 * keydown listener per route shell (AppShell mounts one; BoardPage mounts its
 * own — the two routes never co-mount), consulting the effective registry +
 * the caller's handler map + optional hold-handler map + the shared
 * suppression predicate.
 *
 * Rules, in order:
 *  1. Events something else already claimed (`defaultPrevented` — e.g. the
 *     overlay's capture-phase rebind listener) are ignored.
 *  1b. A matched binding's handler is looked up under `aliasOf` when it names
 *     one — an alias fires the action it aliases, so one action can answer to
 *     a second chord without a duplicate handler entry.
 *  2. Only enabled effective bindings match; `findMatches` orders them
 *     scoped-beats-global (260730-n789), and the FIRST match with a hold or
 *     tap handler at this mount fires — so on macOS, where the board
 *     pane-cycle pair and the global back/forward share ⌘[/⌘] by design, the
 *     board route keeps pane-cycle while a paneless board (handlers absent)
 *     falls to history.
 *  3. When NO match has a handler the chord falls through untouched — no
 *     `preventDefault` — so browser/pane behavior is preserved where a route
 *     has no context for an action (e.g. ⇧⌘H on the board route).
 *  4. `shouldSuppressChord` gates real text inputs (with the `.xterm`
 *     carve-out) unless the binding opts out via
 *     `ignoreInputs` (the chrome-toggle and navigation families, ⌘K). A
 *     suppressed match YIELDS to
 *     later matches (exactly like a handler-less one), so a shared-chord
 *     `ignoreInputs` binding still fires inside inputs instead of being
 *     shadowed by a suppressed higher-precedence match.
 *  5. Hold handlers: `e.repeat` is ignored so OS key-repeat never re-triggers
 *     `onHoldStart`. `onHoldRelease` fires on trigger `e.code` `keyup`,
 *     `Meta`/`Control` `keyup` (handling macOS swallowing letter `keyup` while
 *     `Meta` is held), or `window` `blur`.
 *
 * Handlers and bindings live in refs so the listener registers once per mount
 * — SSE ticks re-rendering the shell never churn the window listener.
 */
export function useKeybindingDispatch(
  handlers: KeybindingHandlers,
  holdHandlers?: KeybindingHoldHandlers,
): void {
  const { bindings, host } = useKeybindings();

  const bindingsRef = useRef(bindings);
  bindingsRef.current = bindings;
  const platformRef = useRef(host.platform);
  platformRef.current = host.platform;
  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;
  const holdHandlersRef = useRef(holdHandlers);
  holdHandlersRef.current = holdHandlers;

  useEffect(() => {
    let activeHold: { actionId: string; code: string } | null = null;

    function releaseHold() {
      if (!activeHold) return;
      const { actionId } = activeHold;
      activeHold = null;
      holdHandlersRef.current?.[actionId]?.onHoldRelease();
    }

    function onKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented) return;
      for (const binding of findMatches(e, bindingsRef.current, platformRef.current)) {
        const actionId = binding.aliasOf ?? binding.actionId;
        const holdHandler = holdHandlersRef.current?.[actionId];
        if (holdHandler) {
          if (!binding.ignoreInputs && shouldSuppressChord(e.target)) continue;
          e.preventDefault();
          if (e.repeat) return;
          if (activeHold && activeHold.actionId === actionId && activeHold.code === e.code) {
            return;
          }
          if (activeHold) {
            releaseHold();
          }
          activeHold = { actionId, code: e.code };
          holdHandler.onHoldStart(e);
          return;
        }
        const handler = handlersRef.current[actionId];
        if (!handler) continue;
        if (!binding.ignoreInputs && shouldSuppressChord(e.target)) continue;
        e.preventDefault();
        handler();
        return;
      }
    }

    function onKeyUp(e: KeyboardEvent) {
      if (!activeHold) return;
      if (
        e.code === activeHold.code ||
        e.code === "MetaLeft" ||
        e.code === "MetaRight" ||
        e.code === "ControlLeft" ||
        e.code === "ControlRight" ||
        e.key === "Meta" ||
        e.key === "Control"
      ) {
        releaseHold();
      }
    }

    function onBlur() {
      releaseHold();
    }

    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, []);
}
