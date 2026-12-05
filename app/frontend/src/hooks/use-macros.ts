import { useCallback } from "react";
import { makeMacroActionId, type MacroAction, type MacroTarget } from "@/lib/macros";
import { readShortcuts, useShortcuts, writeShortcuts } from "@/lib/shortcuts-store";

export type UseMacros = {
  /** The stored macro definitions, in insertion order. */
  macros: MacroAction[];
  /** Create a macro (id derived from the label, uniquified). Returns its actionId. */
  addMacro: (label: string, target: MacroTarget) => string;
  /** Delete a macro and its binding override. */
  removeMacro: (actionId: string) => void;
};

export function useMacros(): UseMacros {
  const { macros } = useShortcuts();

  const addMacro = useCallback((label: string, target: MacroTarget): string => {
    const current = readShortcuts();
    const actionId = makeMacroActionId(label, current.macros.map((macro) => macro.actionId));
    writeShortcuts({
      overrides: current.overrides,
      macros: [...current.macros, { actionId, kind: "macro", label, target }],
    }, ["macros"]);
    return actionId;
  }, []);

  const removeMacro = useCallback((actionId: string) => {
    const { macros, overrides } = readShortcuts();
    const next = macros.filter((macro) => macro.actionId !== actionId);
    const changed: ("macros" | "overrides")[] = [];
    if (next.length !== macros.length) changed.push("macros");
    if (Object.hasOwn(overrides, actionId)) changed.push("overrides");
    if (changed.length === 0) return;
    const trimmed = { ...overrides };
    delete trimmed[actionId];
    writeShortcuts({ overrides: trimmed, macros: next }, changed);
  }, []);

  return { macros, addMacro, removeMacro };
}
