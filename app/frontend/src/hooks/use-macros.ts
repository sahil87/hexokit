import { makeMacroActionId, type MacroAction, type MacroTarget } from "@/lib/macros";
import { editShortcuts, readShortcuts, useShortcuts } from "@/lib/shortcuts-store";

export type UseMacros = {
  /** The stored macro definitions, in insertion order. */
  macros: MacroAction[];
  /** Create a macro and return its action id synchronously. */
  addMacro: (label: string, target: MacroTarget) => string;
  /** Resolve with the action id once the store accepts the macro. */
  addMacroWithConfirmation: (label: string, target: MacroTarget) => Promise<string | null>;
  /** Delete a macro and its binding override. */
  removeMacro: (actionId: string) => void;
};

function createMacro(label: string, target: MacroTarget, onSettled?: (id: string | null) => void): string {
  const actionId = makeMacroActionId(label, readShortcuts().macros.map((macro) => macro.actionId));
  const macro: MacroAction = { actionId, kind: "macro", label, target };
  editShortcuts({
    creates: macro,
    apply: (current) => {
      if (current.macros.some((entry) => entry.actionId === actionId)) return;
      return { next: { ...current, macros: [...current.macros, macro] }, changed: ["macros"] };
    },
    onSettled: (accepted) => onSettled?.(accepted ? actionId : null),
  });
  return actionId;
}

function addMacro(label: string, target: MacroTarget): string {
  return createMacro(label, target);
}

function addMacroWithConfirmation(label: string, target: MacroTarget): Promise<string | null> {
  return new Promise((resolve) => { createMacro(label, target, resolve); });
}

function removeMacro(actionId: string): void {
  const macro = readShortcuts().macros.find((entry) => entry.actionId === actionId);
  editShortcuts({
    requires: macro,
    apply: ({ macros, overrides }) => {
      const changed: ("macros" | "overrides")[] = [];
      if (macro) changed.push("macros");
      if (Object.hasOwn(overrides, actionId)) changed.push("overrides");
      if (changed.length === 0) return;
      const next = { ...overrides };
      delete next[actionId];
      return {
        next: { overrides: next, macros: macro ? macros.filter((entry) => entry.actionId !== actionId) : macros },
        changed,
      };
    },
  });
}

export function useMacros(): UseMacros {
  const { macros } = useShortcuts();
  return { macros, addMacro, addMacroWithConfirmation, removeMacro };
}
