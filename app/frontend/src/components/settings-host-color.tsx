import { useMemo } from "react";
import { HostColorGrid } from "@/components/host-color-grid";
import { PreferenceRow } from "@/components/text-setting-core";
import { useInstanceAccent } from "@/contexts/instance-accent-context";
import { useTheme } from "@/contexts/theme-context";
import { useShellServers } from "@/hooks/use-shell-servers";
import {
  hostCellClashMessage,
  hostCellValue,
  hostColorOutline,
  resolveHostColor,
  usedShellHostCells,
} from "@/lib/host-colors";
import { isShell, type ShellServer } from "@/lib/shell";
import { isSelfHost } from "@/lib/shell-strip";
import { deriveUIColors } from "@/themes";
import { SETTINGS_PLACES } from "@/lib/settings-address";

export function HostColorControl() {
  const { color, setColor } = useInstanceAccent();
  const { theme } = useTheme();
  const shellServers = useShellServers();
  const shell = isShell();
  const selected = resolveHostColor(color);
  const chrome = deriveUIColors(theme.palette, theme.category).bgChrome;
  const used = useMemo(
    () => usedShellHostCells(shell ? shellServers : []),
    [shell, shellServers],
  );
  const clash = hostCellClashMessage(selected, used);
  const previewHosts: ShellServer[] = shell && shellServers.length > 0
    ? shellServers
    : [{ id: "self", name: "This host", url: "", active: true, current: true }];

  return (
    <PreferenceRow
      label="Host color"
      sublabel="Fixed hue × lightness cells, identical on every theme. Numbers mark cells used by other connected hosts."
      meta="instance_color"
      scope="host"
      anchor={SETTINGS_PLACES.hostColor}
    >
      <div
        data-testid="host-strip-preview"
        aria-label="Host strip preview"
        className="mb-3 flex min-h-[28px] max-w-full items-center gap-[7px] overflow-x-auto px-1"
        style={{ backgroundColor: chrome }}
      >
        {previewHosts.map((host) => {
          const self = isSelfHost(host);
          const hex = self ? selected?.hex : host.accentColor;
          const outline = hex ? hostColorOutline(hex, chrome) : null;
          const shadows = [
            outline,
            self ? `0 0 0 2px ${chrome}` : null,
            self ? "0 0 0 3.5px var(--color-text-primary)" : null,
          ].filter((value) => value !== null);
          return (
            <span
              key={host.id}
              aria-label={self ? `${host.name}, selected host` : host.name}
              className="block h-[18px] w-[18px] shrink-0 rounded-[4px] border-0"
              style={{
                backgroundColor: hex ?? "color-mix(in srgb, var(--color-text-secondary) 35%, transparent)",
                boxShadow: shadows.length > 0 ? shadows.join(", ") : undefined,
              }}
            />
          );
        })}
      </div>
      <HostColorGrid
        selected={selected}
        used={used}
        chrome={chrome}
        onSelect={(cell) => setColor(cell === null ? null : hostCellValue(cell))}
      />
      {clash && (
        <p role="status" className="mt-1.5 text-[10px] text-amber-600">
          {clash}
        </p>
      )}
    </PreferenceRow>
  );
}
