import { useCallback, useMemo } from "react";
import {
  DEFAULT_BINDINGS,
  applyCapture,
  detectPlatform,
  resolveBindings,
  type BindingCombo,
  type BindingHost,
  type BindingOverrides,
  type EffectiveBinding,
  type KeyBinding,
} from "@/lib/keybindings";
import { isMacroActionId, macroToBinding } from "@/lib/macros";
import { editShortcuts, readShortcuts, useShortcuts } from "@/lib/shortcuts-store";
import { isShell } from "@/lib/shell";

type CaptureConfirmation = (saved: { stolenFrom: string | null } | null) => void;

export type UseKeybindings = {
  /** The effective map for this host, in registry (display) order. */
  bindings: EffectiveBinding[];
  /** actionId → effective binding (palette hints, per-action lookups). */
  byAction: Map<string, EffectiveBinding>;
  /** The raw override diffs (overlay "modified"/"unbound" derivation). */
  overrides: BindingOverrides;
  /** Host facts (keycap platform + shell presence) — stable per mount. */
  host: BindingHost;
  /**
   * Rebind an action (capture result). Steal-with-warning: returns the
   * actionId the combo was taken from (now unbound) or null.
   */
  setBinding: (actionId: string, combo: BindingCombo) => string | null;
  /** Report the saved capture result, or null if the edit was discarded. */
  setBindingWithConfirmation: (
    actionId: string, combo: BindingCombo, onSettled: CaptureConfirmation,
  ) => void;
  /** Drop one action's diff (restore its default). */
  resetBinding: (actionId: string) => void;
  /** Drop every diff. */
  resetAll: () => void;
};

export function useKeybindings(): UseKeybindings {
  // Host facts are immutable per page load (the shell bridge is injected
  // before the SPA boots; the platform never changes mid-session).
  const host = useMemo<BindingHost>(
    () => ({ platform: detectPlatform(), shell: isShell() }),
    [],
  );

  const { overrides, macros } = useShortcuts();

  const defaults = useMemo<KeyBinding[]>(
    () => [...DEFAULT_BINDINGS, ...macros.map(macroToBinding)],
    [macros],
  );

  const bindings = useMemo(
    () => resolveBindings(defaults, overrides, host),
    [defaults, overrides, host],
  );

  const byAction = useMemo(
    () => new Map(bindings.map((b) => [b.actionId, b])),
    [bindings],
  );

  const captureBinding = useCallback(
    (actionId: string, combo: BindingCombo, onSettled?: CaptureConfirmation): string | null => {
      const bindingMacro = isMacroActionId(actionId);
      const macro = bindingMacro ? readShortcuts().macros.find((entry) => entry.actionId === actionId) : undefined;
      if (bindingMacro && !macro) {
        onSettled?.(null);
        return null;
      }
      let stolenFrom: string | null = null;
      editShortcuts({
        requires: macro,
        apply: ({ overrides, macros }) => {
          const freshDefaults = [...DEFAULT_BINDINGS, ...macros.map(macroToBinding)];
          const effective = resolveBindings(freshDefaults, overrides, host);
          const capture = applyCapture(effective, overrides, actionId, combo, host, freshDefaults);
          stolenFrom = capture.stolenFrom;
          return { next: { overrides: capture.overrides, macros }, changed: ["overrides"] };
        },
        onSettled: (accepted) => onSettled?.(accepted ? { stolenFrom } : null),
      });
      return stolenFrom;
    },
    [host],
  );

  const setBinding = useCallback((actionId: string, combo: BindingCombo) => {
    return captureBinding(actionId, combo);
  }, [captureBinding]);

  const resetBinding = useCallback((actionId: string) => {
    editShortcuts({
      requires: isMacroActionId(actionId) ? readShortcuts().macros.find((entry) => entry.actionId === actionId) : undefined,
      apply: ({ overrides, macros }) => {
        if (!Object.hasOwn(overrides, actionId)) return;
        const next = { ...overrides };
        delete next[actionId];
        return { next: { overrides: next, macros }, changed: ["overrides"] };
      },
    });
  }, []);

  const resetAll = useCallback(() => {
    editShortcuts({
      apply: ({ macros }) => ({ next: { overrides: {}, macros }, changed: ["overrides"] }),
    });
  }, []);

  return { bindings, byAction, overrides, host, setBinding, setBindingWithConfirmation: captureBinding, resetBinding, resetAll };
}
