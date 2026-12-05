import { useKeybindings } from "@/hooks/use-keybindings";
import { formatCombo } from "@/lib/keybindings";

/** Host-effective chords for registry-bound actions: reflects per-platform tiers
 *  and user overrides, and omits an unbound/disabled binding so no dead chord is
 *  advertised (a tip or row advertising one would lie). */
export function useActionChords(actionIds: readonly string[]): string[] {
  const { byAction, host } = useKeybindings();
  return actionIds.flatMap((id) => {
    const binding = byAction.get(id);
    return binding?.enabled ? [formatCombo({ code: binding.code, tier: binding.tier }, host.platform)] : [];
  });
}

/** The effective chord for one action; undefined when it has none. */
export function useActionChord(actionId: string): string | undefined {
  return useActionChords([actionId])[0];
}
