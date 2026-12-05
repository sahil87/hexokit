import { PreferenceRow, SettingsTopic } from "@/components/text-setting-core";
import { CopyValueButton } from "@/components/settings-all-panel";
import { useDaemonAutostart } from "@/hooks/use-daemon-autostart";
import type { DaemonAutostartResponse } from "@/api/client";
import { SETTINGS_PLACES } from "@/lib/settings-address";

export const AUTOSTART_ON_COMMAND = "rk daemon autostart on";
export const AUTOSTART_OFF_COMMAND = "rk daemon autostart off";

function autostartSublabel(platform: string | undefined): string {
  const base = "Read-only here — run a command below in a terminal on the machine running HexoKit.";
  switch (platform) {
    case "linux":
      return `${base} On starts the daemon at boot and enables lingering for your user (it may ask for your sudo password). Off removes the registration and leaves lingering and the running daemon alone.`;
    case "darwin":
      return `${base} On macOS the daemon starts at login only, not at boot. Off removes the registration and leaves the running daemon alone.`;
    default:
      return `${base} Off removes the registration and leaves the running daemon alone.`;
  }
}

function autostartValue(autostart: DaemonAutostartResponse): string {
  if (autostart.supported) return autostart.summary;
  return autostart.error ? `unavailable — ${autostart.error}` : "unavailable";
}

function CommandLine({ verb, command }: { verb: string; command: string }) {
  return (
    <div className="flex items-start gap-2">
      <span className="shrink-0 w-14 text-xs text-text-secondary pt-1">{verb}</span>
      <code className="min-w-0 break-all text-xs text-text-primary pt-1">{command}</code>
      <CopyValueButton value={command} label={`Copy ${command}`} />
    </div>
  );
}

/** Read-only daemon autostart state with the CLI commands that change it.
 *  Autostart lives in the OS service manager (systemd / launchd), not in
 *  config.yaml, and enabling it can need sudo, which the dashboard cannot
 *  prompt for — so the row shows state and instructions, never a control.
 *  Hidden when the read fails (an older daemon without the route). */
export function DaemonAutostartRow() {
  const autostart = useDaemonAutostart();
  if (!autostart) return null;
  const platform = autostart.status?.platform;
  return (
    <SettingsTopic label="Daemon">
      <PreferenceRow label="Daemon autostart" sublabel={autostartSublabel(platform)} meta={autostart.status?.name}
        scope="host" anchor={SETTINGS_PLACES.autostart}>
        <div data-testid="settings-daemon-autostart" className="flex flex-col gap-1.5 min-[480px]:pt-0.5">
          <p data-testid="settings-daemon-autostart-state" className="text-xs text-text-primary break-words pt-1">
            {autostartValue(autostart)}
          </p>
          {autostart.supported && (
            <>
              <CommandLine verb="Turn on" command={AUTOSTART_ON_COMMAND} />
              <CommandLine verb="Turn off" command={AUTOSTART_OFF_COMMAND} />
            </>
          )}
        </div>
      </PreferenceRow>
    </SettingsTopic>
  );
}
