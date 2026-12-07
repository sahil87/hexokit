import { postSettings } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";

export const TELEMETRY_ENABLED_KEY = "telemetry.enabled";
export const TELEMETRY_DETAILS_URL = "https://telemetry.hexokit.com";

export function buildTelemetryActions(
  enabled: unknown,
  setEnabled: (enabled: boolean) => void,
): PaletteAction[] {
  if (typeof enabled !== "boolean") return [];
  return [{
    id: "telemetry-toggle",
    // The switch is HexoKit's own. The machine-wide shll opt-out is not changed here.
    label: enabled ? "Telemetry: Disable for HexoKit" : "Telemetry: Enable for HexoKit",
    onSelect: () => setEnabled(!enabled),
  }];
}

/** Keeps the telemetry facts reachable after the notice is dismissed. */
export function buildTelemetryDetailsAction(): PaletteAction {
  return {
    id: "telemetry-details",
    label: "Telemetry: Open details page",
    onSelect: () => window.open(TELEMETRY_DETAILS_URL, "_blank", "noopener,noreferrer"),
  };
}


const listeners = new Set<(enabled: boolean) => void>();

export function onTelemetryPreferenceCommit(listener: (enabled: boolean) => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** Both controls publish only after the daemon commits the registry write. */
export async function commitTelemetryPreference(enabled: boolean): Promise<void> {
  await postSettings({ [TELEMETRY_ENABLED_KEY]: enabled });
  for (const listener of listeners) listener(enabled);
}
