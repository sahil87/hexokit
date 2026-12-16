import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { useKeybindings } from "@/hooks/use-keybindings";
import {
  MODIFIER_HINT_DELAY_MS,
  classifyHeldModifier,
  isModifierOnlyKey,
  modifierHintForBinding,
  type HeldModifierTier,
} from "@/lib/modifier-hints";
import { isModalOpen } from "@/lib/overlay-presence";

const ModifierHintsContext = createContext<{ tier: HeldModifierTier | null; provided: boolean }>({
  tier: null,
  provided: false,
});

/**
 * Single window-level modifier-hold tracker. Fires after `delayMs` (default
 * 320 ms) of holding a pure modifier chord with no modal open and cancels
 * immediately on any non-modifier keypress, blur, or tab hide. Once active,
 * adding/removing modifiers (e.g. `⌘` → `⌥⌘` → `⇧⌘`) switches tiers live.
 */
export function ModifierHintsProvider({
  children,
  delayMs = MODIFIER_HINT_DELAY_MS,
}: {
  children: ReactNode;
  delayMs?: number;
}) {
  const { host } = useKeybindings();
  const [activeTier, setActiveTier] = useState<HeldModifierTier | null>(null);
  const activeTierRef = useRef<HeldModifierTier | null>(null);
  const pendingTierRef = useRef<HeldModifierTier | null>(null);
  const suppressedRef = useRef(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    const clearTimer = () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };

    const reset = () => {
      clearTimer();
      pendingTierRef.current = null;
      if (activeTierRef.current !== null) {
        activeTierRef.current = null;
        setActiveTier(null);
      }
    };

    const onKeyDown = (e: KeyboardEvent) => {
      if (!isModifierOnlyKey(e)) {
        // Any real key pressed — suppress hints until modifiers are released.
        suppressedRef.current = true;
        reset();
        return;
      }
      if (suppressedRef.current || isModalOpen()) {
        reset();
        return;
      }
      const tier = classifyHeldModifier(e, host.platform);
      if (!tier) {
        reset();
        return;
      }
      if (activeTierRef.current !== null) {
        // Already showing hints — switch tiers immediately so exploring ⌘ → ⌥⌘ → ⇧⌘ is instant.
        clearTimer();
        pendingTierRef.current = tier;
        if (activeTierRef.current !== tier) {
          activeTierRef.current = tier;
          setActiveTier(tier);
        }
        return;
      }
      if (pendingTierRef.current === tier && timerRef.current !== null) return;
      pendingTierRef.current = tier;
      if (timerRef.current === null) {
        timerRef.current = window.setTimeout(() => {
          timerRef.current = null;
          if (suppressedRef.current || isModalOpen()) {
            pendingTierRef.current = null;
            return;
          }
          const next = pendingTierRef.current;
          if (next) {
            activeTierRef.current = next;
            setActiveTier(next);
          }
        }, delayMs);
      }
    };

    const onKeyUp = (e: KeyboardEvent) => {
      const anyMod = e.metaKey || e.ctrlKey || e.altKey || e.shiftKey;
      if (!anyMod) {
        suppressedRef.current = false;
        reset();
        return;
      }
      if (suppressedRef.current) return;
      const tier = classifyHeldModifier(e, host.platform);
      if (!tier) {
        reset();
        return;
      }
      pendingTierRef.current = tier;
      if (activeTierRef.current !== null && activeTierRef.current !== tier) {
        activeTierRef.current = tier;
        setActiveTier(tier);
      }
    };

    const onBlur = () => {
      suppressedRef.current = false;
      reset();
    };

    const onVisibility = () => {
      if (document.hidden) {
        suppressedRef.current = false;
        reset();
      }
    };

    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("keyup", onKeyUp, true);
    window.addEventListener("blur", onBlur);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      clearTimer();
      window.removeEventListener("keydown", onKeyDown, true);
      window.removeEventListener("keyup", onKeyUp, true);
      window.removeEventListener("blur", onBlur);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [host.platform, delayMs]);

  return (
    <ModifierHintsContext.Provider value={{ tier: activeTier, provided: true }}>
      {children}
    </ModifierHintsContext.Provider>
  );
}

/** Currently active held modifier tier after the hold delay, or `null`. */
export function useModifierHoldTier(): HeldModifierTier | null {
  return useContext(ModifierHintsContext).tier;
}

/** Whether a parent `ModifierHintsProvider` is active in the tree. */
export function useHasModifierHintsProvider(): boolean {
  return useContext(ModifierHintsContext).provided;
}

/**
 * Completion keycap label (e.g. `"S"`, `"["`, `"2"`) for `actionId` when the
 * user is holding its binding's modifier tier, or `null` otherwise.
 */
export function useModifierHint(actionId: string): string | null {
  const heldTier = useModifierHoldTier();
  const { byAction } = useKeybindings();
  return modifierHintForBinding(byAction.get(actionId), heldTier);
}
