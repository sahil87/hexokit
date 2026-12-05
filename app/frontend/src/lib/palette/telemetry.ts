import { postSettings } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";

export const TELEMETRY_ENABLED_KEY = "telemetry.enabled";

export function buildTelemetryActions(
  enabled: unknown,
  setEnabled: (enabled: boolean) => void,
): PaletteAction[] {
  if (typeof enabled !== "boolean") return [];
  return [{
    id: "telemetry-toggle",
    label: enabled ? "Telemetry: Disable" : "Telemetry: Enable",
    onSelect: () => setEnabled(!enabled),
  }];
}


const listeners = new Set<(enabled: boolean) => void>();

export function onTelemetryPreferenceCommit(listener: (enabled: boolean) => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** Both controls publish only after the daemon commits the registry write. */
export async function commitTelemetryPreference(enabled: boolean): Promise<string | undefined> {
  const warning = await postSettings({ [TELEMETRY_ENABLED_KEY]: enabled }, true);
  for (const listener of listeners) listener(enabled);
  return warning;
}
