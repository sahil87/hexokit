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
