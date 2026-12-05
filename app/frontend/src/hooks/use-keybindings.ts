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
import { macroToBinding } from "@/lib/macros";
import { readShortcuts, useShortcuts, writeShortcuts } from "@/lib/shortcuts-store";
import { isShell } from "@/lib/shell";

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

  const setBinding = useCallback(
    (actionId: string, combo: BindingCombo): string | null => {
      // Compute against the CURRENT stored diffs AND macros (not the possibly-
      // stale render snapshot) so rapid successive captures compose correctly
      // and macro-owned combos are steal-detected.
      const { overrides: current, macros } = readShortcuts();
      const freshDefaults = [...DEFAULT_BINDINGS, ...macros.map(macroToBinding)];
      const effective = resolveBindings(freshDefaults, current, host);
      const { overrides: next, stolenFrom } = applyCapture(
        effective,
        current,
        actionId,
        combo,
        host,
        freshDefaults,
      );
      writeShortcuts({ overrides: next, macros }, ["overrides"]);
      return stolenFrom;
    },
    [host],
  );

  const resetBinding = useCallback((actionId: string) => {
    const { overrides: current, macros } = readShortcuts();
    if (!Object.prototype.hasOwnProperty.call(current, actionId)) return;
    const next = { ...current };
    delete next[actionId];
    writeShortcuts({ overrides: next, macros }, ["overrides"]);
  }, []);

  const resetAll = useCallback(() => {
    writeShortcuts({ overrides: {}, macros: readShortcuts().macros }, ["overrides"]);
  }, []);

  return { bindings, byAction, overrides, host, setBinding, resetBinding, resetAll };
}
